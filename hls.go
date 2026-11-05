package main

import (
	"bytes"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HLS for iPhones. Safari on iOS decodes the MediaSource stream but often
// leaves the picture black; its built-in HLS player does not have that
// problem. The same fMP4 fragments are cut into segments at keyframes. This
// adds a few seconds of delay, which is fine for watching the kids.

const (
	hlsMinSegment = 90000 // cut at the next keyframe after 1 s
	hlsSegments   = 8     // segments kept in the playlist
	hlsTarget     = 10    // EXT-X-TARGETDURATION; Reolink GOPs are shorter
	hlsIdle       = 30 * time.Second
	hlsWait       = 15 * time.Second // first playlist request
)

type hlsSegment struct {
	seq     int
	dur     float64
	data    []byte
	initVer int
	disc    bool // timeline restarts here (camera changed format)
}

type hlsStream struct {
	src *Source

	mu       sync.Mutex
	init     []byte
	initVer  int
	segs     []hlsSegment
	nextSeq  int
	discSeq  int // discontinuities that dropped out of the playlist
	lastUsed time.Time
	stopped  bool

	cur      bytes.Buffer
	curStart int64
	prevEnd  int64
	curDisc  bool
}

// hls returns the HLS segmenter of a camera, starting it if needed.
func (a *app) hls(cam *camera) *hlsStream {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.hlsStreams == nil {
		a.hlsStreams = map[string]*hlsStream{}
	}
	h := a.hlsStreams[cam.ID]
	if h != nil && h.src == cam.src {
		h.touch()
		return h
	}
	if h != nil {
		h.stop()
	}
	h = &hlsStream{src: cam.src, lastUsed: time.Now(), prevEnd: -1}
	a.hlsStreams[cam.ID] = h
	go h.run()
	go func() {
		for range time.Tick(5 * time.Second) {
			if h.idle() {
				a.mu.Lock()
				if a.hlsStreams[cam.ID] == h {
					delete(a.hlsStreams, cam.ID)
				}
				a.mu.Unlock()
				return
			}
		}
	}()
	return h
}

func (h *hlsStream) touch() {
	h.mu.Lock()
	h.lastUsed = time.Now()
	h.mu.Unlock()
}

func (h *hlsStream) stop() {
	h.mu.Lock()
	h.stopped = true
	h.mu.Unlock()
}

// idle stops the segmenter when no player asked for a while.
func (h *hlsStream) idle() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.stopped && time.Since(h.lastUsed) > hlsIdle {
		h.stopped = true
	}
	return h.stopped
}

func (h *hlsStream) isStopped() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stopped
}

// run subscribes to the camera like a browser viewer does and segments what
// arrives. When the camera changes format, the viewer is dropped; then it
// subscribes again and marks a discontinuity.
func (h *hlsStream) run() {
	for !h.isStopped() {
		v := h.src.Subscribe()
		ticker := time.NewTicker(2 * time.Second)
	read:
		for {
			select {
			case c, ok := <-v.ch:
				if !ok {
					break read
				}
				h.add(c)
			case <-ticker.C:
				if h.isStopped() {
					break read
				}
			}
		}
		ticker.Stop()
		h.src.Unsubscribe(v)
		time.Sleep(500 * time.Millisecond)
	}
}

func (h *hlsStream) add(c chunk) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case c.codecs != "": // init segment: new connection or format
		if !bytes.Equal(c.data, h.init) {
			h.init = c.data
			h.initVer++
			h.curDisc = len(h.segs) > 0
		}
		h.cur.Reset()
		h.prevEnd = -1
		return

	case c.end < 0: // audio
		if h.cur.Len() > 0 {
			h.cur.Write(c.data)
		}
		return
	}

	if c.key {
		if h.cur.Len() > 0 && h.prevEnd-h.curStart >= hlsMinSegment {
			h.closeSegment()
		}
		if h.cur.Len() == 0 {
			h.curStart = h.prevEnd
			if h.curStart < 0 {
				h.curStart = c.end - 3000 // first frame: assume ~1/30 s
			}
		}
	}
	if h.cur.Len() > 0 || c.key { // segments start with a keyframe
		h.cur.Write(c.data)
	}
	h.prevEnd = c.end
}

// closeSegment ends the current segment. Caller holds mu.
func (h *hlsStream) closeSegment() {
	h.segs = append(h.segs, hlsSegment{
		seq:     h.nextSeq,
		dur:     float64(h.prevEnd-h.curStart) / videoClock,
		data:    bytes.Clone(h.cur.Bytes()),
		initVer: h.initVer,
		disc:    h.curDisc,
	})
	h.nextSeq++
	h.curDisc = false
	h.cur.Reset()
	if len(h.segs) > hlsSegments {
		if h.segs[0].disc {
			h.discSeq++
		}
		h.segs = h.segs[1:]
	}
}

func (h *hlsStream) playlist() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n", hlsTarget)
	if len(h.segs) == 0 {
		return b.String()
	}
	fmt.Fprintf(&b, "#EXT-X-MEDIA-SEQUENCE:%d\n#EXT-X-DISCONTINUITY-SEQUENCE:%d\n", h.segs[0].seq, h.discSeq)
	initVer := -1
	for _, s := range h.segs {
		if s.disc {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		if s.initVer != initVer {
			initVer = s.initVer
			fmt.Fprintf(&b, "#EXT-X-MAP:URI=\"init.mp4?v=%d\"\n", initVer)
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%d.m4s\n", s.dur, s.seq)
	}
	return b.String()
}

func (h *hlsStream) segmentCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.segs)
}

// handleHLS serves /hls/{id}/{file}: index.m3u8, init.mp4 and <n>.m4s.
func (a *app) handleHLS(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	cam := a.cams[r.PathValue("id")]
	a.mu.Unlock()
	if cam == nil {
		http.NotFound(w, r)
		return
	}
	h := a.hls(cam)
	file := r.PathValue("file")
	w.Header().Set("Cache-Control", "no-store")

	switch {
	case file == "index.m3u8":
		// The first segments need a moment, a sleeping battery camera even
		// longer. Safari gives up on the playlist after about 20 s, so answer
		// before that; the player asks again and the segmenter keeps running.
		for deadline := time.Now().Add(hlsWait); h.segmentCount() < 2 && time.Now().Before(deadline); {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
			h.touch()
		}
		if h.segmentCount() == 0 {
			http.Error(w, "kamera wacht auf", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Write([]byte(h.playlist())) //nolint:errcheck

	case file == "init.mp4":
		h.mu.Lock()
		data := h.init
		h.mu.Unlock()
		if data == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Write(data) //nolint:errcheck

	case strings.HasSuffix(file, ".m4s"):
		n, err := strconv.Atoi(strings.TrimSuffix(file, ".m4s"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h.mu.Lock()
		var data []byte
		for _, s := range h.segs {
			if s.seq == n {
				data = s.data
			}
		}
		h.mu.Unlock()
		if data == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Write(data) //nolint:errcheck

	default:
		http.NotFound(w, r)
	}
}
