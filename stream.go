package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/bluenviron/gortsplib/v5"
	"github.com/bluenviron/gortsplib/v5/pkg/base"
	"github.com/bluenviron/gortsplib/v5/pkg/description"
	"github.com/bluenviron/gortsplib/v5/pkg/format"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h265"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/mpeg4audio"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4/seekablebuffer"
	"github.com/pion/rtp"
)

const (
	videoTrackID = 1
	audioTrackID = 2
	videoClock   = 90000

	// Upper bound for the fragments kept since the last keyframe, so that new
	// viewers get a picture immediately.
	maxGOPCache = 600
	// Fragments buffered per viewer before a slow viewer is dropped.
	viewerQueue = 1024
)

// chunk is one piece of the fMP4 byte stream sent to a viewer.
type chunk struct {
	data   []byte
	codecs string // set on the init segment only
	key    bool   // video keyframe
	end    int64  // where the next video frame starts (90 kHz), -1 for audio
}

type viewer struct {
	ch      chan chunk
	started bool // init segment was sent
}

// Source pulls one RTSP stream and fans it out as fragmented MP4 to all viewers.
// It reconnects on its own whenever the stream breaks (e.g. a battery camera
// that went to sleep) as long as someone is watching.
//
// Reconnects are invisible to viewers: the new connection continues the
// timeline of the old one, so players simply keep going. The Reolink NVR cuts
// the picture of battery cameras after a fixed time (about 2:45); once that
// time is known, a new connection is opened shortly before and taken over as
// soon as it delivers a picture ("make before break").
type Source struct {
	ID        string
	Name      string
	URL       string
	KeepAlive bool

	mu        sync.Mutex
	viewers   map[*viewer]struct{}
	audioSubs map[chan []byte]struct{} // raw AAC as ADTS, for the sound mix
	running   bool
	init      []byte
	codecs    string
	gop       []chunk
	live      bool
	lastErr   string

	gen       int           // number of the newest connection
	active    int           // connection whose output is published
	nextBase  int64         // where the next video frame continues (90 kHz)
	seq       uint32        // fMP4 fragment number, continuous across connections
	cutAfter  time.Duration // learned: the NVR stops the picture after this time
	lastStall time.Duration // how long the previous connection lasted, if it stalled
}

var errStalled = errors.New("kein Bild mehr")
var errReplaced = errors.New("durch neue Verbindung ersetzt")

type SourceStatus struct {
	Live    bool   `json:"live"`
	Viewers int    `json:"viewers"`
	Error   string `json:"error,omitempty"`
}

func (s *Source) Status() SourceStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return SourceStatus{Live: s.live, Viewers: len(s.viewers), Error: s.lastErr}
}

// inUse reports whether someone is watching or listening right now.
func (s *Source) inUse() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.viewers) > 0 || len(s.audioSubs) > 0
}

func (s *Source) SetName(name string) {
	s.mu.Lock()
	s.Name = name
	s.mu.Unlock()
}

// Start runs the stream even without viewers (used for KeepAlive).
func (s *Source) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		s.running = true
		go s.run()
	}
}

// Subscribe registers a viewer. The first chunk it receives is the init segment.
func (s *Source) Subscribe() *viewer {
	v := &viewer{ch: make(chan chunk, viewerQueue)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewers == nil {
		s.viewers = make(map[*viewer]struct{})
	}
	s.viewers[v] = struct{}{}
	if s.init != nil {
		s.startViewer(v)
	}
	if !s.running {
		s.running = true
		go s.run()
	}
	return v
}

// SubscribeAudio returns a channel with the camera's sound as ADTS frames. It
// survives reconnects of the camera; it only closes on UnsubscribeAudio.
func (s *Source) SubscribeAudio() chan []byte {
	ch := make(chan []byte, 256)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.audioSubs == nil {
		s.audioSubs = make(map[chan []byte]struct{})
	}
	s.audioSubs[ch] = struct{}{}
	if !s.running {
		s.running = true
		go s.run()
	}
	return ch
}

func (s *Source) UnsubscribeAudio(ch chan []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.audioSubs[ch]; ok {
		delete(s.audioSubs, ch)
		close(ch)
	}
}

func (s *Source) publishAudio(gen int, adts []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen != s.active {
		return
	}
	for ch := range s.audioSubs {
		select {
		case ch <- adts:
		default: // decoder is behind; dropping a frame is better than delay
		}
	}
}

func (s *Source) SetKeepAlive(on bool) {
	s.mu.Lock()
	s.KeepAlive = on
	s.mu.Unlock()
	if on {
		s.Start()
	}
}

func (s *Source) Unsubscribe(v *viewer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.viewers[v]; ok {
		delete(s.viewers, v)
		close(v.ch)
	}
}

// startViewer sends the init segment and the current GOP. Caller holds mu.
func (s *Source) startViewer(v *viewer) {
	v.started = true
	v.ch <- chunk{data: s.init, codecs: s.codecs, end: -1}
	for _, c := range s.gop {
		v.ch <- c
	}
}

func (s *Source) wanted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.viewers) > 0 || len(s.audioSubs) > 0 || s.KeepAlive {
		return true
	}
	s.running = false
	return false
}

// session is one RTSP connection.
type session struct {
	gen       int
	started   time.Time
	cancel    context.CancelFunc
	done      chan error
	activated chan struct{} // closed when its first picture is published
}

// hadPicture reports whether the connection delivered a picture.
func (ss *session) hadPicture() bool {
	select {
	case <-ss.activated:
		return true
	default:
		return false
	}
}

func (s *Source) startSession() *session {
	s.mu.Lock()
	s.gen++
	ss := &session{gen: s.gen, started: time.Now(), done: make(chan error, 1), activated: make(chan struct{})}
	s.mu.Unlock()
	var ctx context.Context
	ctx, ss.cancel = context.WithCancel(context.Background())
	go func() { ss.done <- s.session(ctx, ss) }()
	return ss
}

func (s *Source) run() {
	backoff := time.Second
	var cur *session
	defer func() {
		if cur != nil {
			cur.cancel()
		}
	}()
	check := time.NewTicker(2 * time.Second)
	defer check.Stop()

	for s.wanted() {
		if cur == nil {
			cur = s.startSession()
		}
		var preopen <-chan time.Time
		if d := s.preopenAfter(); d > 0 {
			preopen = time.After(time.Until(cur.started.Add(d)))
		}

		select {
		case <-check.C:
			// loop again: stops when nobody is watching anymore

		case err := <-cur.done:
			lasted := time.Since(cur.started)
			s.sessionEnded(cur, err, lasted)
			hadPicture := cur.hadPicture()
			cur = nil
			if hadPicture || lasted > 30*time.Second {
				// the camera works: the long pauses are only for channels
				// that never deliver
				backoff = time.Second
			}
			if errors.Is(err, errStalled) && hadPicture {
				// the camera stopped sending: asking again wakes it up
				log.Printf("[%s] %v nach %v - verbinde sofort neu", s.Name, err, lasted.Round(time.Second))
				continue
			}
			log.Printf("[%s] stream beendet: %v - neuer Versuch in %v", s.Name, err, backoff)
			time.Sleep(backoff)
			backoff = nextBackoff(backoff)

		case <-preopen:
			// shortly before the NVR cuts the picture: open the next connection
			// and switch over as soon as it has a picture
			next := s.startSession()
			select {
			case <-next.activated:
				cur.cancel()
				<-cur.done
				log.Printf("[%s] nahtlos auf neue Verbindung gewechselt", s.Name)
				cur = next
			case err := <-next.done:
				log.Printf("[%s] Vorab-Verbindung fehlgeschlagen: %v", s.Name, err)
				s.setCutAfter(0) // don't try again for this one
			case err := <-cur.done:
				s.sessionEnded(cur, err, time.Since(cur.started))
				cur = next
			}
		}
	}
}

// nextBackoff: a few quick tries (a waking camera), then longer and longer
// pauses. Every attempt costs the NVR several seconds in which its other
// streams stand still (see deviceGate), so a channel without a camera must
// not keep asking.
func nextBackoff(d time.Duration) time.Duration {
	if d < 5*time.Second {
		return d + time.Second
	}
	return min(2*d, 2*time.Minute)
}

// preopenAfter returns when to open the next connection, or 0.
func (s *Source) preopenAfter() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cutAfter == 0 {
		return 0
	}
	return max(s.cutAfter-20*time.Second, 30*time.Second)
}

func (s *Source) setCutAfter(d time.Duration) {
	s.mu.Lock()
	s.cutAfter = d
	s.mu.Unlock()
}

// sessionEnded records why a connection ended. Viewers stay connected: the
// next connection continues their stream.
func (s *Source) sessionEnded(ss *session, err error, lasted time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ss.gen == s.active {
		s.live = false
	}
	if err != nil {
		s.lastErr = err.Error()
	}
	// The NVR's limit shows as two connections in a row whose picture stopped
	// after about the same, long time. Single gaps happen too and are ignored.
	if !errors.Is(err, errStalled) || lasted < 90*time.Second || lasted > 15*time.Minute {
		s.lastStall = 0
		return
	}
	prev := s.lastStall
	s.lastStall = lasted
	if prev > 0 && (lasted-prev).Abs() < 20*time.Second {
		cut := min(prev, lasted)
		if s.cutAfter == 0 {
			log.Printf("[%s] der NVR stoppt das Bild jeweils nach ca. %v - wechsle kuenftig vorher", s.Name, cut.Round(time.Second))
		}
		s.cutAfter = cut
	}
}

// activate makes a connection the one whose output is published, and returns
// the time its video should start at. If the init segment is unchanged the
// timeline simply continues; otherwise viewers have to start over.
func (s *Source) activate(gen int, init []byte, codecs string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.init == nil || !bytes.Equal(s.init, init) {
		for v := range s.viewers {
			if v.started {
				delete(s.viewers, v)
				close(v.ch)
			}
		}
		s.init, s.codecs, s.gop, s.nextBase = init, codecs, nil, 0
	}
	s.active, s.live, s.lastErr = gen, true, ""
	for v := range s.viewers {
		if !v.started {
			s.startViewer(v)
		}
	}
	return s.nextBase
}

// publish sends a fragment of the active connection. videoEnd is where the
// next video frame starts, or -1 for audio.
func (s *Source) publish(gen int, frag []byte, keyframe bool, videoEnd int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen != s.active {
		return
	}
	if videoEnd >= 0 {
		s.nextBase = videoEnd
	}
	c := chunk{data: frag, key: keyframe, end: videoEnd}
	if keyframe {
		s.gop = s.gop[:0]
	}
	if len(s.gop) < maxGOPCache {
		s.gop = append(s.gop, c)
	}
	for v := range s.viewers {
		if !v.started {
			continue
		}
		select {
		case v.ch <- c:
		default:
			// viewer can't keep up; it will reconnect
			delete(s.viewers, v)
			close(v.ch)
		}
	}
}

// session runs one RTSP connection until it fails or is cancelled.
func (s *Source) session(ctx context.Context, ss *session) error {
	u, err := base.ParseURL(s.URL)
	if err != nil {
		return err
	}
	tcp := gortsplib.ProtocolTCP
	c := gortsplib.Client{
		Scheme:   u.Scheme,
		Host:     u.Host,
		Protocol: &tcp,
		// Requests: a Reolink NVR sometimes takes ~9 s for a DESCRIBE.
		// A stream that goes quiet is caught much earlier by stalled().
		ReadTimeout: requestTimeout,
	}
	m := &muxer{src: s, gen: ss.gen, activated: ss.activated, gate: gateFor(u.Host)}
	if err := m.gate.acquire(ctx); err != nil {
		return errReplaced
	}
	err = s.connect(&c, u, m)
	m.gate.release()
	defer c.Close()
	if err != nil {
		return err
	}
	log.Printf("[%s] verbunden", s.Name)

	// A sleeping camera doesn't always close the connection: the NVR may keep
	// it open with sound or keepalives but no picture. Reconnect then, which
	// also wakes the camera up.
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			c.Close()
			<-done
			return errReplaced
		case <-tick.C:
			if err := m.stalled(); err != nil {
				c.Close()
				<-done
				return err
			}
		}
	}
}

// connect sets up and starts one RTSP connection. The caller holds the gate
// of the device.
func (s *Source) connect(c *gortsplib.Client, u *base.URL, m *muxer) error {
	if err := c.Start(); err != nil {
		return err
	}
	desc, _, err := c.Describe(u)
	if err != nil {
		return err
	}


	var medias []*description.Media
	var h264f *format.H264
	var h265f *format.H265
	if medi := desc.FindFormat(&h264f); medi != nil {
		m.videoMedia, m.videoFormat = medi, h264f
		m.sps, m.pps = h264f.SPS, h264f.PPS
	} else if medi := desc.FindFormat(&h265f); medi != nil {
		m.videoMedia, m.videoFormat = medi, h265f
		m.vps, m.sps, m.pps = h265f.VPS, h265f.SPS, h265f.PPS
	} else {
		return errors.New("kein H.264/H.265 Video im Stream")
	}
	medias = append(medias, m.videoMedia)

	var aacf *format.MPEG4Audio
	if medi := desc.FindFormat(&aacf); medi != nil && aacf.Config != nil {
		m.audioMedia, m.audioFormat = medi, aacf
		medias = append(medias, medi)
	} else {
		log.Printf("[%s] kein AAC-Ton im Stream", s.Name)
	}

	if err := c.SetupAll(desc.BaseURL, medias); err != nil {
		return err
	}
	if err := m.setup(c); err != nil {
		return err
	}
	m.mu.Lock()
	m.since = time.Now()
	m.mu.Unlock()
	_, err = c.Play(nil)
	return err
}

// requestTimeout is how long an RTSP request may take.
const requestTimeout = 25 * time.Second

// deviceGate lets only one connection at a time talk to a device while it is
// being set up. The Reolink NVR handles RTSP requests one after the other:
// while it works on a DESCRIBE (seen taking ~9 s) it answers nothing else and
// holds back the pictures of its running streams too. Parallel setups only
// made every request wait longer, and the held-back pictures looked like
// stalled streams, which reconnected and blocked the NVR again.
type deviceGate struct {
	sem chan struct{}

	mu       sync.Mutex
	busy     int       // setups in progress
	lastBusy time.Time // when the last one finished
}

var (
	gatesMu sync.Mutex
	gates   = map[string]*deviceGate{}
)

func gateFor(host string) *deviceGate {
	gatesMu.Lock()
	defer gatesMu.Unlock()
	g := gates[host]
	if g == nil {
		g = &deviceGate{sem: make(chan struct{}, 1)}
		gates[host] = g
	}
	return g
}

func (g *deviceGate) acquire(ctx context.Context) error {
	select {
	case g.sem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	g.mu.Lock()
	g.busy++
	g.mu.Unlock()
	return nil
}

func (g *deviceGate) release() {
	g.mu.Lock()
	g.busy--
	g.lastBusy = time.Now()
	g.mu.Unlock()
	<-g.sem
}

// quietSince returns since when the device was free to send pictures: zero
// while a setup is in progress.
func (g *deviceGate) quietSince() (time.Time, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.lastBusy, g.busy == 0
}

// muxer converts RTP access units into fMP4 fragments, one sample per fragment
// for low latency.
type muxer struct {
	src       *Source
	gen       int
	activated chan struct{}
	gate      *deviceGate
	base      int64 // output time of this connection's first frame (90 kHz)

	videoMedia  *description.Media
	videoFormat format.Format
	audioMedia  *description.Media
	audioFormat *format.MPEG4Audio

	vps, sps, pps []byte

	mu      sync.Mutex
	started bool
	origin  int64 // first video DTS (90 kHz); all timestamps are relative to it
	pending *fmp4.Sample
	pendDTS int64
	pendKey bool
	h264DTS *h264.DTSExtractor
	h265DTS *h265.DTSExtractor
	buf     seekablebuffer.Buffer

	since     time.Time // connected
	lastVideo time.Time // last video frame that went out
	dtsErrors int
}

const (
	firstFrameTimeout = 15 * time.Second // a waking camera needs a moment
	frameTimeout      = 4 * time.Second  // the NVR has gaps of 1-3 s now and then
)

// stalled reports when no picture arrived for too long.
// Time in which the device was busy setting up another connection doesn't
// count: it holds back pictures meanwhile (see deviceGate).
func (m *muxer) stalled() error {
	free, ok := m.gate.quietSince()
	if !ok {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastVideo.IsZero() {
		if time.Since(later(m.since, free)) > firstFrameTimeout {
			return fmt.Errorf("kein Bild nach %v", firstFrameTimeout)
		}
		return nil
	}
	if time.Since(later(m.lastVideo, free)) > frameTimeout {
		return fmt.Errorf("%w seit %v", errStalled, frameTimeout)
	}
	return nil
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// dtsError logs the first few timestamp errors of a connection.
func (m *muxer) dtsError(err error) {
	m.dtsErrors++
	if m.dtsErrors <= 3 {
		log.Printf("[%s] Zeitstempel-Fehler: %v", m.src.Name, err)
	}
}

func (m *muxer) setup(c *gortsplib.Client) error {
	switch f := m.videoFormat.(type) {
	case *format.H264:
		dec, err := f.CreateDecoder()
		if err != nil {
			return err
		}
		c.OnPacketRTP(m.videoMedia, f, func(pkt *rtp.Packet) {
			pts, ok := c.PacketPTS(m.videoMedia, pkt)
			if !ok {
				return
			}
			au, err := dec.Decode(pkt)
			if err != nil {
				return
			}
			m.onH264(au, pts)
		})
	case *format.H265:
		dec, err := f.CreateDecoder()
		if err != nil {
			return err
		}
		c.OnPacketRTP(m.videoMedia, f, func(pkt *rtp.Packet) {
			pts, ok := c.PacketPTS(m.videoMedia, pkt)
			if !ok {
				return
			}
			au, err := dec.Decode(pkt)
			if err != nil {
				return
			}
			m.onH265(au, pts)
		})
	}

	if m.audioFormat != nil {
		dec, err := m.audioFormat.CreateDecoder()
		if err != nil {
			return err
		}
		c.OnPacketRTP(m.audioMedia, m.audioFormat, func(pkt *rtp.Packet) {
			pts, ok := c.PacketPTS(m.audioMedia, pkt)
			if !ok {
				return
			}
			aus, err := dec.Decode(pkt)
			if err != nil {
				return
			}
			m.onAAC(aus, pts)
		})
	}
	return nil
}

func (m *muxer) onH264(au [][]byte, pts int64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, nalu := range au {
		if len(nalu) == 0 {
			continue
		}
		switch h264.NALUType(nalu[0] & 0x1f) {
		case h264.NALUTypeSPS:
			m.sps = nalu
		case h264.NALUTypePPS:
			m.pps = nalu
		}
	}

	key := h264.IsRandomAccess(au)
	if !m.started {
		if !key || m.sps == nil || m.pps == nil {
			return
		}
		m.h264DTS = h264.NewDTSExtractor()
		if !m.start(&fmp4.CodecH264{SPS: m.sps, PPS: m.pps}, h264Codec(m.sps)) {
			return
		}
	}

	if key {
		au = withParams(au, func(n []byte) int { return int(n[0] & 0x1f) }, m.sps, m.pps)
	}

	dts, err := m.h264DTS.Extract(au, pts)
	if err != nil {
		m.dtsError(err)
		return
	}
	sample, err := fmp4.NewSampleH264(int32(pts-dts), au)
	if err != nil {
		return
	}
	m.pushVideo(sample, dts, key)
}

func (m *muxer) onH265(au [][]byte, pts int64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, nalu := range au {
		if len(nalu) < 2 {
			continue
		}
		switch h265.NALUType((nalu[0] >> 1) & 0x3f) {
		case h265.NALUType_VPS_NUT:
			m.vps = nalu
		case h265.NALUType_SPS_NUT:
			m.sps = nalu
		case h265.NALUType_PPS_NUT:
			m.pps = nalu
		}
	}

	key := h265.IsRandomAccess(au)
	if !m.started {
		if !key || m.vps == nil || m.sps == nil || m.pps == nil {
			return
		}
		m.h265DTS = h265.NewDTSExtractor()
		if !m.start(&fmp4.CodecH265{VPS: m.vps, SPS: m.sps, PPS: m.pps}, h265Codec(m.sps)) {
			return
		}
	}

	if key {
		au = withParams(au, func(n []byte) int { return int((n[0] >> 1) & 0x3f) }, m.vps, m.sps, m.pps)
	}

	dts, err := m.h265DTS.Extract(au, pts)
	if err != nil {
		m.dtsError(err)
		return
	}
	sample, err := fmp4.NewSampleH265(int32(pts-dts), au)
	if err != nil {
		return
	}
	m.pushVideo(sample, dts, key)
}

// start builds and publishes the init segment. Caller holds mu.
func (m *muxer) start(video fmp4.Codec, videoCodec string) bool {
	init := fmp4.Init{Tracks: []*fmp4.InitTrack{{
		ID:        videoTrackID,
		TimeScale: videoClock,
		Codec:     video,
	}}}
	codecs := videoCodec
	if m.audioFormat != nil {
		init.Tracks = append(init.Tracks, &fmp4.InitTrack{
			ID:        audioTrackID,
			TimeScale: uint32(m.audioFormat.Config.SampleRate),
			Codec:     &fmp4.CodecMPEG4Audio{Config: *m.audioFormat.Config},
		})
		codecs += fmt.Sprintf(",mp4a.40.%d", m.audioFormat.Config.Type)
	}

	m.buf.Reset()
	if err := init.Marshal(&m.buf); err != nil {
		log.Printf("[%s] init: %v", m.src.Name, err)
		return false
	}
	m.started = true
	m.origin = -1
	m.base = m.src.activate(m.gen, clone(m.buf.Bytes()), codecs)
	close(m.activated)
	return true
}

// pushVideo emits the previous video sample, now that its duration is known.
// Caller holds mu.
func (m *muxer) pushVideo(sample *fmp4.Sample, dts int64, key bool) {
	if m.origin < 0 {
		m.origin = dts
	}
	dts -= m.origin
	if dts < 0 {
		return
	}

	if m.pending != nil {
		dur := dts - m.pendDTS
		if dur <= 0 {
			dur = 1
		}
		m.pending.Duration = uint32(dur)
		at := m.base + m.pendDTS
		m.emit(videoTrackID, uint64(at), m.pending, m.pendKey, at+dur)
	}
	m.pending, m.pendDTS, m.pendKey = sample, dts, key
	m.lastVideo = time.Now()
}

func (m *muxer) onAAC(aus [][]byte, pts int64) {
	cfg := m.audioFormat.Config
	pkts := make(mpeg4audio.ADTSPackets, len(aus))
	for i, au := range aus {
		pkts[i] = &mpeg4audio.ADTSPacket{Type: cfg.Type, SampleRate: cfg.SampleRate, ChannelConfig: cfg.ChannelConfig, ChannelCount: cfg.ChannelCount, AU: au}
	}
	if adts, err := pkts.Marshal(); err == nil {
		m.src.publishAudio(m.gen, adts)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.started || m.origin < 0 {
		return
	}
	rate := int64(cfg.SampleRate)
	// convert the video origin and this connection's start into the audio clock
	start := pts + (m.base-m.origin)*rate/videoClock
	for i, au := range aus {
		t := start + int64(i)*1024
		if t < 0 {
			continue
		}
		m.emit(audioTrackID, uint64(t), &fmp4.Sample{Duration: 1024, Payload: au}, false, -1)
	}
}

// emit writes one sample as a moof+mdat fragment. Caller holds mu.
func (m *muxer) emit(track int, baseTime uint64, sample *fmp4.Sample, key bool, videoEnd int64) {
	part := fmp4.Part{
		SequenceNumber: m.src.nextSeq(),
		Tracks: []*fmp4.PartTrack{{
			ID:       track,
			BaseTime: baseTime,
			Samples:  []*fmp4.Sample{sample},
		}},
	}
	m.buf.Reset()
	if err := part.Marshal(&m.buf); err != nil {
		return
	}
	m.src.publish(m.gen, clone(m.buf.Bytes()), key, videoEnd)
}

func (s *Source) nextSeq() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	return s.seq
}

// withParams prepends the parameter sets that a keyframe doesn't carry in-band
// (many cameras send them only in the SDP, or only some of them), as decoders
// need them there. typeOf returns the NAL unit type.
func withParams(au [][]byte, typeOf func([]byte) int, params ...[]byte) [][]byte {
	have := map[int]bool{}
	for _, n := range au {
		if len(n) > 0 {
			have[typeOf(n)] = true
		}
	}
	var missing [][]byte
	for _, p := range params {
		if len(p) > 0 && !have[typeOf(p)] {
			missing = append(missing, p)
		}
	}
	if len(missing) == 0 {
		return au
	}
	return append(missing, au...)
}

func clone(b []byte) []byte {
	return append([]byte(nil), b...)
}

// h264Codec returns the RFC 6381 codec string, e.g. "avc1.64001f".
func h264Codec(sps []byte) string {
	if len(sps) < 4 {
		return "avc1.42e01e"
	}
	return fmt.Sprintf("avc1.%02x%02x%02x", sps[1], sps[2], sps[3])
}

func h265Codec(spsb []byte) string {
	var sps h265.SPS
	if err := sps.Unmarshal(spsb); err != nil {
		return "hvc1.1.6.L120.90"
	}
	ptl := sps.ProfileTierLevel
	return fmt.Sprintf("hvc1.%d.6.L%d.90", ptl.GeneralProfileIdc, ptl.GeneralLevelIdc)
}
