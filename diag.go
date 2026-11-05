package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// runDiag prints what each device reports, to find out why something (e.g.
// the battery level) doesn't show. Passwords are never printed.
func runDiag(cfg *Config) {
	for _, dc := range cfg.Devices {
		fmt.Printf("\n===== %s (Benutzer %s) =====\n", dc.Host, dc.User)
		c := newReolinkClient(dc)
		info, err := c.DevInfo()
		if err != nil {
			fmt.Println("GetDevInfo:", err)
			continue
		}
		fmt.Printf("Geraet: %+v\n", info)

		raw, err := c.call("GetChannelstatus", nil)
		fmt.Println("GetChannelstatus:", string(raw), errText(err))

		chans, _ := c.Channels(info)
		withBattery, err := c.BatteryChannels()
		fmt.Printf("Kanaele mit Akku: %v %s\n", withBattery, errText(err))
		for _, ch := range chans {
			if !withBattery[ch.Number] {
				continue
			}
			raw, err := c.call("GetBatteryInfo", map[string]any{"channel": ch.Number - 1})
			fmt.Printf("Kanal %d GetBatteryInfo: %s %s\n", ch.Number, raw, errText(err))
			b, err := c.Battery(ch.Number)
			fmt.Printf("Kanal %d (%s) ausgewertet: %+v %s\n", ch.Number, ch.Name, b, errText(err))
		}

		raw, err = c.call("GetAbility", map[string]any{"User": map[string]any{"userName": dc.User}})
		if err != nil {
			fmt.Println("GetAbility:", err)
			continue
		}
		var v any
		json.Unmarshal(raw, &v) //nolint:errcheck
		var hits []string
		findKeys(v, "", func(path string, val any) {
			l := strings.ToLower(path)
			if strings.Contains(l, "batter") || strings.Contains(l, "sleep") || strings.Contains(l, "power") {
				hits = append(hits, fmt.Sprintf("%s = %v", path, val))
			}
		})
		sort.Strings(hits)
		fmt.Println("GetAbility (Batterie/Schlaf):")
		for _, h := range hits {
			fmt.Println("  ", h)
		}
	}
}

// runProbe streams one camera for a while and prints per second how much
// arrives, to see whether and when a stream stalls.
func runProbe(cfg *Config, host string, channel int, stream string, seconds int) {
	dc := cfg.device(host)
	if dc == nil {
		fmt.Println("Geraet nicht in config.json:", host)
		return
	}
	src := &Source{ID: "probe", Name: fmt.Sprintf("%s ch%d", host, channel), URL: rtspURL(*dc, channel, stream)}
	v := src.Subscribe()
	audio := src.SubscribeAudio()
	start := time.Now()
	var frags, bytes, audioFrames int
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for time.Since(start) < time.Duration(seconds)*time.Second {
		select {
		case c, ok := <-v.ch:
			if !ok {
				fmt.Printf("%5.1fs  Stream vom Server beendet, neuer Viewer\n", time.Since(start).Seconds())
				v = src.Subscribe()
				continue
			}
			if c.codecs != "" {
				fmt.Printf("%5.1fs  Init-Segment, Codecs %s\n", time.Since(start).Seconds(), c.codecs)
			}
			frags++
			bytes += len(c.data)
		case <-audio:
			audioFrames++
		case <-tick.C:
			st := src.Status()
			fmt.Printf("%5.1fs  %3d Fragmente  %7d Bytes  %3d Ton-Pakete  live=%v %s\n",
				time.Since(start).Seconds(), frags, bytes, audioFrames, st.Live, st.Error)
			frags, bytes, audioFrames = 0, 0, 0
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return "FEHLER: " + err.Error()
}

func findKeys(v any, path string, f func(string, any)) {
	switch t := v.(type) {
	case map[string]any:
		for k, vv := range t {
			findKeys(vv, path+"."+k, f)
		}
	case []any:
		for i, vv := range t {
			findKeys(vv, fmt.Sprintf("%s[%d]", path, i), f)
		}
	default:
		f(path, v)
	}
}
