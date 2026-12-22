package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	StatePending           = "pending"
	StateConnecting        = "connecting"
	StatePreflight         = "preflight"
	StateMediaInserted     = "media_inserted"
	StateBootOverrideSet   = "boot_override_set"
	StateRebooting         = "rebooting"
	StateBooting           = "booting"
	StateInstalling        = "installing"
	StateInstalled         = "installed"
	StateDiskBoot          = "disk_boot"
	StateRegistrationReady = "registration_ready"
	StateSuccess           = "success"
	StateSuccessUnverified = "success_unverified"
	StateFailed            = "failed"
	StateUnknown           = "unknown"
	StateSkipped           = "skipped"
)

var stateRank = map[string]int{
	StatePending: 0, StateConnecting: 1, StatePreflight: 2, StateMediaInserted: 3,
	StateBootOverrideSet: 4, StateBooting: 5, StateInstalling: 6, StateRebooting: 7,
	StateInstalled: 8, StateDiskBoot: 9, StateRegistrationReady: 10, StateSuccess: 11,
}

// Marker is one console signature. MinState gates the marker until the host has
// reached at least that state, which avoids matching words printed by the
// installer menu or the live environment.
type Marker struct {
	Name     string `yaml:"name" json:"name"`
	Pattern  string `yaml:"pattern" json:"pattern"`
	State    string `yaml:"state,omitempty" json:"state,omitempty"`
	Severity string `yaml:"severity,omitempty" json:"severity,omitempty"` // info, success, failure
	Once     bool   `yaml:"once,omitempty" json:"once,omitempty"`
	MinState string `yaml:"min_state,omitempty" json:"min_state,omitempty"`

	re *regexp.Regexp
}

type markerFile struct {
	Markers []Marker `yaml:"markers"`
}

type MarkerSet struct {
	Markers []Marker
}

func (m *MarkerSet) Compile() error {
	for i := range m.Markers {
		mk := &m.Markers[i]
		if strings.TrimSpace(mk.Name) == "" {
			return fmt.Errorf("marker %d has no name", i)
		}
		if strings.TrimSpace(mk.Pattern) == "" {
			return fmt.Errorf("marker %q has no pattern", mk.Name)
		}
		re, err := regexp.Compile(mk.Pattern)
		if err != nil {
			return fmt.Errorf("marker %q: %w", mk.Name, err)
		}
		mk.re = re
		switch mk.Severity {
		case "":
			mk.Severity = "info"
		case "info", "success", "failure":
		default:
			return fmt.Errorf("marker %q: severity must be info, success or failure", mk.Name)
		}
		if mk.MinState != "" {
			if _, ok := stateRank[mk.MinState]; !ok {
				return fmt.Errorf("marker %q: unknown min_state %q", mk.Name, mk.MinState)
			}
		}
	}
	return nil
}

// Matches returns markers that match line in the given state.
func (m *MarkerSet) Matches(line, state string) []Marker {
	var out []Marker
	rank, ok := stateRank[state]
	if !ok {
		rank = -1
	}
	for _, mk := range m.Markers {
		if mk.MinState != "" {
			min, ok := stateRank[mk.MinState]
			if !ok || rank < min {
				continue
			}
		}
		if mk.re.MatchString(line) {
			out = append(out, mk)
		}
	}
	return out
}

func DefaultMarkers() *MarkerSet {
	m := &MarkerSet{Markers: []Marker{
		{Name: "boot_started", Pattern: `(?i)(Loading kernel|Linux version \d|Palette eXtended Kubernetes Edge Installer|Palette Edge Installer)`, State: StateBooting, Severity: "info", Once: true},
		{Name: "installer_started", Pattern: `(?i)(kairos-agent|immucore|stylus-agent|starting palette|install mode)`, State: StateInstalling, Severity: "info", Once: true},
		{Name: "install_progress", Pattern: `(?i)(installing (the )?(image|system)|writing (the )?image|copying rootfs|extracting|installation in progress|deploying)`, State: StateInstalling, Severity: "info", MinState: StateInstalling},
		{Name: "install_complete", Pattern: `(?i)(installation (completed|complete|succeeded)|install complete|successfully installed|finished installation|install: done)`, State: StateInstalled, Severity: "success", Once: true, MinState: StateBooting},
		{Name: "rebooting", Pattern: `(?i)(rebooting|reboot required|will reboot now|reboot:\s*restarting system|systemd-shutdown|powering off|power down)`, State: StateRebooting, Severity: "info", Once: true, MinState: StateInstalling},
		{Name: "registration_entry", Pattern: `(?i)(palette\s+e?xtended\s+kubernetes\s+edge\s+registration|menuentry\s+"[^"]*registration[^"]*")`, State: StateInstalled, Severity: "success", Once: true, MinState: StateRebooting},
		{Name: "disk_boot", Pattern: `(?i)(login: *$|reached target .*multi-user|welcome to kairos|^\s*palette\s+e?xtended\s+kubernetes\s+edge\s*$)`, State: StateDiskBoot, Severity: "info", Once: true, MinState: StateRebooting},
		{Name: "registration_ready", Pattern: `(?i)((ip\s*address|ip)\s*[:=]\s*\d{1,3}(\.\d{1,3}){3}.*(press\s+f2|\(f2\)|f2\s*(to\s*)?(configure|config))|(press\s+f2|\(f2\)\s*customize).*\d{1,3}(\.\d{1,3}){3})`, State: StateRegistrationReady, Severity: "success", Once: true, MinState: StateRebooting},
		{Name: "bmc_install_disk", Pattern: `bmcprovision: (install disk .* resolved to|installing to) /dev/`, Severity: "info", Once: true},
		{Name: "bmc_wipe_finished", Pattern: `bmcprovision: disk wipe finished`, Severity: "info", Once: true},
		{Name: "fail_bmcprovision", Pattern: `bmcprovision: ERROR`, Severity: "failure", Once: true},
		{Name: "fail_kernel_panic", Pattern: `(?i)kernel panic`, Severity: "failure", Once: true},
		{Name: "fail_dracut", Pattern: `(?i)(dracut-initqueue.*timeout|dracut.*(FATAL|failed to mount|failed to find root|could not find root)|failed to mount (the )?(root|sysroot)|mount: .* failed)`, Severity: "failure", Once: true},
		{Name: "fail_no_boot", Pattern: `(?i)(no bootable device|no boot device|boot failed|failed to boot)`, Severity: "failure", Once: true},
		{Name: "fail_immucore", Pattern: `(?i)(immucore.*(FATAL|FTL|failed to mount|failed to switch)|sysroot.*(not found|failed)|cannot mount.*sysroot|failed to mount.*sysroot)`, Severity: "failure", Once: true},
		{Name: "fail_emergency", Pattern: `(?i)(emergency mode|emergency\.target|entering emergency shell|dracut-emergency)`, Severity: "failure", Once: true},
	}}
	if err := m.Compile(); err != nil {
		panic(err)
	}
	return m
}

// ConsoleEvent is one marker match.
type ConsoleEvent struct {
	Time     time.Time `json:"time"`
	Host     string    `json:"host"`
	Marker   string    `json:"marker"`
	State    string    `json:"state,omitempty"`
	Severity string    `json:"severity"`
	Line     string    `json:"line"`
}

// ConsoleWatcher owns the SOL log file and the marker state machine.
type ConsoleWatcher struct {
	mu        sync.Mutex
	host      string
	markers   *MarkerSet
	redactor  *Redactor
	state     string
	seen      map[string]bool
	events    chan ConsoleEvent
	done      chan struct{}
	logFile   *os.File
	eventFile *os.File
	eventMu   sync.Mutex
	logPath   string
	logger    *slog.Logger
	lastLines []string
	failure   string
}

func NewConsoleWatcher(host string, markers *MarkerSet, redactor *Redactor, logDir string, logger *slog.Logger) (*ConsoleWatcher, error) {
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return nil, err
	}
	path := logDir + "/sol.log"
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	ef, err := os.OpenFile(logDir+"/events.jsonl", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &ConsoleWatcher{
		host:      host,
		markers:   markers,
		redactor:  redactor,
		state:     StatePending,
		seen:      map[string]bool{},
		events:    make(chan ConsoleEvent, 1024),
		done:      make(chan struct{}),
		logFile:   f,
		eventFile: ef,
		logPath:   path,
		logger:    logger,
	}, nil
}

func (w *ConsoleWatcher) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	close(w.done)
	_ = w.eventFile.Close()
	return w.logFile.Close()
}

func (w *ConsoleWatcher) Done() <-chan struct{} { return w.done }

func (w *ConsoleWatcher) writeEvents(events []ConsoleEvent) {
	if len(events) == 0 {
		return
	}
	w.eventMu.Lock()
	defer w.eventMu.Unlock()
	enc := json.NewEncoder(w.eventFile)
	for _, ev := range events {
		_ = enc.Encode(ev)
	}
}

func (w *ConsoleWatcher) LogPath() string { return w.logPath }

func (w *ConsoleWatcher) State() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.state
}

func (w *ConsoleWatcher) Failure() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.failure
}

func (w *ConsoleWatcher) Events() <-chan ConsoleEvent { return w.events }

// SetState advances the state. It never moves backwards, except to failed.
func (w *ConsoleWatcher) SetState(state string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.setStateLocked(state)
}

func (w *ConsoleWatcher) setStateLocked(state string) {
	if state == StateFailed || state == StateUnknown || state == StateSuccess || state == StateSuccessUnverified {
		w.state = state
		return
	}
	cur, curOK := stateRank[w.state]
	next, nextOK := stateRank[state]
	if !curOK || !nextOK || next > cur {
		w.state = state
	}
}

// HandleLine writes the line and applies the marker set.
func (w *ConsoleWatcher) HandleLine(line string) {
	line = sanitizeConsole(line)
	line = w.redactor.Redact(line)
	ts := time.Now().UTC()

	w.mu.Lock()
	// Drop exact duplicates that arrive after a SOL reconnect.
	dup := false
	for _, prev := range w.lastLines {
		if prev == line {
			dup = true
			break
		}
	}
	if !dup {
		w.lastLines = append(w.lastLines, line)
		if len(w.lastLines) > 5 {
			w.lastLines = w.lastLines[1:]
		}
		fmt.Fprintf(w.logFile, "%s %s\n", ts.Format(time.RFC3339Nano), line)
	}
	state := w.state
	var matched []Marker
	if !dup {
		matched = w.markers.Matches(line, state)
	}
	w.mu.Unlock()

	var toWrite []ConsoleEvent
	for _, mk := range matched {
		w.mu.Lock()
		if mk.Once && w.seen[mk.Name] {
			w.mu.Unlock()
			continue
		}
		w.seen[mk.Name] = true
		if mk.State != "" {
			w.setStateLocked(mk.State)
		}
		if mk.Severity == "failure" && w.failure == "" {
			w.failure = line
		}
		ev := ConsoleEvent{
			Time: ts, Host: w.host, Marker: mk.Name, State: mk.State,
			Severity: mk.Severity, Line: line,
		}
		cur := w.state
		w.mu.Unlock()

		w.logger.Debug("console marker", "marker", mk.Name, "severity", mk.Severity, "state", cur)
		toWrite = append(toWrite, ev)
		select {
		case w.events <- ev:
		default:
			w.logger.Warn("console event channel full; dropping event", "marker", mk.Name)
		}
	}
	w.writeEvents(toWrite)
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
var ctrlRE = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]`)

func sanitizeConsole(s string) string {
	s = strings.TrimRight(s, "\r\n")
	s = ansiRE.ReplaceAllString(s, "")
	s = ctrlRE.ReplaceAllString(s, "")
	return s
}

var (
	errSOLAuth   = errors.New("SOL authentication failed")
	errSOLActive = errors.New("another SOL session is already active")
)

// SOLSession streams the iDRAC serial console through ipmitool.
type SOLSession struct {
	Host     *Host
	Secret   *Secret
	Redactor *Redactor
	Logger   *slog.Logger
}

func (s *SOLSession) Run(ctx context.Context, onLine func(string)) error {
	if !s.Host.SOLEnabled {
		s.Logger.Info("SOL disabled for this host")
		return nil
	}
	if _, err := exec.LookPath("ipmitool"); err != nil {
		return errors.New("ipmitool not found in PATH; install ipmitool or run with --no-console")
	}
	defer s.deactivate()

	for {
		if ctx.Err() != nil {
			return nil
		}
		err := s.runOnce(ctx, onLine)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, errSOLAuth) || errors.Is(err, errSOLActive) {
			return err
		}
		if err != nil {
			s.Logger.Warn("SOL stream ended; reconnecting in 5s", "error", s.Redactor.Redact(err.Error()))
		}
		select {
		case <-time.After(5 * time.Second):
		case <-ctx.Done():
			return nil
		}
	}
}

func (s *SOLSession) runOnce(ctx context.Context, onLine func(string)) error {
	host := bmcHostFromEndpoint(s.Host.Endpoint())
	args := []string{
		"-I", "lanplus",
		"-H", host,
		"-p", strconv.Itoa(s.Host.IPMIPort),
		"-U", s.Secret.Username,
		"-N", "10", "-R", "3",
		"-E", "sol", "activate",
	}

	name := "ipmitool"
	cmdArgs := args
	if _, err := exec.LookPath("stdbuf"); err == nil {
		name = "stdbuf"
		cmdArgs = append([]string{"-oL", "-eL", "ipmitool"}, args...)
	}

	cmd := exec.CommandContext(ctx, name, cmdArgs...)
	cmd.Env = envWithPassword(s.Secret.Password)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start ipmitool: %w", err)
	}

	var stderrMu sync.Mutex
	var stderrLines []string
	var stderrWG sync.WaitGroup
	stderrWG.Add(1)
	go func() {
		defer stderrWG.Done()
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			stderrMu.Lock()
			if len(stderrLines) < 50 {
				stderrLines = append(stderrLines, line)
			}
			stderrMu.Unlock()
			s.Logger.Debug("ipmitool", "line", s.Redactor.Redact(line))
		}
	}()

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		onLine(sc.Text())
	}
	scanErr := sc.Err()
	waitErr := cmd.Wait()
	stderrWG.Wait()

	stderrMu.Lock()
	allErr := strings.Join(stderrLines, "\n")
	stderrMu.Unlock()

	switch {
	case strings.Contains(strings.ToLower(allErr), "unauthorized name"),
		strings.Contains(strings.ToLower(allErr), "invalid user name"),
		strings.Contains(strings.ToLower(allErr), "rakp 2 message indicates an error"),
		strings.Contains(strings.ToLower(allErr), "insufficient privilege"),
		strings.Contains(strings.ToLower(allErr), "privilege level"),
		strings.Contains(strings.ToLower(allErr), "password"):
		return fmt.Errorf("%w: %s", errSOLAuth, s.Redactor.Redact(lastNonEmpty(stderrLines)))
	case strings.Contains(strings.ToLower(allErr), "session already active"),
		strings.Contains(strings.ToLower(allErr), "already active"):
		return fmt.Errorf("%w: %s", errSOLActive, s.Redactor.Redact(lastNonEmpty(stderrLines)))
	}

	if scanErr != nil && ctx.Err() == nil {
		return fmt.Errorf("read SOL: %w", scanErr)
	}
	if waitErr != nil && ctx.Err() == nil {
		return fmt.Errorf("ipmitool exited: %w (%s)", waitErr, s.Redactor.Redact(lastNonEmpty(stderrLines)))
	}
	return nil
}

func (s *SOLSession) deactivate() {
	host := bmcHostFromEndpoint(s.Host.Endpoint())
	args := []string{
		"-I", "lanplus",
		"-H", host,
		"-p", strconv.Itoa(s.Host.IPMIPort),
		"-U", s.Secret.Username,
		"-N", "5", "-R", "1",
		"-E", "sol", "deactivate",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ipmitool", args...)
	cmd.Env = envWithPassword(s.Secret.Password)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	_ = cmd.Run()
}

func envWithPassword(password string) []string {
	out := make([]string, 0, len(os.Environ())+1)
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "IPMI_PASSWORD=") {
			continue
		}
		out = append(out, e)
	}
	return append(out, "IPMI_PASSWORD="+password)
}

func bmcHostFromEndpoint(endpoint string) string {
	// endpoint is https://host:port or https://[v6]:port
	if i := strings.Index(endpoint, "://"); i >= 0 {
		rest := endpoint[i+3:]
		if j := strings.LastIndex(rest, ":"); j >= 0 {
			rest = rest[:j]
		}
		return strings.ReplaceAll(strings.Trim(rest, "[]"), "%25", "%")
	}
	return endpoint
}

func lastNonEmpty(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return lines[i]
		}
	}
	return ""
}
