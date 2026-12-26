package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/getlantern/systray"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed build/windows/icon.ico
var trayIconBytes []byte

var (
	modiphlpapi             = syscall.NewLazyDLL("iphlpapi.dll")
	procGetIfEntry2         = modiphlpapi.NewProc("GetIfEntry2")
	procGetBestRoute        = modiphlpapi.NewProc("GetBestRoute")
	procGetExtendedTcpTable = modiphlpapi.NewProc("GetExtendedTcpTable")

	user32               = syscall.NewLazyDLL("user32.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procGetClipboardData = user32.NewProc("GetClipboardData")
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalSize       = kernel32.NewProc("GlobalSize")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
)

const (
	cfUnicodeText              = 13
	gmemMoveable               = 0x0002
	errInsufficientBufferCode  = 122
	maxAutoReconnectAttempts   = 5
)

type mibTCPROW struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPid  uint32
}

type Status struct {
	Connected     bool    `json:"connected"`
	Connecting    bool    `json:"connecting"`
	CoreConnected bool    `json:"coreConnected"`
	Mode          string  `json:"mode"`
	DownSpeed     string  `json:"downSpeed"`
	UpSpeed       string  `json:"upSpeed"`
	DownBps       float64 `json:"downBps"`
	UpBps         float64 `json:"upBps"`
	Ping          int     `json:"ping"`
	Runtime       string  `json:"runtime"`
	LastError     string  `json:"lastError,omitempty"`
}

type Profile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URI       string `json:"uri"`
	Server    string `json:"server"`
	Auth      string `json:"auth"`
	SNI       string `json:"sni"`
	Insecure  bool   `json:"insecure"`
	PinSHA256 string `json:"pinSHA256"`
	ECH       string `json:"ech,omitempty"`
	Obfs      string `json:"obfs"`
	Flag      string `json:"flag"`
	Selected  bool   `json:"selected"`
}

type AppItem struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type App struct {
	ctx               context.Context
	mu                sync.Mutex
	cmd               *exec.Cmd
	mode              string
	lastCheck         time.Time
	lastInOct         uint64
	lastOutOct        uint64
	currDown          string
	currUp            string
	currDownBps       float64
	currUpBps         float64
	currPing          int
	lastPingCheck     time.Time
	pingInFlight      bool
	windowVisible     bool
	trayStatusItem    *systray.MenuItem
	trayToggleItem    *systray.MenuItem
	trayQuitOnce      sync.Once
	traceEnabled      bool
	traceMaxPackets   int
	activeTraceFile   string
	coreLogMu         sync.Mutex
	coreLogs          []CoreLogEntry
	connectedSince    time.Time
	isConnecting      bool
	coreConnected     bool
	coreTunReady      bool
	lastError         string
	connectSeq        uint64
	reconnectAttempts int

	cancelWatcher        context.CancelFunc
	dynamicallyRoutedIPs map[string]bool
	routeMu              sync.Mutex
}

func NewApp() *App {
	return &App{
		mode:                 "tun",
		currDown:             "0.0 KB/s",
		currUp:               "0.0 KB/s",
		lastCheck:            time.Now(),
		windowVisible:        true,
		traceEnabled:         isDebugEdition,
		traceMaxPackets:      3000,
		dynamicallyRoutedIPs: make(map[string]bool),
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go a.telemetryLoop()
	go a.initTray()
}

func (a *App) quitTray() {
	a.trayQuitOnce.Do(func() {
		systray.Quit()
	})
}

func (a *App) shutdown(ctx context.Context) {
	_ = a.Disconnect()
	a.quitTray()
}

func (a *App) initTray() {
	systray.Run(func() {
		if len(trayIconBytes) > 0 {
			systray.SetIcon(trayIconBytes)
		}
		if isDebugEdition {
			systray.SetTitle("Aetheria Debug")
			systray.SetTooltip("Aetheria Debug Studio (Wire Trace)")
		} else {
			systray.SetTitle("Aetheria")
			systray.SetTooltip("Aetheria Stealth WebRTC VPN")
		}

		mShow := systray.AddMenuItem("Open Aetheria", "Show main window")
		systray.AddSeparator()
		mStatus := systray.AddMenuItem("Status: Disconnected", "")
		mStatus.Disable()
		mToggle := systray.AddMenuItem("Connect", "Start connection")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Quit", "Exit Aetheria")

		a.mu.Lock()
		a.trayStatusItem = mStatus
		a.trayToggleItem = mToggle
		a.mu.Unlock()

		go func() {
			for {
				select {
				case <-mShow.ClickedCh:
					a.mu.Lock()
					a.windowVisible = true
					a.lastPingCheck = time.Time{}
					a.mu.Unlock()
					if a.ctx != nil {
						runtime.WindowShow(a.ctx)
						runtime.WindowUnminimise(a.ctx)
					}
				case <-mToggle.ClickedCh:
					a.mu.Lock()
					connected, _ := a.checkTunnelStatusLocked()
					mode := a.mode
					if mode == "" {
						mode = "tun"
					}
					a.mu.Unlock()
					if connected {
						_ = a.Disconnect()
					} else {
						go func(m string) {
							_, _ = a.Connect(m)
						}(mode)
					}
				case <-mQuit.ClickedCh:
					_ = a.Disconnect()
					a.quitTray()
					if a.ctx != nil {
						runtime.Quit(a.ctx)
					}
					return
				}
			}
		}()
	}, func() {
		// on systray exit
	})
}

func isProcessRunning(name string) bool {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))

	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		pName := windows.UTF16ToString(entry.ExeFile[:])
		if strings.EqualFold(pName, name) {
			return true
		}
	}
	return false
}

func probeDirect(client *http.Client, mode string) bool {
	req, err := http.NewRequest("GET", "http://1.1.1.1", nil)
	if err == nil {
		req.Header.Set("User-Agent", "Aetheria-Probe/1.0")
		resp, err := client.Do(req)
		if err == nil {
			resp.Body.Close()
			return true
		}
	}

	req2, err2 := http.NewRequest("GET", "http://cp.cloudflare.com", nil)
	if err2 == nil {
		req2.Header.Set("User-Agent", "Aetheria-Probe/1.0")
		resp2, err2 := client.Do(req2)
		if err2 == nil {
			resp2.Body.Close()
			return true
		}
	}

	return false
}

func (a *App) stopWatcherAndRollbackRoutes() {
	a.routeMu.Lock()
	cancel := a.cancelWatcher
	a.cancelWatcher = nil
	ips := make([]string, 0, len(a.dynamicallyRoutedIPs))
	for ip := range a.dynamicallyRoutedIPs {
		ips = append(ips, ip)
	}
	a.dynamicallyRoutedIPs = make(map[string]bool)
	a.routeMu.Unlock()

	if cancel != nil {
		cancel()
	}
	for _, ip := range ips {
		delCmd := exec.Command("route", "delete", ip)
		delCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		_ = delCmd.Run()
	}
}

// detachCoreCmdLocked returns and clears a.cmd while caller holds a.mu.
func (a *App) detachCoreCmdLocked() *exec.Cmd {
	cmd := a.cmd
	a.cmd = nil
	return cmd
}

// cleanupProcess terminates any running aetheria.exe process and rolls back dynamic routes.
// Must NOT be called while holding a.mu.
func (a *App) cleanupProcess(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		done := make(chan struct{})
		go func() {
			_, _ = cmd.Process.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
		}
	}
	killCmd := exec.Command("taskkill", "/F", "/IM", "aetheria.exe")
	killCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	_ = killCmd.Run()

	a.stopWatcherAndRollbackRoutes()
}

func getPhysicalGateway() (string, error) {
	dest := uint32(1) | (uint32(1) << 8) | (uint32(1) << 16) | (uint32(1) << 24)
	type mibIPForwardRow struct {
		ForwardDest      uint32
		ForwardMask      uint32
		ForwardPolicy    uint32
		ForwardNextHop   uint32
		ForwardIfIndex   uint32
		ForwardType      uint32
		ForwardProto     uint32
		ForwardAge       uint32
		ForwardNextHopAS uint32
		ForwardMetric1   uint32
		ForwardMetric2   uint32
		ForwardMetric3   uint32
		ForwardMetric4   uint32
		ForwardMetric5   uint32
	}
	var r mibIPForwardRow
	r1, _, _ := procGetBestRoute.Call(uintptr(dest), 0, uintptr(unsafe.Pointer(&r)))
	if r1 == 0 && r.ForwardNextHop != 0 {
		gw := net.IPv4(byte(r.ForwardNextHop), byte(r.ForwardNextHop>>8), byte(r.ForwardNextHop>>16), byte(r.ForwardNextHop>>24)).String()
		if !strings.HasPrefix(gw, "172.19.") && gw != "0.0.0.0" {
			return gw, nil
		}
	}

	routeCmd := exec.Command("route", "print", "0.0.0.0")
	routeCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := routeCmd.Output()
	if err == nil {
		lines := strings.Split(string(out), "\n")
		for _, l := range lines {
			fields := strings.Fields(l)
			if len(fields) >= 5 && fields[0] == "0.0.0.0" && fields[1] == "0.0.0.0" {
				gw := fields[2]
				if gw != "On-link" && !strings.HasPrefix(gw, "172.19.") && net.ParseIP(gw) != nil {
					return gw, nil
				}
			}
		}
	}
	return "", fmt.Errorf("gateway not found")
}

func (a *App) startPerAppSocketWatcher(ctx context.Context, gwIP string, targetNames []string) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	targetSet := make(map[string]bool)
	for _, t := range targetNames {
		targetSet[strings.ToLower(strings.TrimSpace(t))] = true
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
			if err != nil {
				continue
			}
			var entry windows.ProcessEntry32
			entry.Size = uint32(unsafe.Sizeof(entry))

			targetPids := make(map[uint32]string)
			if err := windows.Process32First(snap, &entry); err == nil {
				for {
					name := strings.ToLower(windows.UTF16ToString(entry.ExeFile[:]))
					if targetSet[name] {
						targetPids[entry.ProcessID] = name
					}
					if err := windows.Process32Next(snap, &entry); err != nil {
						break
					}
				}
			}
			windows.CloseHandle(snap)

			if len(targetPids) == 0 {
				continue
			}

			var buf []byte
			var size uint32
			okTable := false
			for attempt := 0; attempt < 3; attempt++ {
				procGetExtendedTcpTable.Call(
					0,
					uintptr(unsafe.Pointer(&size)),
					0,
					2, // AF_INET
					5, // TCP_TABLE_OWNER_PID_ALL
					0,
				)
				if size == 0 {
					break
				}
				buf = make([]byte, size)
				r, _, _ := procGetExtendedTcpTable.Call(
					uintptr(unsafe.Pointer(&buf[0])),
					uintptr(unsafe.Pointer(&size)),
					0,
					2, // AF_INET
					5, // TCP_TABLE_OWNER_PID_ALL
					0,
				)
				if r == 0 {
					okTable = true
					break
				}
				if r != errInsufficientBufferCode {
					break
				}
			}
			if !okTable || len(buf) < 4 {
				continue
			}

			numEntries := *(*uint32)(unsafe.Pointer(&buf[0]))
			rowSize := 24

			for i := 0; i < int(numEntries); i++ {
				offset := 4 + i*rowSize
				if offset+rowSize > len(buf) {
					break
				}
				row := (*mibTCPROW)(unsafe.Pointer(&buf[offset]))
				procName, ok := targetPids[row.OwningPid]
				if !ok || row.RemoteAddr == 0 {
					continue
				}

				remIP := net.IPv4(byte(row.RemoteAddr), byte(row.RemoteAddr>>8), byte(row.RemoteAddr>>16), byte(row.RemoteAddr>>24))
				if remIP.IsLoopback() || remIP.IsPrivate() || remIP.IsMulticast() || remIP.IsLinkLocalUnicast() {
					continue
				}
				ipStr := remIP.String()
				if strings.HasPrefix(ipStr, "172.19.") || strings.HasPrefix(ipStr, "127.") {
					continue
				}

				a.routeMu.Lock()
				already := a.dynamicallyRoutedIPs[ipStr]
				if !already {
					a.dynamicallyRoutedIPs[ipStr] = true
				}
				a.routeMu.Unlock()

				if !already {
					addCmd := exec.Command("route", "add", ipStr, "mask", "255.255.255.255", gwIP, "metric", "1")
					addCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
					_ = addCmd.Run()
					a.appendCoreLog("debug", fmt.Sprintf("[bypass] %s (PID %d) -> Direct route %s via %s", procName, row.OwningPid, ipStr, gwIP))
				}
			}
		}
	}
}

func detectFlag(name, host string) string {
	runes := []rune(name)
	for i := 0; i < len(runes)-1; i++ {
		if runes[i] >= 0x1F1E6 && runes[i] <= 0x1F1FF &&
			runes[i+1] >= 0x1F1E6 && runes[i+1] <= 0x1F1FF {
			return string(runes[i : i+2])
		}
	}

	upper := strings.ToUpper(name + " " + host)
	words := strings.FieldsFunc(upper, func(r rune) bool {
		return !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
	})

	hasWord := func(w string) bool {
		for _, item := range words {
			if item == w {
				return true
			}
		}
		return false
	}

	switch {
	case strings.Contains(upper, "FRANKFURT") || strings.Contains(upper, "GERMAN") || hasWord("DE"):
		return "🇩🇪"
	case strings.Contains(upper, "HONG KONG") || strings.Contains(upper, "HONGKONG") || hasWord("HK"):
		return "🇭🇰"
	case strings.Contains(upper, "SHENZHEN") || strings.Contains(upper, "CHINA") || hasWord("CN"):
		return "🇨🇳"
	case strings.Contains(upper, "TOKYO") || strings.Contains(upper, "JAPAN") || hasWord("JP"):
		return "🇯🇵"
	case strings.Contains(upper, "SINGAPORE") || hasWord("SG"):
		return "🇸🇬"
	case strings.Contains(upper, "UNITED STATES") || strings.Contains(upper, "AMERICA") || hasWord("USA") || hasWord("US"):
		return "🇺🇸"
	case strings.Contains(upper, "MOSCOW") || strings.Contains(upper, "RUSSIA") || hasWord("RU"):
		return "🇷🇺"
	case strings.Contains(upper, "AMSTERDAM") || strings.Contains(upper, "NETHERLAND") || hasWord("NL"):
		return "🇳🇱"
	case strings.Contains(upper, "LONDON") || strings.Contains(upper, "UNITED KINGDOM") || hasWord("UK") || hasWord("GB"):
		return "🇬🇧"
	default:
		return "⚡"
	}
}

func parseURIIntoProfile(rawURI string) (*Profile, error) {
	rawURI = strings.TrimSpace(rawURI)
	if rawURI == "" {
		return nil, fmt.Errorf("link cannot be empty")
	}

	u, err := url.Parse(rawURI)
	if err != nil {
		return nil, fmt.Errorf("invalid URI: %w", err)
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "aetheria" && scheme != "hy2" && scheme != "hysteria2" {
		return nil, fmt.Errorf("unsupported protocol '%s' (requires aetheria:// or hy2://)", scheme)
	}

	var auth string
	if u.User != nil {
		if pass, ok := u.User.Password(); ok {
			auth = u.User.Username() + ":" + pass
		} else {
			auth = u.User.Username()
		}
	}

	q := u.Query()
	sni := q.Get("sni")
	insecure := q.Get("insecure") == "1" || strings.ToLower(q.Get("insecure")) == "true"
	pinSHA256 := q.Get("pinSHA256")
	ech := q.Get("ech")
	obfs := q.Get("obfs")
	if obfs == "" && (q.Get("webrtc") == "1" || strings.ToLower(q.Get("webrtc")) == "true") {
		obfs = "webrtc"
	}
	if obfs == "" {
		obfs = "webrtc"
	}

	name := ""
	if u.Fragment != "" {
		if unescaped, err := url.QueryUnescape(u.Fragment); err == nil && unescaped != "" {
			name = unescaped
		} else {
			name = u.Fragment
		}
	}
	if name == "" {
		name = fmt.Sprintf("Aetheria Node (%s)", u.Host)
	}

	flag := detectFlag(name, u.Host)
	cleanName := strings.TrimSpace(strings.ReplaceAll(name, flag, ""))
	if cleanName == "" {
		cleanName = name
	}

	p := &Profile{
		ID:        fmt.Sprintf("prof-%d", time.Now().UnixNano()),
		Name:      cleanName,
		URI:       rawURI,
		Server:    u.Host,
		Auth:      auth,
		SNI:       sni,
		Insecure:  insecure,
		PinSHA256: pinSHA256,
		ECH:       ech,
		Obfs:      obfs,
		Flag:      flag,
		Selected:  true,
	}
	return p, nil
}

func loadProfiles() ([]Profile, error) {
	clientDir := getClientDir()
	path := filepath.Join(clientDir, "profiles.json")

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []Profile{}, nil
		}
		return nil, fmt.Errorf("failed to read profiles.json: %w", err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return []Profile{}, nil
	}

	var profiles []Profile
	if err := json.Unmarshal(data, &profiles); err != nil {
		return nil, fmt.Errorf("corrupted profiles.json: %w", err)
	}
	return profiles, nil
}

func saveProfiles(profiles []Profile) error {
	clientDir := getClientDir()
	path := filepath.Join(clientDir, "profiles.json")
	data, err := json.MarshalIndent(profiles, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, 0644)
}

func (a *App) SelectAppExecutable() (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("context not ready")
	}
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Select application executable (.exe)",
		Filters: []runtime.FileFilter{
			{
				DisplayName: "Executable files (*.exe)",
				Pattern:     "*.exe",
			},
			{
				DisplayName: "All files (*.*)",
				Pattern:     "*.*",
			},
		},
	})
}

func (a *App) SetWindowSize(w, h int) {
	if a.ctx != nil {
		runtime.WindowSetSize(a.ctx, w, h)
	}
}

func getClipboardText() (string, error) {
	r1, _, err := procOpenClipboard.Call(0)
	if r1 == 0 {
		return "", fmt.Errorf("open clipboard failed: %v", err)
	}
	defer procCloseClipboard.Call()

	hData, _, err := procGetClipboardData.Call(uintptr(cfUnicodeText))
	if hData == 0 {
		return "", fmt.Errorf("clipboard does not contain text")
	}

	rawSize, _, _ := procGlobalSize.Call(hData)
	if rawSize == 0 {
		return "", fmt.Errorf("clipboard memory size is zero")
	}

	ptr, _, err := procGlobalLock.Call(hData)
	if ptr == 0 {
		return "", fmt.Errorf("global lock failed: %v", err)
	}
	defer procGlobalUnlock.Call(hData)

	const maxBytes = 4096 * 2
	copyBytes := uintptr(rawSize)
	if copyBytes > maxBytes {
		copyBytes = maxBytes
	}
	// Ensure an even byte count for UTF-16 code units.
	copyBytes &^= 1
	if copyBytes == 0 {
		return "", nil
	}

	buf := make([]uint16, copyBytes/2)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, copyBytes)
	text := windows.UTF16ToString(buf)
	return strings.TrimSpace(text), nil
}

func setClipboardText(text string) error {
	utf16Data, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	byteLen := uintptr(len(utf16Data) * 2)

	r1, _, callErr := procOpenClipboard.Call(0)
	if r1 == 0 {
		return fmt.Errorf("open clipboard failed: %v", callErr)
	}
	defer procCloseClipboard.Call()

	procEmptyClipboard.Call()

	hMem, _, callErr := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return fmt.Errorf("global alloc failed: %v", callErr)
	}
	ptr, _, callErr := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("global lock failed: %v", callErr)
	}
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&utf16Data[0])), byteLen)
	procGlobalUnlock.Call(hMem)

	res, _, callErr := procSetClipboardData.Call(uintptr(cfUnicodeText), hMem)
	if res == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("set clipboard data failed: %v", callErr)
	}
	// Ownership of hMem transfers to the system on success.
	return nil
}

func (a *App) GetActiveProfile() (*Profile, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.getActiveProfileLocked()
}

func (a *App) getActiveProfileLocked() (*Profile, error) {
	profiles, err := loadProfiles()
	if err != nil {
		return nil, err
	}
	for _, p := range profiles {
		if p.Selected {
			return &p, nil
		}
	}
	if len(profiles) > 0 {
		profiles[0].Selected = true
		_ = saveProfiles(profiles)
		return &profiles[0], nil
	}
	return nil, fmt.Errorf("no profiles available")
}

func (a *App) GetProfiles() ([]Profile, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return loadProfiles()
}

func (a *App) ImportURI(rawURI string) (*Profile, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	p, err := parseURIIntoProfile(rawURI)
	if err != nil {
		return nil, err
	}

	profiles, err := loadProfiles()
	if err != nil {
		return nil, err
	}
	for i := range profiles {
		profiles[i].Selected = false
	}
	p.Selected = true
	profiles = append([]Profile{*p}, profiles...)
	if err := saveProfiles(profiles); err != nil {
		return nil, fmt.Errorf("failed to save: %w", err)
	}

	return p, nil
}

func (a *App) ImportFromClipboard() (*Profile, error) {
	text, err := getClipboardText()
	if err != nil {
		return nil, fmt.Errorf("clipboard is empty")
	}
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "aetheria://") && !strings.HasPrefix(text, "hy2://") && !strings.HasPrefix(text, "hysteria2://") {
		return nil, fmt.Errorf("clipboard does not contain an aetheria:// or hy2:// link")
	}
	return a.ImportURI(text)
}

func (a *App) SelectProfile(id string) (*Profile, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	profiles, err := loadProfiles()
	if err != nil {
		return nil, err
	}

	var selected *Profile
	for i := range profiles {
		if profiles[i].ID == id {
			profiles[i].Selected = true
			selected = &profiles[i]
		} else {
			profiles[i].Selected = false
		}
	}

	if selected == nil {
		return nil, fmt.Errorf("profile not found")
	}

	if err := saveProfiles(profiles); err != nil {
		return nil, err
	}
	return selected, nil
}

func (a *App) DeleteProfile(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	profiles, err := loadProfiles()
	if err != nil {
		return err
	}

	if len(profiles) == 0 {
		return fmt.Errorf("nodes list is empty")
	}

	newProfiles := make([]Profile, 0, len(profiles)-1)
	wasSelected := false
	for _, p := range profiles {
		if p.ID == id {
			if p.Selected {
				wasSelected = true
			}
			continue
		}
		newProfiles = append(newProfiles, p)
	}

	if wasSelected && len(newProfiles) > 0 {
		newProfiles[0].Selected = true
	}

	return saveProfiles(newProfiles)
}

func (a *App) Connect(mode string) (string, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "tun" && mode != "proxy" {
		mode = "tun"
	}

	a.mu.Lock()
	if ok, _ := a.checkTunnelStatusLocked(); ok {
		a.mu.Unlock()
		return "Already connected", nil
	}

	profile, err := a.getActiveProfileLocked()
	if err != nil || profile == nil {
		a.mu.Unlock()
		return "", fmt.Errorf("no node selected (please paste an aetheria:// link)")
	}

	oldCmd := a.detachCoreCmdLocked()
	a.lastError = ""
	a.coreConnected = false
	a.coreTunReady = false
	a.connectedSince = time.Time{}
	a.isConnecting = true
	a.mode = mode
	a.connectSeq++
	curSeq := a.connectSeq
	a.mu.Unlock()

	a.cleanupProcess(oldCmd)

	a.mu.Lock()
	if a.connectSeq != curSeq {
		a.mu.Unlock()
		return "", fmt.Errorf("connection cancelled")
	}

	exeDir := getClientDir()
	exePath := filepath.Join(exeDir, "aetheria.exe")
	if _, err := os.Stat(exePath); os.IsNotExist(err) {
		a.isConnecting = false
		a.lastError = fmt.Sprintf("aetheria.exe not found in %s", exeDir)
		a.mu.Unlock()
		return "", fmt.Errorf("aetheria.exe not found in %s", exeDir)
	}

	routingCfg := loadRoutingConfig()
	traceEnabled := a.traceEnabled
	traceMaxPkts := a.traceMaxPackets
	var tracePath string
	if traceEnabled {
		tracePath = a.prepareNextTracePathLocked()
		if traceMaxPkts <= 0 {
			traceMaxPkts = 3000
		}
	}
	a.mu.Unlock()

	runtimeYAML := generateRuntimeYAML(profile, mode, routingCfg, nil, a.appendCoreLog)
	runtimeConfigPath := filepath.Join(exeDir, "runtime-config.yaml")
	if err := writeFileAtomic(runtimeConfigPath, []byte(runtimeYAML), 0600); err != nil {
		a.mu.Lock()
		if a.connectSeq == curSeq {
			a.isConnecting = false
			a.lastError = fmt.Sprintf("config generation error: %v", err)
		}
		a.mu.Unlock()
		return "", fmt.Errorf("config generation error: %w", err)
	}

	cmd := exec.Command(exePath, "-c", runtimeConfigPath)
	cmd.Dir = exeDir
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	if traceEnabled && tracePath != "" {
		cmd.Env = append(os.Environ(),
			"AETHERIA_WEBRTC_TRACE="+tracePath,
			fmt.Sprintf("AETHERIA_WEBRTC_TRACE_MAX_PACKETS=%d", traceMaxPkts),
		)
		a.appendCoreLog("debug", fmt.Sprintf("Wire trace enabled -> %s (cap=%d pkts)", tracePath, traceMaxPkts))
	}
	a.appendCoreLog("debug", fmt.Sprintf("Launching %s (%s mode, server=%s)", exePath, mode, profile.Server))

	var errBuf strings.Builder
	stdoutPipe, stdoutErr := cmd.StdoutPipe()
	if stdoutErr != nil {
		a.appendCoreLog("stderr", fmt.Sprintf("[!] StdoutPipe error: %v", stdoutErr))
	}
	stderrPipe, stderrErr := cmd.StderrPipe()
	if stderrErr != nil {
		a.appendCoreLog("stderr", fmt.Sprintf("[!] StderrPipe error: %v", stderrErr))
	}

	a.mu.Lock()
	if a.connectSeq != curSeq {
		a.mu.Unlock()
		return "", fmt.Errorf("connection cancelled")
	}
	if err := cmd.Start(); err != nil {
		a.isConnecting = false
		a.lastError = fmt.Sprintf("failed to launch aetheria.exe: %v", err)
		a.mu.Unlock()
		a.appendCoreLog("stderr", fmt.Sprintf("[!] Launch error %s: %v", exePath, err))
		return "", fmt.Errorf("failed to launch aetheria: %w", err)
	}
	a.cmd = cmd
	a.mode = mode
	a.mu.Unlock()

	if stdoutPipe != nil {
		go a.attachCorePipe("stdout", stdoutPipe, nil)
	}
	if stderrPipe != nil {
		go a.attachCorePipe("stderr", stderrPipe, &errBuf)
	}

	// Notice if a third-party TUN adapter (like happ-tun) is running on the host
	if _, err := net.InterfaceByName("happ-tun"); err == nil {
		a.appendCoreLog("debug", "[i] Detected active happ-tun adapter. If Aetheria TUN does not intercept traffic, disconnect other VPNs.")
	}

	exited := make(chan error, 1)
	go func(seq uint64, runMode string) {
		waitErr := cmd.Wait()
		var shouldReconnect bool
		var attempt int
		var backoff time.Duration
		var logMsg string

		a.mu.Lock()
		if a.connectSeq == seq {
			wasConnected := !a.connectedSince.IsZero()
			a.cmd = nil
			a.isConnecting = false
			a.coreConnected = false
			a.coreTunReady = false
			a.connectedSince = time.Time{}
			if wasConnected {
				if waitErr != nil {
					a.lastError = fmt.Sprintf("Core process aetheria.exe exited with error: %v", waitErr)
				} else {
					a.lastError = "Core process aetheria.exe terminated."
				}
				logMsg = a.lastError
				if a.reconnectAttempts < maxAutoReconnectAttempts {
					a.reconnectAttempts++
					attempt = a.reconnectAttempts
					backoff = time.Duration(1<<uint(attempt-1)) * 500 * time.Millisecond
					if backoff > 8*time.Second {
						backoff = 8 * time.Second
					}
					shouldReconnect = true
				}
			}
		}
		a.mu.Unlock()

		if logMsg != "" {
			a.appendCoreLog("stderr", "[!] "+logMsg)
		}
		if runMode == "proxy" {
			setSystemProxy(false, "")
		}
		if shouldReconnect {
			a.appendCoreLog("debug", fmt.Sprintf("[↻] Connection lost unexpectedly. Auto-reconnect %d/%d in %v...", attempt, maxAutoReconnectAttempts, backoff))
			go func() {
				time.Sleep(backoff)
				a.mu.Lock()
				stillSame := a.connectSeq == seq && a.connectedSince.IsZero() && !a.isConnecting
				a.mu.Unlock()
				if stillSame {
					_, _ = a.Connect(runMode)
				}
			}()
		} else if logMsg != "" {
			a.appendCoreLog("stderr", fmt.Sprintf("[!] Auto-reconnect stopped after %d attempts.", maxAutoReconnectAttempts))
		}
		exited <- waitErr
	}(curSeq, mode)

	if mode == "tun" {
		tunReady := false
		tunDeadline := time.Now().Add(12 * time.Second)
		ifaceConfirmed := false

		for time.Now().Before(tunDeadline) {
			a.mu.Lock()
			cancelled := a.connectSeq != curSeq
			hasCoreTun := a.coreConnected && a.coreTunReady && a.cmd != nil
			a.mu.Unlock()
			if cancelled {
				return "", fmt.Errorf("connection cancelled")
			}

			select {
			case waitErr := <-exited:
				a.coreLogMu.Lock()
				errMsg := strings.TrimSpace(errBuf.String())
				a.coreLogMu.Unlock()
				if errMsg == "" {
					errMsg = fmt.Sprintf("%v", waitErr)
				}
				if strings.Contains(errMsg, "Access is denied") {
					errMsg = "Access is denied (run as Administrator for TUN mode or select System Proxy 8080)"
				}
				a.mu.Lock()
				if a.connectSeq == curSeq {
					a.lastError = fmt.Sprintf("core failure: %s", errMsg)
					a.isConnecting = false
				}
				a.mu.Unlock()
				a.appendCoreLog("stderr", fmt.Sprintf("[!] Core aetheria.exe exited: %s", errMsg))
				return "", fmt.Errorf("core failure: %s", errMsg)
			default:
			}

			if _, err := net.InterfaceByName("aetheria-tun"); err == nil {
				ifaceConfirmed = true
				if hasCoreTun {
					tunReady = true
					break
				}
				tunReady = true
				// Give core a brief window to log TUN listening so routes are installed
				// before netsh configures DNS.
				if time.Until(tunDeadline) < 9000*time.Millisecond {
					break
				}
			}

			if hasCoreTun && time.Until(tunDeadline) < 9500*time.Millisecond {
				tunReady = true
				break
			}

			time.Sleep(100 * time.Millisecond)
		}

		if !tunReady {
			var failCmd *exec.Cmd
			a.mu.Lock()
			if a.connectSeq == curSeq {
				failCmd = a.detachCoreCmdLocked()
				a.isConnecting = false
			}
			failMsg := "aetheria-tun adapter failed to start within 12s (run as Administrator, disable conflicting VPNs, or use Proxy 8080)"
			a.lastError = failMsg
			a.mu.Unlock()
			a.cleanupProcess(failCmd)
			a.appendCoreLog("stderr", fmt.Sprintf("[!] %s", failMsg))
			return "", fmt.Errorf("%s", failMsg)
		}

		if !ifaceConfirmed {
			a.appendCoreLog("debug", "[!] WebRTC and TUN core active, but aetheria-tun adapter is not detected by OS. Capture and tunnel continue.")
		}

		// Configure DNS before reporting connected so the tunnel works immediately
		// instead of stalling at 0.0 KB/s until async netsh finishes.
		var dnsErr error
		for attempt := 0; attempt < 3; attempt++ {
			c1 := exec.Command("netsh", "interface", "ip", "set", "dns", "name=aetheria-tun", "source=static", "address=1.1.1.1")
			c1.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
			if dnsErr = c1.Run(); dnsErr == nil {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		if dnsErr != nil {
			a.appendCoreLog("stderr", fmt.Sprintf("[!] Failed to set primary DNS on aetheria-tun: %v", dnsErr))
		} else {
			c2 := exec.Command("netsh", "interface", "ip", "add", "dns", "name=aetheria-tun", "address=8.8.8.8", "index=2")
			c2.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
			if err := c2.Run(); err != nil {
				a.appendCoreLog("stderr", fmt.Sprintf("[!] Failed to set secondary DNS on aetheria-tun: %v", err))
			}
		}
		flushCmd := exec.Command("ipconfig", "/flushdns")
		flushCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		_ = flushCmd.Run()

		probeClient := &http.Client{
			Timeout: 1200 * time.Millisecond,
		}

		probeDeadline := time.Now().Add(2000 * time.Millisecond)
		for time.Now().Before(probeDeadline) {
			a.mu.Lock()
			cancelled := a.connectSeq != curSeq
			a.mu.Unlock()
			if cancelled {
				return "", fmt.Errorf("connection cancelled")
			}

			select {
			case waitErr := <-exited:
				a.mu.Lock()
				if a.connectSeq == curSeq {
					a.lastError = fmt.Sprintf("core failure during handshake: %v", waitErr)
					a.isConnecting = false
				}
				a.mu.Unlock()
				return "", fmt.Errorf("core failure during handshake: %v", waitErr)
			default:
			}

			if probeDirect(probeClient, "tun") {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}

	} else if mode == "proxy" {
		proxyReady := false
		deadline := time.Now().Add(5 * time.Second)

		for time.Now().Before(deadline) {
			a.mu.Lock()
			cancelled := a.connectSeq != curSeq
			a.mu.Unlock()
			if cancelled {
				return "", fmt.Errorf("connection cancelled")
			}

			select {
			case waitErr := <-exited:
				a.mu.Lock()
				if a.connectSeq == curSeq {
					a.lastError = fmt.Sprintf("core failure: %v", waitErr)
					a.isConnecting = false
				}
				a.mu.Unlock()
				return "", fmt.Errorf("core failure: %v", waitErr)
			default:
			}

			conn, err := net.DialTimeout("tcp", "127.0.0.1:8080", 200*time.Millisecond)
			if err == nil {
				conn.Close()
				proxyReady = true
				setSystemProxy(true, "127.0.0.1:8080")
				break
			}
			time.Sleep(150 * time.Millisecond)
		}

		if !proxyReady {
			var failCmd *exec.Cmd
			a.mu.Lock()
			if a.connectSeq == curSeq {
				failCmd = a.detachCoreCmdLocked()
				a.isConnecting = false
			}
			failMsg := "system proxy port 127.0.0.1:8080 did not respond within 5s"
			a.lastError = failMsg
			a.mu.Unlock()
			a.cleanupProcess(failCmd)
			a.appendCoreLog("stderr", fmt.Sprintf("[!] %s", failMsg))
			return "", fmt.Errorf("%s", failMsg)
		}

		proxyURL, _ := url.Parse("http://127.0.0.1:8080")
		probeClient := &http.Client{
			Timeout: 1500 * time.Millisecond,
			Transport: &http.Transport{
				Proxy: http.ProxyURL(proxyURL),
			},
		}
		_ = probeDirect(probeClient, "proxy")
	}

	a.mu.Lock()
	if a.connectSeq != curSeq {
		a.mu.Unlock()
		return "", fmt.Errorf("connection cancelled")
	}
	a.isConnecting = false
	a.reconnectAttempts = 0
	a.lastPingCheck = time.Time{}
	a.currPing = 0
	if a.connectedSince.IsZero() {
		a.connectedSince = time.Now()
	}
	a.lastError = ""
	a.mu.Unlock()

	if mode == "tun" {
		targetNames := extractTargetExeNames(routingCfg)
		if len(targetNames) > 0 {
			a.appendCoreLog("debug", fmt.Sprintf("[bypass] Native per-process bypass active in core for %d app(s)", len(targetNames)))
		}
	}

	a.appendCoreLog("debug", fmt.Sprintf("[✓] Connected to server in %s mode! Tunnel active.", strings.ToUpper(mode)))
	return "Connected", nil
}

func (a *App) Disconnect() error {
	a.mu.Lock()
	a.connectSeq++
	a.reconnectAttempts = 0
	a.connectedSince = time.Time{}
	a.coreConnected = false
	a.coreTunReady = false
	a.isConnecting = false
	a.lastError = ""
	oldCmd := a.detachCoreCmdLocked()
	a.mu.Unlock()

	a.cleanupProcess(oldCmd)
	setSystemProxy(false, "")

	// Remove generated config containing plaintext auth after stopping the core.
	runtimeConfigPath := filepath.Join(getClientDir(), "runtime-config.yaml")
	if err := os.Remove(runtimeConfigPath); err != nil && !os.IsNotExist(err) {
		a.appendCoreLog("debug", fmt.Sprintf("[i] Could not remove runtime-config.yaml: %v", err))
	}

	a.appendCoreLog("debug", "[i] Disconnected by user.")
	return nil
}

func (a *App) GetStatus() Status {
	a.mu.Lock()
	defer a.mu.Unlock()

	connected, activeMode := a.checkTunnelStatusLocked()
	runtimeStr := "00:00"
	if connected {
		if a.connectedSince.IsZero() {
			a.connectedSince = time.Now()
		}
		dur := time.Since(a.connectedSince)
		totalSec := int(dur.Seconds())
		runtimeStr = fmt.Sprintf("%02d:%02d", totalSec/60, totalSec%60)
	} else {
		if !a.isConnecting {
			a.connectedSince = time.Time{}
		}
	}

	return Status{
		Connected:     connected,
		Connecting:    a.isConnecting,
		CoreConnected: a.coreConnected,
		Mode:          activeMode,
		DownSpeed:     a.currDown,
		UpSpeed:       a.currUp,
		DownBps:       a.currDownBps,
		UpBps:         a.currUpBps,
		Ping:          a.currPing,
		Runtime:       runtimeStr,
		LastError:     a.lastError,
	}
}

func (a *App) MinimizeWindow() {
	a.mu.Lock()
	a.windowVisible = false
	a.mu.Unlock()
	if a.ctx != nil {
		runtime.WindowHide(a.ctx)
	}
}

func (a *App) CloseWindow() {
	a.mu.Lock()
	a.windowVisible = false
	a.mu.Unlock()
	if a.ctx != nil {
		runtime.WindowHide(a.ctx)
	}
}

func (a *App) checkTunnelStatusLocked() (bool, string) {
	running := false
	if a.cmd != nil && a.cmd.Process != nil {
		running = true
	} else if isProcessRunning("aetheria.exe") {
		running = true
	}

	if !running {
		return false, ""
	}

	activeMode := a.mode
	if activeMode == "" {
		activeMode = "tun"
	}

	if activeMode == "proxy" {
		if isSystemProxyActive() {
			return true, "proxy"
		}
		conn, err := net.DialTimeout("tcp", "127.0.0.1:8080", 60*time.Millisecond)
		if err == nil {
			conn.Close()
			return true, "proxy"
		}
		if a.coreConnected || !a.connectedSince.IsZero() {
			return true, "proxy"
		}
		return false, ""
	}

	// TUN mode: if wintun interface exists, or if core logged connected/TUN ready, or if session was established
	if _, err := net.InterfaceByName("aetheria-tun"); err == nil {
		return true, "tun"
	}
	if a.coreConnected || a.coreTunReady || !a.connectedSince.IsZero() {
		return true, "tun"
	}
	return false, ""
}

func (a *App) telemetryLoop() {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		now := time.Now()
		inOct, outOct := getTunBytes()

		a.mu.Lock()
		deltaSec := now.Sub(a.lastCheck).Seconds()
		if deltaSec <= 0 {
			deltaSec = 1
		}

		if a.lastInOct > 0 && inOct >= a.lastInOct {
			downBps := float64(inOct-a.lastInOct) / deltaSec
			a.currDown = formatSpeed(downBps)
			a.currDownBps = downBps
		} else {
			a.currDown = "0.0 KB/s"
			a.currDownBps = 0
		}

		if a.lastOutOct > 0 && outOct >= a.lastOutOct {
			upBps := float64(outOct-a.lastOutOct) / deltaSec
			a.currUp = formatSpeed(upBps)
			a.currUpBps = upBps
		} else {
			a.currUp = "0.0 KB/s"
			a.currUpBps = 0
		}

		a.lastInOct = inOct
		a.lastOutOct = outOct
		a.lastCheck = now

		connected, _ := a.checkTunnelStatusLocked()
		shouldPing := connected && a.windowVisible && !a.pingInFlight && now.Sub(a.lastPingCheck) >= 4*time.Second
		if shouldPing {
			a.pingInFlight = true
			a.lastPingCheck = now
		} else if !connected {
			a.currPing = 0
		}
		statusItem := a.trayStatusItem
		toggleItem := a.trayToggleItem
		a.mu.Unlock()

		if shouldPing {
			go func() {
				ms := measureTunnelPing()
				a.mu.Lock()
				a.currPing = ms
				a.pingInFlight = false
				a.mu.Unlock()
			}()
		}

		if statusItem != nil && toggleItem != nil {
			if connected {
				statusItem.SetTitle("Status: Protected")
				toggleItem.SetTitle("Disconnect")
			} else {
				statusItem.SetTitle("Status: Disconnected")
				toggleItem.SetTitle("Connect")
			}
		}
	}
}

func measureTunnelPing() int {
	client := &http.Client{
		Timeout: 1800 * time.Millisecond,
		Transport: &http.Transport{
			DisableKeepAlives: true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// Measure HTTP request-to-first-response-byte RTT rather than bare TCP dial:
	// on Windows sing-tun accepts TCP locally in ~1ms before the remote handshake finishes.
	targets := []string{
		"http://1.1.1.1/cdn-cgi/trace",
		"http://1.0.0.1/cdn-cgi/trace",
	}
	for _, target := range targets {
		var reqSent time.Time
		var rtt time.Duration
		trace := &httptrace.ClientTrace{
			WroteRequest: func(_ httptrace.WroteRequestInfo) {
				reqSent = time.Now()
			},
			GotFirstResponseByte: func() {
				if !reqSent.IsZero() {
					rtt = time.Since(reqSent)
				}
			},
		}
		req, err := http.NewRequestWithContext(httptrace.WithClientTrace(context.Background(), trace), http.MethodGet, target, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Connection", "close")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if rtt > 0 {
			ms := int(rtt.Milliseconds())
			if ms < 1 {
				ms = 1
			}
			return ms
		}
	}
	return 0
}

func getTunBytes() (uint64, uint64) {
	iface, err := net.InterfaceByName("aetheria-tun")
	if err != nil {
		return 0, 0
	}

	buf := make([]byte, 1352)
	*(*uint32)(unsafe.Pointer(&buf[8])) = uint32(iface.Index)

	r1, _, _ := procGetIfEntry2.Call(uintptr(unsafe.Pointer(&buf[0])))
	if r1 != 0 {
		return 0, 0
	}

	inOct := *(*uint64)(unsafe.Pointer(&buf[1208]))
	outOct := *(*uint64)(unsafe.Pointer(&buf[1280]))
	return inOct, outOct
}

func formatSpeed(bps float64) string {
	if bps < 1024*1024 {
		return fmt.Sprintf("%.1f KB/s", bps/1024)
	}
	return fmt.Sprintf("%.1f MB/s", bps/(1024*1024))
}

func getClientDir() string {
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if _, err := os.Stat(filepath.Join(dir, "aetheria.exe")); err == nil {
			return dir
		}
		sub := filepath.Join(dir, "Aetheria-Client")
		if _, err := os.Stat(filepath.Join(sub, "aetheria.exe")); err == nil {
			return sub
		}
	}

	if cwd, err := os.Getwd(); err == nil {
		if _, err := os.Stat(filepath.Join(cwd, "aetheria.exe")); err == nil {
			return cwd
		}
	}

	if home, err := os.UserHomeDir(); err == nil {
		if isDebugEdition {
			candDbg := filepath.Join(home, "Desktop", "Aetheria-Debug")
			if _, err := os.Stat(filepath.Join(candDbg, "aetheria.exe")); err == nil {
				return candDbg
			}
		}
		cand := filepath.Join(home, "Desktop", "Aetheria-Client")
		if _, err := os.Stat(filepath.Join(cand, "aetheria.exe")); err == nil {
			return cand
		}
	}

	exe, _ := os.Executable()
	return filepath.Dir(exe)
}

func isSystemProxyActive() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetIntegerValue("ProxyEnable")
	return err == nil && val == 1
}

func setSystemProxy(enable bool, addr string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()

	if enable {
		_ = k.SetDWordValue("ProxyEnable", 1)
		_ = k.SetStringValue("ProxyServer", addr)

		routing := loadRoutingConfig()
		_ = k.SetStringValue("ProxyOverride", buildProxyOverride(routing))
	} else {
		_ = k.SetDWordValue("ProxyEnable", 0)
	}

	wininet := syscall.NewLazyDLL("wininet.dll")
	setOption := wininet.NewProc("InternetSetOptionW")
	setOption.Call(0, 39, 0, 0)
	setOption.Call(0, 37, 0, 0)
}
