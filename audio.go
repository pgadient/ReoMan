package main

// Background sound: the server decodes the sound of the chosen cameras, mixes
// it and sends it as one MP3 stream, like an internet radio. Phones keep
// playing such a stream with the screen locked, which they don't do for video.
// Decoding and encoding is done by ffmpeg.

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	mixRate      = 16000        // Hz, mono
	mixFrame     = mixRate / 50 // 20 ms
	maxMixBuffer = mixRate / 2  // per camera; more means we're lagging
	keepOnLag    = mixRate / 5  // keep 200 ms when trimming
)

func findFFmpeg(configured string) string {
	if configured != "" {
		return configured
	}
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	return ""
}

// decoder turns one camera's sound into 16 kHz PCM, shared by all listeners.
type decoder struct {
	src    *Source
	ffmpeg string

	mu     sync.Mutex
	subs   map[chan []int16]struct{}
	cancel context.CancelFunc
	level  float64 // dBFS of the last 100 ms
	at     time.Time
}

func (d *decoder) acquire() chan []int16 {
	ch := make(chan []int16, 128)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.subs == nil {
		d.subs = map[chan []int16]struct{}{}
	}
	d.subs[ch] = struct{}{}
	if d.cancel == nil {
		ctx, cancel := context.WithCancel(context.Background())
		d.cancel = cancel
		go d.run(ctx)
	}
	return ch
}

func (d *decoder) release(ch chan []int16) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.subs, ch)
	if len(d.subs) == 0 && d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
}

// Level returns the current loudness in dBFS, or -100 when there is no sound.
func (d *decoder) Level() float64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cancel == nil || time.Since(d.at) > time.Second {
		return -100
	}
	return d.level
}

func (d *decoder) run(ctx context.Context) {
	for ctx.Err() == nil {
		if err := d.decode(ctx); err != nil && ctx.Err() == nil {
			log.Printf("[%s] Ton-Decoder: %v", d.src.Name, err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

func (d *decoder) decode(ctx context.Context) error {
	adts := d.src.SubscribeAudio()
	defer d.src.UnsubscribeAudio(adts)

	cmd := exec.CommandContext(ctx, d.ffmpeg,
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-fflags", "nobuffer", "-probesize", "32", "-analyzeduration", "0",
		"-f", "aac", "-i", "pipe:0",
		"-f", "s16le", "-ac", "1", "-ar", strconv.Itoa(mixRate), "-flush_packets", "1", "pipe:1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	defer cmd.Wait() //nolint:errcheck

	go func() {
		defer stdin.Close()
		for {
			select {
			case b := <-adts:
				if _, err := stdin.Write(b); err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	r := bufio.NewReaderSize(stdout, 8192)
	buf := make([]byte, mixFrame*2)
	var sum float64
	var n int
	for {
		if _, err := io.ReadFull(r, buf); err != nil {
			return err
		}
		pcm := make([]int16, mixFrame)
		for i := range pcm {
			pcm[i] = int16(binary.LittleEndian.Uint16(buf[i*2:]))
			f := float64(pcm[i]) / 32768
			sum += f * f
		}
		n += len(pcm)

		d.mu.Lock()
		if n >= mixRate/10 {
			d.level = 10 * math.Log10(sum/float64(n)+1e-12)
			d.at = time.Now()
			sum, n = 0, 0
		}
		for ch := range d.subs {
			select {
			case ch <- pcm:
			default:
			}
		}
		d.mu.Unlock()
	}
}

// handleMix streams the mixed sound of ?ids=a,b,c with volumes ?v=1,0.5,2 as MP3.
func (a *app) handleMix(w http.ResponseWriter, r *http.Request) {
	if a.ffmpeg == "" {
		http.Error(w, "ffmpeg nicht gefunden", http.StatusNotImplemented)
		return
	}
	ids := strings.Split(r.URL.Query().Get("ids"), ",")
	vols := strings.Split(r.URL.Query().Get("v"), ",")

	type input struct {
		dec  *decoder
		ch   chan []int16
		gain float64
		buf  []int16
	}
	var inputs []*input
	for i, id := range ids {
		dec := a.decoder(id)
		if dec == nil {
			continue
		}
		gain := 1.0
		if i < len(vols) {
			if g, err := strconv.ParseFloat(vols[i], 64); err == nil {
				gain = math.Max(0, math.Min(3, g))
			}
		}
		in := &input{dec: dec, ch: dec.acquire(), gain: gain}
		defer dec.release(in.ch)
		inputs = append(inputs, in)
	}
	if len(inputs) == 0 {
		http.Error(w, "keine Kamera gewählt", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	enc := exec.CommandContext(ctx, a.ffmpeg,
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "s16le", "-ar", strconv.Itoa(mixRate), "-ac", "1", "-i", "pipe:0",
		"-c:a", "libmp3lame", "-b:a", "64k", "-ar", "44100",
		"-write_xing", "0", "-id3v2_version", "0", "-flush_packets", "1", "-f", "mp3", "pipe:1")
	stdin, err := enc.StdinPipe()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	stdout, err := enc.StdoutPipe()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	enc.Stderr = os.Stderr
	if err := enc.Start(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer enc.Wait() //nolint:errcheck

	// mixer: produces samples at wall-clock pace, silence where a camera
	// has nothing (sleeping), so the stream never stops
	go func() {
		defer stdin.Close()
		start := time.Now()
		var sent int64
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		// a little silence up front so players start quickly
		out := make([]byte, mixRate/4*2)
		if _, err := stdin.Write(out); err != nil {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			for _, in := range inputs {
			drain:
				for {
					select {
					case p := <-in.ch:
						in.buf = append(in.buf, p...)
					default:
						break drain
					}
				}
				if len(in.buf) > maxMixBuffer {
					in.buf = append(in.buf[:0], in.buf[len(in.buf)-keepOnLag:]...)
				}
			}

			want := int64(time.Since(start).Seconds()*mixRate) - sent
			if want <= 0 {
				continue
			}
			out = out[:0]
			for i := int64(0); i < want; i++ {
				var s float64
				for _, in := range inputs {
					if int(i) < len(in.buf) {
						s += float64(in.buf[i]) * in.gain
					}
				}
				s = math.Max(-32768, math.Min(32767, s))
				out = binary.LittleEndian.AppendUint16(out, uint16(int16(s)))
			}
			for _, in := range inputs {
				in.buf = in.buf[min(int(want), len(in.buf)):]
			}
			sent += want
			if _, err := stdin.Write(out); err != nil {
				return
			}
		}
	}()

	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	buf := make([]byte, 4096)
	for {
		n, err := stdout.Read(buf)
		if n > 0 {
			rc.SetWriteDeadline(time.Now().Add(15 * time.Second)) //nolint:errcheck
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			rc.Flush() //nolint:errcheck
		}
		if err != nil {
			return
		}
	}
}

func (a *app) handleLevels(w http.ResponseWriter, _ *http.Request) {
	a.mu.Lock()
	out := map[string]float64{}
	for id, d := range a.decoders {
		if l := d.Level(); l > -100 {
			out[id] = math.Round(l*10) / 10
		}
	}
	a.mu.Unlock()
	writeJSON(w, out)
}

// decoder returns the shared decoder of a camera.
func (a *app) decoder(id string) *decoder {
	a.mu.Lock()
	defer a.mu.Unlock()
	cam := a.cams[id]
	if cam == nil {
		return nil
	}
	d := a.decoders[id]
	if d == nil {
		d = &decoder{src: cam.src, ffmpeg: a.ffmpeg}
		a.decoders[id] = d
	}
	return d
}
