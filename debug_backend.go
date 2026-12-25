package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

var (
	modShell32        = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW = modShell32.NewProc("ShellExecuteW")
)

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

type AppMeta struct {
	DebugMode       bool   `json:"debugMode"`
	ExeDir          string `json:"exeDir"`
	CoreBinaryPath  string `json:"coreBinaryPath"`
	TraceEnabled    bool   `json:"traceEnabled"`
	TraceMaxPackets int    `json:"traceMaxPackets"`
	ActiveTraceFile string `json:"activeTraceFile"`
	ActiveMode      string `json:"activeMode"`
}

type LivePacketMeta struct {
	Index   int     `json:"index"`
	TimeMs  float64 `json:"timeMs"`
	Dir     string  `json:"dir"`
	Src     string  `json:"src"`
	Dst     string  `json:"dst"`
	Proto   string  `json:"proto"`
	Summary string  `json:"summary"`
	Size    int     `json:"size"`
	Entropy float64 `json:"entropy"`
}

type LiveTraceState struct {
	Available         bool             `json:"available"`
	TraceFile         string           `json:"traceFile"`
	FileSizeBytes     int64            `json:"fileSizeBytes"`
	DurationMs        float64          `json:"durationMs"`
	CapturedPackets   int              `json:"capturedPackets"`
	TotalPacketsEver  uint64           `json:"totalPacketsEver"`
	MaxPackets        int              `json:"maxPackets"`
	TotalBytes        int              `json:"totalBytes"`
	OpusCount         int              `json:"opusCount"`
	VP8Count          int              `json:"vp8Count"`
	DistinctVP8Frames int              `json:"distinctVp8Frames"`
	STUNCount         int              `json:"stunCount"`
	DTLSCount         int              `json:"dtlsCount"`
	SRTCPCount        int              `json:"srtcpCount"`
	MeanMediaEntropy  float64          `json:"meanMediaEntropy"`
	AggregateEntropy  float64          `json:"aggregateEntropy"`
	ControlEntropy    float64          `json:"controlEntropy"`
	WeightedEntropy   float64          `json:"weightedEntropy"`
	SawSTUNBinding    bool             `json:"sawStunBinding"`
	SawClientHello    bool             `json:"sawClientHello"`
	SawHelloVerify    bool             `json:"sawHelloVerify"`
	SawCertRequest    bool             `json:"sawCertRequest"`
	SawSRTPActive     bool             `json:"sawSrtpActive"`
	RecentPackets     []LivePacketMeta `json:"recentPackets"`
	UpdatedAtUnixMs   int64            `json:"updatedAtUnixMs"`
}

type CoreLogEntry struct {
	Time   string `json:"time"`
	Stream string `json:"stream"`
	Line   string `json:"line"`
}

type TraceFileSummary struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	ModTime   string `json:"modTime"`
	Active    bool   `json:"active"`
}

type DebugStatePayload struct {
	Meta        AppMeta            `json:"meta"`
	Trace       LiveTraceState     `json:"trace"`
	CoreLogs    []CoreLogEntry     `json:"coreLogs"`
	SavedTraces []TraceFileSummary `json:"savedTraces"`
}

func (a *App) getAppMetaLocked() AppMeta {
	exeDir := getClientDir()
	return AppMeta{
		DebugMode:       isDebugEdition,
		ExeDir:          exeDir,
		CoreBinaryPath:  filepath.Join(exeDir, "aetheria.exe"),
		TraceEnabled:    a.traceEnabled,
		TraceMaxPackets: a.traceMaxPackets,
		ActiveTraceFile: a.activeTraceFile,
		ActiveMode:      a.mode,
	}
}

func (a *App) GetAppMeta() AppMeta {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.getAppMetaLocked()
}

func (a *App) SetTraceOptions(enabled bool, maxPackets int) AppMeta {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.traceEnabled = enabled
	if maxPackets == 0 {
		a.traceMaxPackets = 5000
	} else if maxPackets > 0 {
		if maxPackets > 25000 {
			maxPackets = 25000
		}
		a.traceMaxPackets = maxPackets
	}
	return a.getAppMetaLocked()
}

func (a *App) SelectTraceFile(path string) AppMeta {
	a.mu.Lock()
	defer a.mu.Unlock()
	cleaned := filepath.Clean(strings.TrimSpace(path))
	if cleaned != "" && cleaned != "." {
		if _, err := os.Stat(cleaned); err == nil {
			a.activeTraceFile = cleaned
		}
	}
	return a.getAppMetaLocked()
}

func (a *App) ToggleMaximizeWindow() {
	if a.ctx != nil {
		runtime.WindowToggleMaximise(a.ctx)
	}
}

func (a *App) appendCoreLog(stream, line string) {
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return
	}
	// Strip ANSI color escape codes (e.g. \x1b[34mINFO\x1b[0m) so logs in UI are clean and readable!
	line = ansiEscapeRe.ReplaceAllString(line, "")
	entry := CoreLogEntry{
		Time:   time.Now().Format("15:04:05.000"),
		Stream: stream,
		Line:   line,
	}
	a.coreLogMu.Lock()
	const maxLogLines = 400
	a.coreLogs = append(a.coreLogs, entry)
	if len(a.coreLogs) > maxLogLines {
		a.coreLogs = a.coreLogs[len(a.coreLogs)-maxLogLines:]
	}
	a.coreLogMu.Unlock()
}

func (a *App) attachCorePipe(stream string, r io.Reader, errBuf *strings.Builder) {
	scanner := bufio.NewScanner(r)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 512*1024)
	for scanner.Scan() {
		line := scanner.Text()
		a.appendCoreLog(stream, line)

		if strings.Contains(line, "connected to server") {
			a.mu.Lock()
			a.coreConnected = true
			if a.connectedSince.IsZero() {
				a.connectedSince = time.Now()
			}
			a.mu.Unlock()
		}
		if strings.Contains(line, "TUN listening") {
			a.mu.Lock()
			a.coreTunReady = true
			a.mu.Unlock()
		}

		if errBuf != nil {
			a.coreLogMu.Lock()
			if errBuf.Len() < 8192 {
				errBuf.WriteString(line)
				errBuf.WriteByte('\n')
			}
			a.coreLogMu.Unlock()
		}
	}
}

func (a *App) GetCoreLogs() []CoreLogEntry {
	a.coreLogMu.Lock()
	defer a.coreLogMu.Unlock()
	out := make([]CoreLogEntry, len(a.coreLogs))
	copy(out, a.coreLogs)
	return out
}

func (a *App) ClearCoreLogs() {
	a.coreLogMu.Lock()
	a.coreLogs = nil
	a.coreLogMu.Unlock()
}

func getTracesDir() string {
	return filepath.Join(getClientDir(), "traces")
}

func (a *App) prepareNextTracePathLocked() string {
	tracesDir := getTracesDir()
	_ = os.MkdirAll(tracesDir, 0755)
	name := fmt.Sprintf("webrtc_live_%s.log", time.Now().Format("20060102_150405"))
	path := filepath.Join(tracesDir, name)
	a.activeTraceFile = path
	return path
}

func listTraceFiles(active string) []TraceFileSummary {
	dir := getTracesDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []TraceFileSummary{}
	}
	var out []TraceFileSummary
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".log") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(dir, e.Name())
		out = append(out, TraceFileSummary{
			Name:      e.Name(),
			Path:      full,
			SizeBytes: info.Size(),
			ModTime:   info.ModTime().Format("02.01 15:04:05"),
			Active:    strings.EqualFold(filepath.Clean(full), filepath.Clean(active)),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name > out[j].Name
	})
	if len(out) > 20 {
		out = out[:20]
	}
	return out
}

func (a *App) GetDebugState() DebugStatePayload {
	a.mu.Lock()
	meta := a.getAppMetaLocked()
	a.mu.Unlock()

	var trace LiveTraceState
	if meta.ActiveTraceFile != "" {
		if st, err := os.Stat(meta.ActiveTraceFile); err == nil {
			trace.FileSizeBytes = st.Size()
			trace.TraceFile = meta.ActiveTraceFile
		}
		if raw, err := os.ReadFile(meta.ActiveTraceFile + ".live.json"); err == nil {
			if err := json.Unmarshal(raw, &trace); err == nil {
				trace.Available = true
				if st, err := os.Stat(meta.ActiveTraceFile); err == nil {
					trace.FileSizeBytes = st.Size()
				}
			}
		}
	}

	return DebugStatePayload{
		Meta:        meta,
		Trace:       trace,
		CoreLogs:    a.GetCoreLogs(),
		SavedTraces: listTraceFiles(meta.ActiveTraceFile),
	}
}

func safeUTF8Prefix(data []byte, maxBytes int) string {
	if len(data) <= maxBytes {
		return string(data)
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(data[end]) {
		end--
	}
	return string(data[:end])
}

func safeUTF8Suffix(data []byte, maxBytes int) string {
	if len(data) <= maxBytes {
		return string(data)
	}
	start := len(data) - maxBytes
	for start < len(data) && !utf8.RuneStart(data[start]) {
		start++
	}
	return string(data[start:])
}

func (a *App) GetTracePreview(maxBytes int) (string, error) {
	a.mu.Lock()
	path := a.activeTraceFile
	a.mu.Unlock()

	if path == "" {
		return "Wire capture not started. Connect in Debug Studio with 'Live Wire Tracer' enabled.", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "Waiting for first UDP/STUN/DTLS packets...", nil
		}
		return "", err
	}
	if maxBytes <= 0 {
		maxBytes = 48 * 1024
	}
	if len(data) <= maxBytes {
		return string(data), nil
	}
	headLen := maxBytes / 3
	tailLen := maxBytes - headLen
	head := safeUTF8Prefix(data, headLen)
	tail := safeUTF8Suffix(data, tailLen)
	skipped := len(data) - len(head) - len(tail)
	if skipped < 0 {
		skipped = 0
	}
	return fmt.Sprintf("%s\n\n... [skipped %d bytes; full file: %s] ...\n\n%s",
		head,
		skipped,
		path,
		tail,
	), nil
}

func shellOpenPath(target string) error {
	verbPtr, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	r1, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(targetPtr)),
		0,
		0,
		1, // SW_SHOWNORMAL
	)
	if r1 <= 32 {
		return fmt.Errorf("ShellExecuteW failed (code %d): %v", r1, callErr)
	}
	return nil
}

func (a *App) OpenTraceFile(path string) error {
	target := strings.TrimSpace(path)
	if target == "" {
		a.mu.Lock()
		target = a.activeTraceFile
		a.mu.Unlock()
	}
	if target == "" {
		return fmt.Errorf("trace dump file not created yet")
	}
	cleaned := filepath.Clean(target)
	tracesDir := filepath.Clean(getTracesDir())
	rel, err := filepath.Rel(tracesDir, cleaned)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return fmt.Errorf("refusing to open path outside traces directory")
	}
	if _, err := os.Stat(cleaned); err != nil {
		return fmt.Errorf("trace file not found: %s", cleaned)
	}
	return shellOpenPath(cleaned)
}

func (a *App) OpenTracesFolder() error {
	dir := getTracesDir()
	_ = os.MkdirAll(dir, 0755)
	return shellOpenPath(dir)
}

func (a *App) SaveTraceToDesktop(path string) (string, error) {
	src := strings.TrimSpace(path)
	if src == "" {
		a.mu.Lock()
		src = a.activeTraceFile
		a.mu.Unlock()
	}
	if src == "" {
		return "", fmt.Errorf("no active dump file to save")
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return "", fmt.Errorf("failed to read trace: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dstName := fmt.Sprintf("aetheria_live_trace_%s.log", time.Now().Format("20060102_150405"))
	dstPath := filepath.Join(home, "Desktop", dstName)
	if err := os.WriteFile(dstPath, raw, 0644); err != nil {
		return "", err
	}
	return dstPath, nil
}

func (a *App) CopyTracePathToClipboard() (string, error) {
	a.mu.Lock()
	path := a.activeTraceFile
	a.mu.Unlock()
	if path == "" {
		return "", fmt.Errorf("no active trace file path")
	}
	if err := setClipboardText(path); err != nil {
		return path, fmt.Errorf("failed to copy to clipboard: %w", err)
	}
	return path, nil
}
