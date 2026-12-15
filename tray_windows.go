package main

import (
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Tray icon ("ReoMan.exe -tray"): a small program in the user's session that
// shows whether ReoMan runs, and opens, restarts, stops or starts the service.
// The service itself has no desktop, so it can't show an icon.
//
// It starts at sign-in (Run key, set while the service is set up) and when
// ReoMan is started by hand while the service runs. Restart, stop and start
// need administrator rights, like setting up the service: Windows asks.

//go:embed assets/icons/ico/tray-live.ico
var trayIconLive []byte

//go:embed assets/icons/ico/tray-motion.ico
var trayIconBusy []byte

//go:embed assets/icons/ico/tray-offline.ico
var trayIconOff []byte

const (
	trayRunKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	trayRunValue = "ReoMan Tray"
	trayMutex    = `Local\ReoManTray`
)

var (
	user32                = windows.NewLazySystemDLL("user32.dll")
	procRegisterClassEx   = user32.NewProc("RegisterClassExW")
	procCreateWindowEx    = user32.NewProc("CreateWindowExW")
	procDefWindowProc     = user32.NewProc("DefWindowProcW")
	procGetMessage        = user32.NewProc("GetMessageW")
	procTranslateMessage  = user32.NewProc("TranslateMessage")
	procDispatchMessage   = user32.NewProc("DispatchMessageW")
	procPostQuitMessage   = user32.NewProc("PostQuitMessage")
	procPostMessage       = user32.NewProc("PostMessageW")
	procCreatePopupMenu   = user32.NewProc("CreatePopupMenu")
	procAppendMenu        = user32.NewProc("AppendMenuW")
	procTrackPopupMenu    = user32.NewProc("TrackPopupMenu")
	procDestroyMenu       = user32.NewProc("DestroyMenu")
	procSetForegroundWnd  = user32.NewProc("SetForegroundWindow")
	procGetCursorPos      = user32.NewProc("GetCursorPos")
	procSetTimer          = user32.NewProc("SetTimer")
	procRegisterWindowMsg = user32.NewProc("RegisterWindowMessageW")
	procCreateIconFromRes = user32.NewProc("CreateIconFromResourceEx")
	procGetSystemMetrics  = user32.NewProc("GetSystemMetrics")
	procMessageBox        = user32.NewProc("MessageBoxW")
	procShellNotifyIcon   = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	procGetUILanguage     = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")
)

const (
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmTimer       = 0x0113
	wmLButtonUp   = 0x0202
	wmRButtonUp   = 0x0205
	wmApp         = 0x8000
	wmTrayIcon    = wmApp + 1
	wmTrayRefresh = wmApp + 2
	wmTrayQuit    = wmApp + 3

	nimAdd    = 0
	nimModify = 1
	nimDelete = 2
	nifMsg    = 1
	nifIcon   = 2
	nifTip    = 4

	mfString    = 0x0000
	mfGrayed    = 0x0001
	mfSeparator = 0x0800
	tpmRetCmd   = 0x0100
	tpmRightBtn = 0x0002

	smCxSmIcon = 49

	cmdOpen    = 1
	cmdRestart = 2
	cmdToggle  = 3
	cmdQuit    = 4
)

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     windows.Handle
	hIcon         windows.Handle
	hCursor       windows.Handle
	hbrBackground windows.Handle
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       windows.Handle
}

type notifyIconData struct {
	cbSize           uint32
	hWnd             windows.HWND
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            windows.Handle
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     windows.Handle
}

type winMsg struct {
	hwnd    windows.HWND
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
	private uint32
}

// trayState: 0 stopped, 1 starting (service runs, page not reachable yet), 2 running
type tray struct {
	cfgPath string
	url     string
	addr    string
	text    map[string]string

	hwnd      windows.HWND
	icons     [3]windows.Handle
	state     atomic.Int32
	installed atomic.Bool
	busy      atomic.Bool // a restart/stop/start/quit is running
	shown     int32
	taskbar   uint32 // "TaskbarCreated": Explorer restarted, add the icon again
}

var theTray *tray

// runTray is "ReoMan.exe -tray".
func runTray(cfgPath string) {
	name, _ := windows.UTF16PtrFromString(trayMutex)
	if _, err := windows.CreateMutex(nil, false, name); err == windows.ERROR_ALREADY_EXISTS {
		return // already shown
	}
	runtime.LockOSThread()
	listen := readListen(cfgPath)
	t := &tray{cfgPath: cfgPath, url: localURL(listen), addr: dialAddr(listen), text: trayTexts(), shown: -1}
	theTray = t
	if installed, _ := serviceState(); !installed {
		setTrayAutostart(false, "") // the service is gone: don't come back at sign-in
		return
	}
	setTrayAutostart(true, cfgPath)

	size := int(callR(procGetSystemMetrics, smCxSmIcon))
	if size <= 0 {
		size = 16
	}
	for i, ico := range [][]byte{trayIconOff, trayIconBusy, trayIconLive} {
		t.icons[i] = iconFromICO(ico, size)
	}

	inst := windows.Handle(0)
	cls, _ := windows.UTF16PtrFromString("ReoManTray")
	wc := wndClassEx{lpfnWndProc: windows.NewCallback(trayWndProc), hInstance: inst, lpszClassName: cls}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	callR(procRegisterClassEx, uintptr(unsafe.Pointer(&wc)))
	t.hwnd = windows.HWND(callR(procCreateWindowEx, 0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(cls)),
		0, 0, 0, 0, 0, 0, 0, uintptr(inst), 0))
	if t.hwnd == 0 {
		log.Printf("Tray: Fenster: %v", windows.GetLastError())
		return
	}
	tb, _ := windows.UTF16PtrFromString("TaskbarCreated")
	t.taskbar = uint32(callR(procRegisterWindowMsg, uintptr(unsafe.Pointer(tb))))

	t.check()
	t.notify(nimAdd)
	callR(procSetTimer, uintptr(t.hwnd), 1, 3000, 0)

	var m winMsg
	for {
		r := callR(procGetMessage, uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 || int32(r) == -1 {
			break
		}
		callR(procTranslateMessage, uintptr(unsafe.Pointer(&m)))
		callR(procDispatchMessage, uintptr(unsafe.Pointer(&m)))
	}
}

func trayWndProc(hwnd windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	t := theTray
	switch {
	case msg == wmTrayIcon:
		switch uint32(lParam) & 0xffff {
		case wmLButtonUp:
			t.open()
		case wmRButtonUp:
			t.menu()
		}
		return 0
	case msg == wmTimer:
		go func() {
			t.check()
			callR(procPostMessage, uintptr(t.hwnd), wmTrayRefresh, 0, 0)
		}()
		return 0
	case msg == wmTrayQuit:
		t.quit()
		return 0
	case msg == wmTrayRefresh:
		if !t.installed.Load() && !t.busy.Load() {
			// the service was removed (switched off in the settings): go away for good
			setTrayAutostart(false, "")
			t.quit()
			return 0
		}
		t.notify(nimModify)
		return 0
	case msg == t.taskbar && t.taskbar != 0:
		t.shown = -1
		t.notify(nimAdd)
		return 0
	case msg == wmDestroy:
		callR(procPostQuitMessage, 0)
		return 0
	}
	return callR(procDefWindowProc, uintptr(hwnd), uintptr(msg), wParam, lParam)
}

// check looks whether the service runs and the page answers.
func (t *tray) check() {
	installed, running := serviceState()
	t.installed.Store(installed)
	state := int32(0)
	if running {
		state = 1
		if c, err := net.DialTimeout("tcp", t.addr, time.Second); err == nil {
			c.Close()
			state = 2
		}
	}
	t.state.Store(state)
}

func (t *tray) status() string {
	if t.busy.Load() {
		return t.text["busy"]
	}
	return [...]string{t.text["stopped"], t.text["starting"], t.text["running"]}[t.state.Load()]
}

func (t *tray) notify(op uint32) {
	st := t.state.Load()
	if op == nimModify && st == t.shown && !t.busy.Load() {
		return
	}
	nid := notifyIconData{hWnd: t.hwnd, uID: 1, uFlags: nifMsg | nifIcon | nifTip, uCallbackMessage: wmTrayIcon, hIcon: t.icons[st]}
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	tip, _ := windows.UTF16FromString("ReoMan " + version + " – " + t.status())
	copy(nid.szTip[:len(nid.szTip)-1], tip)
	callR(procShellNotifyIcon, uintptr(op), uintptr(unsafe.Pointer(&nid)))
	t.shown = st
}

func (t *tray) menu() {
	m := callR(procCreatePopupMenu)
	defer callR(procDestroyMenu, m)
	add := func(id int, text string, flags uintptr) {
		p, _ := windows.UTF16PtrFromString(text)
		callR(procAppendMenu, m, mfString|flags, uintptr(id), uintptr(unsafe.Pointer(p)))
	}
	running := t.state.Load() > 0
	control := uintptr(0)
	if !t.installed.Load() || t.busy.Load() {
		control = mfGrayed
	}
	add(0, "ReoMan "+version+" – "+t.status(), mfGrayed)
	callR(procAppendMenu, m, mfSeparator, 0, 0)
	open := uintptr(0)
	if t.state.Load() != 2 {
		open = mfGrayed
	}
	add(cmdOpen, t.text["open"], open)
	add(cmdRestart, t.text["restart"], control)
	if running {
		add(cmdToggle, t.text["stop"], control)
	} else {
		add(cmdToggle, t.text["start"], control)
	}
	callR(procAppendMenu, m, mfSeparator, 0, 0)
	quit := uintptr(0)
	if t.busy.Load() {
		quit = mfGrayed
	}
	add(cmdQuit, t.text["quit"], quit)

	var pt struct{ x, y int32 }
	callR(procGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	callR(procSetForegroundWnd, uintptr(t.hwnd)) // so the menu closes when clicking elsewhere
	cmd := callR(procTrackPopupMenu, m, tpmRetCmd|tpmRightBtn, uintptr(pt.x), uintptr(pt.y), 0, uintptr(t.hwnd), 0)
	switch cmd {
	case cmdOpen:
		t.open()
	case cmdRestart:
		t.control("restart", false)
	case cmdToggle:
		if running {
			t.control("stop", false)
		} else {
			t.control("start", false)
		}
	case cmdQuit:
		// stop the service, then the icon goes too. Starting ReoMan by hand
		// starts the service again (autostartStartup).
		if running && t.installed.Load() {
			t.control("stop", true)
		} else {
			t.quit()
		}
	}
}

func (t *tray) quit() {
	nid := notifyIconData{hWnd: t.hwnd, uID: 1}
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	callR(procShellNotifyIcon, nimDelete, uintptr(unsafe.Pointer(&nid)))
	callR(procPostQuitMessage, 0)
}

func (t *tray) open() {
	exec.Command("rundll32", "url.dll,FileProtocolHandler", t.url).Start() //nolint:errcheck
}

// control runs "-service restart|stop|start" with administrator rights.
func (t *tray) control(cmd string, quitAfter bool) {
	if !t.busy.CompareAndSwap(false, true) {
		return
	}
	t.notify(nimModify)
	go func() {
		err := runElevated(cmd, t.cfgPath)
		t.busy.Store(false)
		t.check()
		if quitAfter && err == nil {
			callR(procPostMessage, uintptr(t.hwnd), wmTrayQuit, 0, 0)
			return
		}
		callR(procPostMessage, uintptr(t.hwnd), wmTrayRefresh, 0, 0)
		if err != nil && err != errCancelled {
			msg, _ := windows.UTF16PtrFromString(t.text["failed"] + "\n\n" + err.Error())
			title, _ := windows.UTF16PtrFromString("ReoMan")
			callR(procMessageBox, 0, uintptr(unsafe.Pointer(msg)), uintptr(unsafe.Pointer(title)), 0x30)
		}
	}()
}

// iconFromICO picks the image of an .ico file closest to size (at least size).
func iconFromICO(ico []byte, size int) windows.Handle {
	if len(ico) < 6 {
		return 0
	}
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	best, bestW := -1, 0
	for i := 0; i < n && 6+16*i+16 <= len(ico); i++ {
		w := int(ico[6+16*i])
		if w == 0 {
			w = 256
		}
		if best < 0 || (w >= size && (bestW < size || w < bestW)) || (bestW < size && w > bestW) {
			best, bestW = i, w
		}
	}
	if best < 0 {
		return 0
	}
	e := ico[6+16*best:]
	ln, off := binary.LittleEndian.Uint32(e[8:]), binary.LittleEndian.Uint32(e[12:])
	if int(off)+int(ln) > len(ico) {
		return 0
	}
	img := ico[off : off+ln]
	h := callR(procCreateIconFromRes, uintptr(unsafe.Pointer(&img[0])), uintptr(ln), 1, 0x00030000, uintptr(size), uintptr(size), 0)
	return windows.Handle(h)
}

func callR(p *windows.LazyProc, args ...uintptr) uintptr {
	r, _, _ := p.Call(args...)
	return r
}

// readListen: the port from config.json, without touching anything else in it.
func readListen(cfgPath string) string {
	var c struct {
		Listen string `json:"listen"`
	}
	if data, err := os.ReadFile(cfgPath); err == nil {
		json.Unmarshal(data, &c) //nolint:errcheck
	}
	if c.Listen == "" {
		return ":8080"
	}
	return c.Listen
}

// dialAddr: where to check that the page answers, e.g. "127.0.0.1:8080".
func dialAddr(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "127.0.0.1:8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" || strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// setTrayAutostart shows the tray icon at sign-in (or not).
func setTrayAutostart(on bool, cfgPath string) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, trayRunKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if !on {
		k.DeleteValue(trayRunValue) //nolint:errcheck
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	abs, _ := filepath.Abs(cfgPath)
	want := windows.EscapeArg(exe) + " -tray -config " + windows.EscapeArg(abs)
	if old, _, err := k.GetStringValue(trayRunValue); err != nil || old != want {
		k.SetStringValue(trayRunValue, want) //nolint:errcheck
	}
}

// startTray shows the tray icon now (it quits by itself if it is already there).
func startTray(cfgPath string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	abs, _ := filepath.Abs(cfgPath)
	cmd := exec.Command(exe, "-tray", "-config", abs)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err == nil {
		cmd.Process.Release() //nolint:errcheck
	}
}

func trayTexts() map[string]string {
	lang := callR(procGetUILanguage)
	switch {
	case lang == 0x0807 || lang == 0x1407: // German (Switzerland, Liechtenstein)
		return map[string]string{"running": "lauft", "starting": "startet …", "stopped": "gstoppt", "busy": "bitte warte …",
			"open": "Im Browser öffne", "restart": "Neu starte", "stop": "Stoppe", "start": "Starte",
			"quit": "ReoMan beände", "failed": "Das hät nöd klappt."}
	case lang&0x3ff == 0x07:
		return map[string]string{"running": "läuft", "starting": "startet …", "stopped": "gestoppt", "busy": "bitte warten …",
			"open": "Im Browser öffnen", "restart": "Neu starten", "stop": "Anhalten", "start": "Starten",
			"quit": "ReoMan beenden", "failed": "Das hat nicht geklappt."}
	case lang&0x3ff == 0x0c:
		return map[string]string{"running": "en marche", "starting": "démarrage …", "stopped": "arrêté", "busy": "patientez …",
			"open": "Ouvrir dans le navigateur", "restart": "Redémarrer", "stop": "Arrêter", "start": "Démarrer",
			"quit": "Quitter ReoMan", "failed": "Cela n'a pas fonctionné."}
	case lang&0x3ff == 0x10:
		return map[string]string{"running": "in funzione", "starting": "avvio …", "stopped": "fermo", "busy": "attendere …",
			"open": "Apri nel browser", "restart": "Riavvia", "stop": "Ferma", "start": "Avvia",
			"quit": "Esci da ReoMan", "failed": "Non ha funzionato."}
	case lang&0x3ff == 0x0a:
		return map[string]string{"running": "en marcha", "starting": "iniciando …", "stopped": "detenido", "busy": "espere …",
			"open": "Abrir en el navegador", "restart": "Reiniciar", "stop": "Detener", "start": "Iniciar",
			"quit": "Salir de ReoMan", "failed": "No ha funcionado."}
	case lang&0x3ff == 0x16:
		return map[string]string{"running": "a funcionar", "starting": "a iniciar …", "stopped": "parado", "busy": "aguarde …",
			"open": "Abrir no navegador", "restart": "Reiniciar", "stop": "Parar", "start": "Iniciar",
			"quit": "Sair do ReoMan", "failed": "Não funcionou."}
	}
	return map[string]string{"running": "running", "starting": "starting …", "stopped": "stopped", "busy": "please wait …",
		"open": "Open in browser", "restart": "Restart", "stop": "Stop", "start": "Start",
		"quit": "Quit ReoMan", "failed": "That did not work."}
}
