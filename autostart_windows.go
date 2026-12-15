package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Windows service "ReoMan" with the virtual account NT SERVICE\ReoMan: no
// administrator or system rights, only what it is given at setup:
//   - change its own folder (config, logs, self-update) and read ffmpeg's,
//   - delete its own service again, so the switch also works off without
//     administrator rights.
// The device passwords are sealed for this computer (DPAPI machine scope),
// because the service account can not read the user's DPAPI secrets.

const (
	svcName    = "ReoMan"
	svcAccount = `NT SERVICE\` + svcName

	accessModify  = 0x1301bf // file rights "Modify"
	accessReadRun = 0x1200a9 // file rights "Read & execute"
)

var (
	isServiceOnce sync.Once
	isService     bool
	svcDeleted    atomic.Bool // switched off while running as the service
)

func runningAsService() bool {
	isServiceOnce.Do(func() { isService, _ = svc.IsWindowsService() })
	return isService
}

// serviceState: installed, running (as far as a normal user may ask).
func serviceState() (installed, running bool) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, false
	}
	defer windows.CloseServiceHandle(m) //nolint:errcheck
	name, _ := windows.UTF16PtrFromString(svcName)
	s, err := windows.OpenService(m, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false, false
	}
	defer windows.CloseServiceHandle(s) //nolint:errcheck
	var st windows.SERVICE_STATUS
	if windows.QueryServiceStatus(s, &st) == nil {
		running = st.CurrentState == windows.SERVICE_RUNNING || st.CurrentState == windows.SERVICE_START_PENDING
	}
	return true, running
}

// serviceUsesConfig: does the service run with this config file? A second
// ReoMan with its own config (a test copy) may run next to the service. When
// the service settings can not be read, assume yes.
func serviceUsesConfig(cfgPath string) bool {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return true
	}
	defer windows.CloseServiceHandle(m) //nolint:errcheck
	name, _ := windows.UTF16PtrFromString(svcName)
	h, err := windows.OpenService(m, name, windows.SERVICE_QUERY_CONFIG)
	if err != nil {
		return true
	}
	s := &mgr.Service{Name: svcName, Handle: h}
	defer s.Close() //nolint:errcheck
	c, err := s.Config()
	if err != nil {
		return true
	}
	abs, err := filepath.Abs(cfgPath)
	if err != nil {
		return true
	}
	return strings.Contains(strings.ToLower(c.BinaryPathName), strings.ToLower(abs))
}

// autostartStartup runs before the server starts.
func autostartStartup(cfg *Config) {
	if runningAsService() {
		return
	}
	installed, running := serviceState()
	if installed && !running && serviceUsesConfig(cfg.path) {
		// the service was stopped ("Quit ReoMan" in the tray menu): starting
		// ReoMan by hand starts it again instead of a second ReoMan here
		fmt.Println("ReoMan ist als Windows-Dienst eingerichtet und wird gestartet …")
		log.Printf("Dienst ist gestoppt - wird gestartet")
		if err := runElevated("start", cfg.path); err != nil {
			fmt.Println("Der Dienst konnte nicht gestartet werden:", err)
			log.Printf("Dienst starten: %v", err)
			time.Sleep(8 * time.Second)
			os.Exit(1)
		}
		running = true
	}
	if running && serviceUsesConfig(cfg.path) {
		// started by hand while the service runs: show the tray icon and the page
		fmt.Println("ReoMan laeuft bereits als Windows-Dienst im Hintergrund. Das Symbol in der Taskleiste")
		fmt.Println("zeigt ihn an; die Webseite oeffnet sich im Browser.")
		log.Printf("ReoMan laeuft bereits als Dienst - dieser Start zeigt nur das Symbol und die Webseite")
		startTray(cfg.path)
		exec.Command("rundll32", "url.dll,FileProtocolHandler", localURL(cfg.Listen)).Start() //nolint:errcheck
		time.Sleep(4 * time.Second)
		os.Exit(0)
	}
	// the service was removed: seal the passwords for this user again
	if !installed && cfg.MachineSecrets {
		if err := cfg.setMachineSecrets(false); err != nil {
			log.Printf("Passwoerter neu verschluesseln: %v", err)
		}
	}
}

func (a *app) autostartStatus() autostartStatus {
	installed, _ := serviceState()
	if runningAsService() && svcDeleted.Load() {
		installed = false
	}
	return autostartStatus{Supported: true, Enabled: installed, Kind: "windows-service", Managed: runningAsService()}
}

func (a *app) enableAutostart() (restart bool, err error) {
	if installed, _ := serviceState(); installed {
		return false, nil
	}
	if err := runElevated("install", a.cfg.path); err != nil {
		return false, err
	}
	// the tray icon shows the service from now on, also after signing in again
	setTrayAutostart(true, a.cfg.path)
	startTray(a.cfg.path)
	return true, nil
}

func (a *app) disableAutostart() error {
	if runningAsService() {
		// allowed by the right given at setup; the service keeps running until
		// the computer restarts, and is gone then
		if err := deleteOwnService(); err != nil {
			return err
		}
		svcDeleted.Store(true)
		return nil
	}
	setTrayAutostart(false, "")
	if installed, _ := serviceState(); !installed {
		return nil
	}
	return runElevated("uninstall", a.cfg.path)
}

func deleteOwnService() error {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(m) //nolint:errcheck
	name, _ := windows.UTF16PtrFromString(svcName)
	s, err := windows.OpenService(m, name, windows.DELETE)
	if err != nil {
		return fmt.Errorf("Dienst oeffnen: %w", err)
	}
	defer windows.CloseServiceHandle(s) //nolint:errcheck
	return windows.DeleteService(s)
}

// ---- elevated helper: "reoman -service install|uninstall" ----------------------

type shellExecuteInfo struct {
	cbSize         uint32
	fMask          uint32
	hwnd           windows.Handle
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       windows.Handle
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      windows.Handle
	dwHotKey       uint32
	hIconOrMonitor windows.Handle
	hProcess       windows.Handle
}

var procShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// runElevated starts this program with administrator rights (Windows asks on
// the computer) and waits for it. Its error comes back through a small file.
func runElevated(cmd, cfgPath string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	res, err := os.CreateTemp("", "reoman-service-*.txt")
	if err != nil {
		return err
	}
	resPath := res.Name()
	res.Close()
	defer os.Remove(resPath)

	args := strings.Join([]string{"-service", cmd, "-config", windows.EscapeArg(cfgPath), "-result", windows.EscapeArg(resPath)}, " ")
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	params, _ := windows.UTF16PtrFromString(args)
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	info := shellExecuteInfo{
		fMask:        0x40 | 0x100, // SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: params,
		lpDirectory:  dir,
		nShow:        windows.SW_HIDE,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))
	if ok, _, err := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return errCancelled
		}
		return fmt.Errorf("Administratorrechte: %w", err)
	}
	defer windows.CloseHandle(info.hProcess) //nolint:errcheck
	if ev, err := windows.WaitForSingleObject(info.hProcess, 3*60*1000); err != nil || ev != windows.WAIT_OBJECT_0 {
		return errors.New("keine Antwort vom Einrichten")
	}
	var code uint32
	windows.GetExitCodeProcess(info.hProcess, &code) //nolint:errcheck
	if code != 0 {
		msg, _ := os.ReadFile(resPath)
		if len(msg) == 0 {
			msg = []byte(fmt.Sprintf("Fehlercode %d", code))
		}
		return errors.New(strings.TrimSpace(string(msg)))
	}
	return nil
}

// runServiceCommand is the elevated helper itself. Returns the exit code.
func runServiceCommand(cmd, cfgPath, resultPath string) int {
	var err error
	switch cmd {
	case "install":
		err = installService(cfgPath)
	case "uninstall":
		err = uninstallService()
	case "start", "stop", "restart": // from the tray icon
		err = controlService(cmd)
	default:
		err = fmt.Errorf("unbekannt: -service %s", cmd)
	}
	if err != nil {
		log.Printf("Dienst %s: %v", cmd, err)
		if resultPath != "" {
			os.WriteFile(resultPath, []byte(err.Error()), 0o600) //nolint:errcheck
		}
		return 1
	}
	log.Printf("Dienst %s: ok", cmd)
	return 0
}

func installService(cfgPath string) error {
	cfgPath, _ = filepath.Abs(cfgPath)
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// read while still the user: decrypts the passwords with the user's DPAPI
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("Dienstverwaltung: %w", err)
	}
	defer m.Disconnect() //nolint:errcheck

	conf := mgr.Config{
		DisplayName:      "ReoMan",
		Description:      "Reolink-Kameras im Browser (Babyphone). Ein/aus in den ReoMan-Einstellungen.",
		StartType:        mgr.StartAutomatic,
		ServiceStartName: svcAccount,
		SidType:          windows.SERVICE_SID_TYPE_UNRESTRICTED,
	}
	s, err := m.OpenService(svcName)
	if err == nil {
		// left over (e.g. switched off but not yet restarted): set it up again
		conf.BinaryPathName = windows.EscapeArg(exe) + " -config " + windows.EscapeArg(cfgPath)
		err = s.UpdateConfig(conf)
	} else {
		s, err = m.CreateService(svcName, exe, conf, "-config", cfgPath)
	}
	if err != nil {
		return fmt.Errorf("Dienst anlegen: %w", err)
	}
	defer s.Close()

	// restart after a crash or an update (the program then just exits)
	err = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}, 24*60*60)
	if err != nil {
		return fmt.Errorf("Neustart bei Fehler: %w", err)
	}

	sid, _, _, err := windows.LookupSID("", svcAccount)
	if err != nil {
		return fmt.Errorf("Dienstkonto: %w", err)
	}
	// the service may delete itself (switch off without administrator rights)
	if err := grant(svcName, windows.SE_SERVICE, sid, windows.DELETE|windows.SERVICE_QUERY_STATUS|windows.SERVICE_QUERY_CONFIG, false); err != nil {
		return fmt.Errorf("Dienstrechte: %w", err)
	}
	dirs := []string{filepath.Dir(cfgPath)}
	if d := filepath.Dir(exe); !strings.EqualFold(d, dirs[0]) {
		dirs = append(dirs, d)
	}
	for _, d := range dirs {
		if err := grant(d, windows.SE_FILE_OBJECT, sid, accessModify, true); err != nil {
			return fmt.Errorf("Ordnerrechte %s: %w", d, err)
		}
	}
	// ffmpeg is often installed for the user only (winget): remember where,
	// and let the service read that folder
	if ff := findFFmpeg(cfg.FFmpeg); ff != "" {
		if abs, err := filepath.Abs(ff); err == nil {
			if err := grant(filepath.Dir(abs), windows.SE_FILE_OBJECT, sid, accessReadRun, true); err != nil {
				log.Printf("ffmpeg fuer den Dienst freigeben: %v", err)
			} else if cfg.FFmpeg == "" {
				cfg.setFFmpeg(abs) //nolint:errcheck
			}
		}
	}
	if err := cfg.setMachineSecrets(true); err != nil {
		return fmt.Errorf("Passwoerter fuer den Dienst verschluesseln: %w", err)
	}
	// the running ReoMan stops right after this; the service waits for the port
	if err := s.Start(); err != nil {
		return fmt.Errorf("Dienst starten: %w", err)
	}
	return nil
}

func uninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("Dienstverwaltung: %w", err)
	}
	defer m.Disconnect() //nolint:errcheck
	s, err := m.OpenService(svcName)
	if err != nil {
		return nil // already gone
	}
	defer s.Close()
	return s.Delete()
}

// controlService starts, stops or restarts the service and waits for it.
func controlService(cmd string) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("Dienstverwaltung: %w", err)
	}
	defer m.Disconnect() //nolint:errcheck
	s, err := m.OpenService(svcName)
	if err != nil {
		return fmt.Errorf("Dienst nicht eingerichtet: %w", err)
	}
	defer s.Close()
	wait := func(want svc.State) error {
		for range 60 {
			st, err := s.Query()
			if err != nil {
				return err
			}
			if st.State == want {
				return nil
			}
			time.Sleep(500 * time.Millisecond)
		}
		return fmt.Errorf("Dienst reagiert nicht")
	}
	if cmd == "stop" || cmd == "restart" {
		if st, err := s.Query(); err == nil && st.State != svc.Stopped {
			if _, err := s.Control(svc.Stop); err != nil {
				return fmt.Errorf("Dienst beenden: %w", err)
			}
			if err := wait(svc.Stopped); err != nil {
				return err
			}
		}
	}
	if cmd == "start" || cmd == "restart" {
		if err := s.Start(); err != nil {
			return fmt.Errorf("Dienst starten: %w", err)
		}
		return wait(svc.Running)
	}
	return nil
}

// grant adds an allow entry for sid to a file/folder or service.
func grant(name string, typ windows.SE_OBJECT_TYPE, sid *windows.SID, access windows.ACCESS_MASK, inherit bool) error {
	sd, err := windows.GetNamedSecurityInfo(name, typ, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	inh := uint32(windows.NO_INHERITANCE)
	if inherit {
		inh = windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: access,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       inh,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_WELL_KNOWN_GROUP,
			TrusteeValue: windows.TrusteeValueFromSID(sid),
		},
	}}, dacl)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(name, typ, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

// ---- running as the service ------------------------------------------------------

type serviceHandler struct{}

func (serviceHandler) Execute(_ []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	s <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			s <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			s <- svc.Status{State: svc.StopPending}
			return false, 0
		}
	}
	return false, 0
}

// startServiceHandler answers Windows' service control while the web server
// runs on. After an update the program just exits; Windows then restarts the
// service with the new file (recovery actions).
func startServiceHandler() {
	if !runningAsService() {
		return
	}
	go func() {
		if err := svc.Run(svcName, serviceHandler{}); err != nil {
			log.Printf("Dienst: %v", err)
		}
		os.Exit(0)
	}()
}
