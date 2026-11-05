package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Channel is one camera slot of a device as reported by its HTTP API.
type Channel struct {
	Number   int // 1-based, as in the Reolink app
	Name     string
	Online   bool
	Sleeping bool
}

// Battery of a battery camera (Argus etc.).
type Battery struct {
	Percent  int  `json:"percent"`
	Charging bool `json:"charging"`
	Adapter  bool `json:"adapter"` // on USB power or solar panel
}

// DevInfo describes a Reolink device.
type DevInfo struct {
	Model    string `json:"model"`
	Name     string `json:"name"`
	Type     string `json:"type"` // "NVR", "IPC", "HOMEHUB", ...
	Channels int    `json:"channels"`
	Firmware string `json:"firmware"`
}

var errLogin = errors.New("Benutzername oder Passwort falsch")

// reolinkClient talks to the Reolink HTTP API of one device. Devices use a
// self-signed certificate, so HTTPS is used without verification (local
// network only); plain HTTP is tried as fallback.
type reolinkClient struct {
	cfg  DeviceConfig
	http *http.Client

	mu      sync.Mutex
	scheme  string
	token   string
	expires time.Time
}

var insecureTransport = &http.Transport{
	TLSClientConfig:     &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
	MaxIdleConnsPerHost: 2,
}

func newReolinkClient(cfg DeviceConfig) *reolinkClient {
	return &reolinkClient{
		cfg:  cfg,
		http: &http.Client{Timeout: 8 * time.Second, Transport: insecureTransport},
	}
}

type apiResp struct {
	Cmd   string          `json:"cmd"`
	Code  int             `json:"code"`
	Value json.RawMessage `json:"value"`
	Error *struct {
		Detail  string `json:"detail"`
		RspCode int    `json:"rspCode"`
	} `json:"error"`
}

type apiError struct {
	cmd     string
	detail  string
	rspCode int
}

func (e *apiError) Error() string { return e.cmd + ": " + e.detail }

func (n *reolinkClient) post(scheme, cmd, token string, param any) (json.RawMessage, error) {
	req := []map[string]any{{"cmd": cmd, "action": 0}}
	if param != nil {
		req[0]["param"] = param
	}
	body, _ := json.Marshal(req)

	q := url.Values{"cmd": {cmd}}
	if token != "" {
		q.Set("token", token)
	}
	res, err := n.http.Post(scheme+"://"+n.cfg.Host+"/api.cgi?"+q.Encode(), "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", cmd, res.StatusCode)
	}

	var out []apiResp
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("%s: keine Reolink-Antwort", cmd)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: leere Antwort", cmd)
	}
	if out[0].Code != 0 {
		e := &apiError{cmd: cmd, detail: "code " + strconv.Itoa(out[0].Code)}
		if out[0].Error != nil {
			e.detail, e.rspCode = out[0].Error.Detail, out[0].Error.RspCode
		}
		return nil, e
	}
	return out[0].Value, nil
}

// login gets a token, trying HTTPS first. Caller holds mu.
func (n *reolinkClient) login() error {
	schemes := []string{"https", "http"}
	if n.scheme != "" {
		schemes = []string{n.scheme}
	}
	var lastErr error
	for _, scheme := range schemes {
		v, err := n.post(scheme, "Login", "", map[string]any{
			"User": map[string]any{"Version": "0", "userName": n.cfg.User, "password": n.cfg.Password},
		})
		if err != nil {
			var ae *apiError
			if errors.As(err, &ae) {
				// the device answered, so credentials are wrong or the user is locked
				return fmt.Errorf("%w (%s)", errLogin, ae.detail)
			}
			lastErr = err
			continue
		}
		var r struct {
			Token struct {
				Name      string `json:"name"`
				LeaseTime int    `json:"leaseTime"`
			} `json:"Token"`
		}
		if json.Unmarshal(v, &r) != nil || r.Token.Name == "" {
			return errors.New("Login: kein Token erhalten")
		}
		lease := time.Duration(r.Token.LeaseTime) * time.Second
		if lease <= 0 || lease > time.Hour {
			lease = time.Hour
		}
		n.scheme, n.token, n.expires = scheme, r.Token.Name, time.Now().Add(lease-time.Minute)
		return nil
	}
	n.scheme = ""
	if lastErr == nil {
		lastErr = errors.New("keine Verbindung")
	}
	return lastErr
}

// call runs a command with a cached token, logging in again when needed.
func (n *reolinkClient) call(cmd string, param any) (json.RawMessage, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for attempt := 0; ; attempt++ {
		if n.token == "" || time.Now().After(n.expires) {
			if err := n.login(); err != nil {
				return nil, err
			}
		}
		v, err := n.post(n.scheme, cmd, n.token, param)
		var ae *apiError
		if err != nil && errors.As(err, &ae) && ae.rspCode == -6 && attempt == 0 {
			n.token = "" // token expired on the device
			continue
		}
		return v, err
	}
}

func (n *reolinkClient) DevInfo() (DevInfo, error) {
	v, err := n.call("GetDevInfo", nil)
	if err != nil {
		return DevInfo{}, err
	}
	var r struct {
		DevInfo struct {
			Model      string `json:"model"`
			Name       string `json:"name"`
			ExactType  string `json:"exactType"`
			Type       string `json:"type"`
			ChannelNum int    `json:"channelNum"`
			FirmVer    string `json:"firmVer"`
		} `json:"DevInfo"`
	}
	if err := json.Unmarshal(v, &r); err != nil {
		return DevInfo{}, err
	}
	d := r.DevInfo
	typ := d.ExactType
	if typ == "" {
		typ = d.Type
	}
	if d.ChannelNum < 1 {
		d.ChannelNum = 1
	}
	return DevInfo{Model: d.Model, Name: d.Name, Type: strings.ToUpper(typ), Channels: d.ChannelNum, Firmware: d.FirmVer}, nil
}

// Channels lists the camera channels. Single cameras have no channel list
// and report one channel named like the device.
func (n *reolinkClient) Channels(info DevInfo) ([]Channel, error) {
	if info.Type != "NVR" && info.Type != "HOMEHUB" && info.Channels <= 1 {
		return []Channel{{Number: 1, Name: info.Name, Online: true}}, nil
	}
	v, err := n.call("GetChannelstatus", nil)
	if err != nil {
		return nil, err
	}
	var r struct {
		Status []struct {
			Channel int    `json:"channel"`
			Name    string `json:"name"`
			Online  int    `json:"online"`
			Sleep   int    `json:"sleep"`
		} `json:"status"`
	}
	if err := json.Unmarshal(v, &r); err != nil {
		return nil, err
	}
	chans := make([]Channel, 0, len(r.Status))
	for _, s := range r.Status {
		name := s.Name
		if name == "" {
			name = "Kanal " + strconv.Itoa(s.Channel+1)
		}
		chans = append(chans, Channel{Number: s.Channel + 1, Name: name, Online: s.Online == 1, Sleeping: s.Sleep == 1})
	}
	return chans, nil
}

// BatteryChannels returns the channels (1-based) that have a battery. Only
// those may be asked for battery info: for other channels the NVR answers
// with random numbers.
func (n *reolinkClient) BatteryChannels() (map[int]bool, error) {
	v, err := n.call("GetAbility", map[string]any{"User": map[string]any{"userName": n.cfg.User}})
	if err != nil {
		return nil, err
	}
	var r struct {
		Ability struct {
			AbilityChn []struct {
				Battery struct {
					Ver int `json:"ver"`
				} `json:"battery"`
			} `json:"abilityChn"`
		} `json:"Ability"`
	}
	if err := json.Unmarshal(v, &r); err != nil {
		return nil, err
	}
	out := map[int]bool{}
	for i, c := range r.Ability.AbilityChn {
		if c.Battery.Ver > 0 {
			out[i+1] = true
		}
	}
	return out, nil
}

// Battery returns the battery state of a channel.
func (n *reolinkClient) Battery(channel int) (*Battery, error) {
	v, err := n.call("GetBatteryInfo", map[string]any{"channel": channel - 1})
	if err != nil {
		return nil, err
	}
	// depending on the firmware the states are numbers or words
	var r struct {
		Battery struct {
			BatteryPercent int `json:"batteryPercent"`
			ChargeStatus   any `json:"chargeStatus"`
			AdapterStatus  any `json:"adapterStatus"`
		} `json:"Battery"`
	}
	if err := json.Unmarshal(v, &r); err != nil {
		return nil, err
	}
	p := r.Battery.BatteryPercent
	if p < 0 || p > 100 {
		return nil, errors.New("ungueltiger Akkustand")
	}
	b := &Battery{Percent: p}
	switch s := r.Battery.ChargeStatus.(type) {
	case float64:
		b.Charging = s == 1 // 0 = not charging, 1 = charging, 2 = full
	case string:
		b.Charging = s == "charging"
	}
	switch s := r.Battery.AdapterStatus.(type) {
	case float64:
		b.Adapter = s != 0
	case string:
		b.Adapter = s != "" && s != "none"
	}
	return b, nil
}

// rtspURL builds the Reolink RTSP URL for a channel.
func rtspURL(d DeviceConfig, channel int, stream string) string {
	if stream != "main" {
		stream = "sub"
	}
	u := url.URL{
		Scheme: "rtsp",
		User:   url.UserPassword(d.User, d.Password),
		Host:   fmt.Sprintf("%s:%d", d.Host, d.rtspPort()),
		Path:   fmt.Sprintf("/h264Preview_%02d_%s", channel, stream),
	}
	return u.String()
}
