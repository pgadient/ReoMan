package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Config is read from config.json next to the program (Mac app: in
// ~/Library/Application Support/ReoMan, see desktop.go). Devices and the
// "Dauerbetrieb" switches can also be changed from the web page; the file is
// then rewritten. Passwords are never stored in plain text: the web password
// as a hash, device passwords sealed (see secret.go).
type Config struct {
	configFile

	path    string
	secrets *secrets
	mu      sync.Mutex
}

// configFile is what config.json contains.
type configFile struct {
	// Address the web server listens on, e.g. ":8080".
	Listen string `json:"listen"`
	// Password for the web page, only to set or change it by hand: on start it
	// is replaced by PasswordHash. Without one, the web page asks for it on the
	// first visit.
	Password     string `json:"password,omitempty"`
	PasswordHash string `json:"password_hash,omitempty"`
	// Only accept clients from private networks (LAN, VPN). Strongly recommended.
	LANOnly bool `json:"lan_only"`

	// Reolink NVRs and cameras.
	Devices []DeviceConfig `json:"devices"`

	// "sub" (small, H.264, recommended) or "main" (full resolution).
	Stream string `json:"stream"`

	// Optional. If empty, all channels of all devices are shown.
	Cameras []CameraConfig `json:"cameras,omitempty"`

	// IDs of cameras that are kept running without viewers.
	KeepAlive []string `json:"keep_alive,omitempty"`

	// Path to ffmpeg, used for the background sound mix. Optional, searched in PATH.
	FFmpeg string `json:"ffmpeg,omitempty"`

	// Install new versions from GitHub on its own while nobody is watching.
	// Default: off; new versions are only shown, one click installs them.
	// Switched on the settings page.
	AutoUpdate *bool `json:"auto_update,omitempty"`

	// Where "Report bug" mails go. Default: debug@pcproblem.ch.
	SupportEmail string `json:"support_email,omitempty"`

	// Windows: device passwords are sealed for this computer, because ReoMan
	// runs as a service with its own account. Set and cleared by ReoMan.
	MachineSecrets bool `json:"machine_secrets,omitempty"`

	// Deprecated: single device of older versions, moved into Devices on load.
	NVR *DeviceConfig `json:"nvr,omitempty"`
}

type DeviceConfig struct {
	Name     string `json:"name,omitempty"`
	Host     string `json:"host"`
	User     string `json:"user"`
	Password string `json:"password"` // plain in memory, sealed in the file
	RTSPPort int    `json:"rtsp_port,omitempty"`

	// set when the stored password could not be decrypted
	SealErr string `json:"-"`
}

func (d DeviceConfig) rtspPort() int {
	if d.RTSPPort == 0 {
		return 554
	}
	return d.RTSPPort
}

type CameraConfig struct {
	Name string `json:"name"`
	// Host of the device; empty = first device.
	Device string `json:"device,omitempty"`
	// Channel as shown in the Reolink app (1 = first camera).
	Channel int `json:"channel,omitempty"`
	// Overrides the global "stream" setting for this camera.
	Stream string `json:"stream,omitempty"`
	// Full RTSP URL for a camera that is not a Reolink device. Overrides Device/Channel.
	URL string `json:"url,omitempty"`
}

const (
	// placeholder of older versions' template, means "no password yet"
	passwordPlaceholder = "HIER-EIN-PASSWORT-FUER-DIE-WEBSEITE"
	// Without a password ReoMan starts in setup mode: the web page asks for one
	// (see setup.go).
	configTemplate = `{
  "listen": ":8080",
  "lan_only": true,
  "stream": "sub",
  "devices": []
}
`
)

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(path, []byte(configTemplate), 0o600); err != nil {
			return nil, err
		}
		log.Printf("%s wurde neu erstellt", path)
		data = []byte(configTemplate)
		err = nil
	}
	if err != nil {
		return nil, err
	}

	c := &Config{
		configFile: configFile{Listen: ":8080", LANOnly: true, Stream: "sub"},
		path:       path,
		secrets:    &secrets{keyFile: filepath.Join(filepath.Dir(path), "reoman.key")},
	}
	if err := json.Unmarshal(data, &c.configFile); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.secrets.machine = c.MachineSecrets
	dirty := false
	if c.NVR != nil {
		if c.NVR.Host != "" && c.device(c.NVR.Host) == nil {
			c.Devices = append([]DeviceConfig{*c.NVR}, c.Devices...)
		}
		c.NVR = nil
		dirty = true
	}

	// web password: a new one in "password" replaces the stored hash
	if c.Password == passwordPlaceholder {
		c.Password = ""
		dirty = true
	}
	if c.Password != "" {
		if len(c.Password) < 6 {
			return nil, fmt.Errorf("%s: das Passwort fuer die Webseite braucht mind. 6 Zeichen", path)
		}
		if c.PasswordHash, err = hashPassword(c.Password); err != nil {
			return nil, err
		}
		c.Password = ""
		dirty = true
		log.Printf("Passwort der Webseite wurde gesetzt und wird nur noch als Hash gespeichert")
	}

	// device passwords: decrypt, and seal ones still stored in plain text
	for i := range c.Devices {
		d := &c.Devices[i]
		if isSealed(d.Password) {
			plain, err := c.secrets.open(d.Password)
			if err != nil {
				d.Password, d.SealErr = "", "Passwort nicht lesbar ("+err.Error()+") - bitte unter ⚙ neu eingeben"
				log.Printf("%s: %s", d.Host, d.SealErr)
				continue
			}
			d.Password = plain
		} else if d.Password != "" {
			dirty = true
		}
	}

	if dirty {
		c.mu.Lock()
		err := c.save()
		c.mu.Unlock()
		if err != nil {
			return nil, fmt.Errorf("%s konnte nicht gespeichert werden: %w", path, err)
		}
	}
	return c, nil
}

// device returns the device with the given host. Caller holds mu or owns c.
func (c *Config) device(host string) *DeviceConfig {
	for i := range c.Devices {
		if c.Devices[i].Host == host {
			return &c.Devices[i]
		}
	}
	return nil
}

// save writes the config atomically, with sealed passwords. Caller holds mu.
func (c *Config) save() error {
	f := c.configFile
	f.Devices = slices.Clone(c.Devices)
	for i := range f.Devices {
		d := &f.Devices[i]
		if d.SealErr != "" {
			continue // keep it empty until it is entered again
		}
		sealed, err := c.secrets.seal(d.Password)
		if err != nil {
			return fmt.Errorf("Passwort verschluesseln: %w", err)
		}
		d.Password = sealed
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

func (c *Config) snapshot() (devices []DeviceConfig, cameras []CameraConfig, keepAlive []string, stream string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.Devices), slices.Clone(c.Cameras), slices.Clone(c.KeepAlive), c.Stream
}

func (c *Config) supportEmail() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.SupportEmail == "" {
		return "debug@pcproblem.ch"
	}
	return c.SupportEmail
}

func (c *Config) autoUpdate() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.AutoUpdate != nil && *c.AutoUpdate
}

func (c *Config) setAutoUpdate(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.AutoUpdate = &on
	return c.save()
}

func (c *Config) putDevice(d DeviceConfig) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old := c.device(d.Host); old != nil {
		*old = d
	} else {
		c.Devices = append(c.Devices, d)
	}
	return c.save()
}

func (c *Config) removeDevice(host string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Devices = slices.DeleteFunc(c.Devices, func(d DeviceConfig) bool { return d.Host == host })
	return c.save()
}

func (c *Config) setKeepAlive(id string, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.KeepAlive = slices.DeleteFunc(c.KeepAlive, func(s string) bool { return s == id })
	if on {
		c.KeepAlive = append(c.KeepAlive, id)
	}
	return c.save()
}

// setMachineSecrets seals the device passwords for the computer (Windows
// service) or again for the user account.
func (c *Config) setMachineSecrets(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.MachineSecrets = on
	c.secrets.machine = on
	return c.save()
}

// setPasswordHash stores the web password set on the setup page.
func (c *Config) setPasswordHash(hash string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.PasswordHash = hash
	return c.save()
}

func (c *Config) setFFmpeg(path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.FFmpeg = path
	return c.save()
}
