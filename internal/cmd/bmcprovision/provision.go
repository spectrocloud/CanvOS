package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	StatusPending           = "pending"
	StatusRunning           = "running"
	StatusSuccess           = "success"
	StatusSuccessUnverified = "success_unverified"
	StatusFailed            = "failed"
	StatusUnknown           = "unknown"
	StatusSkipped           = "skipped"
	StatusPreflightOK       = "preflight_ok"
)

// HostResult is the outcome for one CSV row.
type HostResult struct {
	Hostname  string           `json:"hostname"`
	Serial    string           `json:"serial,omitempty"`
	BMC       string           `json:"bmc"`
	Status    string           `json:"status"`
	State     string           `json:"state"`
	Verified  bool             `json:"verified"`
	Started   time.Time        `json:"started_at"`
	Completed time.Time        `json:"completed_at"`
	Error     string           `json:"error,omitempty"`
	LogDir    string           `json:"log_dir"`
	ISO       string           `json:"iso,omitempty"`
	WipeDisks *bool            `json:"wipe_disks,omitempty"`
	OSDisk    string           `json:"install_disk,omitempty"`
	Preflight *PreflightResult `json:"preflight,omitempty"`
}

func (r *HostResult) Duration() time.Duration {
	if r.Started.IsZero() || r.Completed.IsZero() {
		return 0
	}
	return r.Completed.Sub(r.Started)
}

// RunBatch executes hosts with a bounded worker pool.
func RunBatch(ctx context.Context, cfg *Config, hosts []*Host, secrets map[string]*Secret, markers *MarkerSet, logger *slog.Logger, redactor *Redactor) ([]*HostResult, string, error) {
	runDir, err := createRunDir(cfg.LogDir)
	if err != nil {
		return nil, "", err
	}
	runID := filepath.Base(runDir)

	writer, err := NewResultWriter(cfg.ResultsPath, runDir)
	if err != nil {
		return nil, "", err
	}
	defer writer.Close()

	manifest := struct {
		RunID   string   `json:"run_id"`
		Started string   `json:"started_at"`
		CSV     string   `json:"csv"`
		ISOURI  string   `json:"iso_url,omitempty"`
		DryRun  bool     `json:"dry_run"`
		Hosts   []string `json:"hosts"`
	}{
		RunID: runID, Started: time.Now().UTC().Format(time.RFC3339),
		CSV: cfg.CSVPath, ISOURI: redactor.Redact(cfg.ISOURI), DryRun: cfg.DryRun,
	}
	for _, h := range hosts {
		manifest.Hosts = append(manifest.Hosts, h.Hostname)
	}
	if b, err := json.MarshalIndent(manifest, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(runDir, "run.json"), b, 0o600)
	}

	sem := make(chan struct{}, cfg.Concurrency)
	var wg sync.WaitGroup
	results := make([]*HostResult, 0, len(hosts))
	var mu sync.Mutex

	for _, h := range hosts {
		if h.Skip {
			res := skippedResult(h, runDir)
			mu.Lock()
			results = append(results, res)
			mu.Unlock()
			if err := writer.Write(res); err != nil {
				logger.Error("write result", "host", h.Hostname, "error", err)
			}
			continue
		}
		wg.Add(1)
		go func(h *Host) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				res := failedResult(h, runDir, StatePending, ctx.Err())
				mu.Lock()
				results = append(results, res)
				mu.Unlock()
				_ = writer.Write(res)
				return
			}
			defer func() { <-sem }()
			res := runHost(ctx, cfg, runDir, h, secrets, markers, logger, redactor)
			mu.Lock()
			results = append(results, res)
			mu.Unlock()
			if err := writer.Write(res); err != nil {
				logger.Error("write result", "host", h.Hostname, "error", err)
			}
		}(h)
	}
	wg.Wait()

	sort.SliceStable(results, func(i, j int) bool {
		return results[i].Hostname < results[j].Hostname
	})
	return results, runDir, nil
}

func skippedResult(h *Host, runDir string) *HostResult {
	now := time.Now().UTC()
	return &HostResult{
		Hostname: h.Hostname, Serial: h.Serial, BMC: h.Endpoint(),
		Status: StatusSkipped, State: StateSkipped, Started: now, Completed: now,
		LogDir: filepath.Join(runDir, safeName(h.Hostname)),
	}
}

func failedResult(h *Host, runDir, state string, err error) *HostResult {
	now := time.Now().UTC()
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return &HostResult{
		Hostname: h.Hostname, Serial: h.Serial, BMC: h.Endpoint(),
		Status: StatusFailed, State: state, Started: now, Completed: now,
		Error: msg, LogDir: filepath.Join(runDir, safeName(h.Hostname)),
	}
}

func runHost(ctx context.Context, cfg *Config, runDir string, h *Host, secrets map[string]*Secret, markers *MarkerSet, globalLogger *slog.Logger, redactor *Redactor) *HostResult {
	hostDir := filepath.Join(runDir, safeName(h.Hostname))
	if err := os.MkdirAll(hostDir, 0o700); err != nil {
		return failedResult(h, runDir, StatePending, err)
	}
	logger := globalLogger.With("host", h.Hostname)
	res := &HostResult{
		Hostname: h.Hostname, Serial: h.Serial, BMC: h.Endpoint(),
		Status: StatusRunning, State: StatePending,
		Started: time.Now().UTC(), LogDir: hostDir,
	}
	hostCtx, cancel := context.WithTimeout(ctx, h.Timeout)
	defer cancel()

	var rc *RedfishClient
	finish := func(status, state string, verified bool, err error) *HostResult {
		res.Status = status
		res.State = state
		res.Verified = verified
		res.Completed = time.Now().UTC()
		if err != nil {
			res.Error = redactor.Redact(err.Error())
		}
		writeHostReport(hostDir, res)
		if status == StatusFailed && rc != nil {
			if logErr := rc.DumpLogs(filepath.Join(hostDir, "redfish-logs.json")); logErr != nil {
				logger.Warn("dump Redfish logs", "error", redactor.Redact(logErr.Error()))
			}
		}
		return res
	}

	sec, ok := secrets[h.CredentialRef]
	if !ok {
		return finish(StatusFailed, StatePending, false,
			fmt.Errorf("credential_ref %q not found (available: %s)", h.CredentialRef, strings.Join(sortedKeys(secrets), ", ")))
	}
	redactor.Add(sec.Password)

	logger.Info("connecting", "bmc", h.Endpoint(), "serial", h.Serial)
	rc, err := ConnectRedfish(hostCtx, h, sec, cfg, logger, redactor)
	if err != nil {
		return finish(StatusFailed, StateConnecting, false, err)
	}
	defer rc.Logout()

	pre, err := rc.Preflight(h)
	res.Preflight = pre
	if pre != nil {
		for _, w := range pre.Warnings {
			logger.Warn("preflight", "warning", redactor.Redact(w))
		}
		writeJSON(filepath.Join(hostDir, "preflight.json"), pre)
	}
	if err != nil {
		return finish(StatusFailed, StatePreflight, false, err)
	}
	logger.Info("preflight ok", "serial", pre.Serial, "model", pre.Model, "power", pre.PowerState, "media", pre.VirtualMediaID)

	if cfg.isoPrep != nil {
		wipe := h.WipeDisks
		res.WipeDisks = &wipe
		res.OSDisk = firstNonEmpty(h.InstallDisk, "auto")
		if rendered, err := cfg.isoPrep.Render(h); err == nil {
			_ = os.WriteFile(filepath.Join(hostDir, "install-config.yaml"), rendered, 0o600)
		}
	}

	if cfg.DryRun && !cfg.TestMedia {
		return finish(StatusPreflightOK, StatePreflight, false, nil)
	}

	iso := firstNonEmpty(h.ISOURI, cfg.ISOURI)
	if cfg.isoPrep != nil {
		logger.Info("building per-host ISO", "wipe_disks", h.WipeDisks, "install_disk", firstNonEmpty(h.InstallDisk, "auto"))
		path, url, err := cfg.isoPrep.Build(hostCtx, h, filepath.Base(runDir), hostDir)
		if err != nil {
			return finish(StatusFailed, StatePreflight, false, err)
		}
		defer func() {
			if err := cfg.isoPrep.Remove(path); err != nil {
				logger.Warn("remove per-host ISO", "path", path, "error", err)
			}
		}()
		iso = url
		res.ISO = url
		logger.Info("per-host ISO ready", "image", url)
	}
	if iso == "" {
		return finish(StatusFailed, StatePreflight, false, errors.New("no ISO URL provided (--iso or iso_url column)"))
	}
	if !strings.HasPrefix(strings.ToLower(iso), "http://") && !strings.HasPrefix(strings.ToLower(iso), "https://") {
		return finish(StatusFailed, StatePreflight, false, fmt.Errorf("ISO URL must use http or https: %s", redactor.Redact(iso)))
	}

	if cfg.TestMedia {
		// Boot override was never changed, so do not restore it here.
		if err := rc.InsertMedia(hostCtx, iso); err != nil {
			_ = rc.EjectMedia(context.Background())
			return finish(StatusFailed, StateMediaInserted, false, err)
		}
		logger.Info("virtual media reachable; ejecting", "image", redactor.Redact(iso))
		if err := rc.EjectMedia(hostCtx); err != nil {
			return finish(StatusFailed, StateMediaInserted, false, err)
		}
		return finish(StatusPreflightOK, StateMediaInserted, false, nil)
	}

	if err := rc.InsertMedia(hostCtx, iso); err != nil {
		_ = rc.EjectMedia(context.Background())
		return finish(StatusFailed, StateMediaInserted, false, err)
	}
	res.State = StateMediaInserted
	logger.Info("virtual media inserted", "image", redactor.Redact(iso))

	var bootErr error
	if rc.IsHPE {
		if err := rc.SetHPEBootOnNextReset(true); err == nil {
			logger.Info("HPE virtual media boot-on-next-reset enabled")
		} else {
			logger.Warn("HPE boot-on-next-reset failed; trying Redfish boot override", "error", redactor.Redact(err.Error()))
			bootErr = rc.SetOneTimeCDBoot(h.BootMode)
		}
	} else {
		bootErr = rc.SetOneTimeCDBoot(h.BootMode)
	}
	if bootErr != nil {
		_ = cleanupAfterHost(rc, hostDir)
		return finish(StatusFailed, StateBootOverrideSet, false, bootErr)
	}
	res.State = StateBootOverrideSet
	if rc.HPEBootNext {
		logger.Info("virtual media set as the next boot source")
	} else {
		logger.Info("one-time CD boot set", "mode", h.BootMode)
	}

	// Start SOL before reset so POST, GRUB, and the installer are captured.
	var watcher *ConsoleWatcher
	var solDone chan error
	stopSOL := func() {}
	if !cfg.NoConsole && h.SOLEnabled {
		w, err := NewConsoleWatcher(h.Hostname, markers, redactor, hostDir, logger)
		if err != nil {
			logger.Warn("console capture disabled", "error", redactor.Redact(err.Error()))
		} else {
			watcher = w
			solCtx, cancel := context.WithCancel(hostCtx)
			solDone = make(chan error, 1)
			sess := newConsoleSession(cfg, h, sec, redactor, logger)
			go func() { solDone <- sess.Run(solCtx, watcher.HandleLine) }()
			go drainConsoleEvents(watcher, logger)
			stopSOL = func() {
				cancel()
				select {
				case err := <-solDone:
					if err != nil {
						logger.Warn("console stream stopped", "error", redactor.Redact(err.Error()))
					}
				case <-time.After(5 * time.Second):
					logger.Warn("console stream did not stop within 5s")
				}
			}
			defer func() {
				stopSOL()
				_ = watcher.Close()
			}()
		}
	} else {
		logger.Info("console capture disabled")
	}

	power, _ := rc.PowerState(hostCtx)
	if power == string(schemasOffPowerState) {
		logger.Info("powering on host")
		if err := rc.PowerOn(hostCtx); err != nil {
			_ = cleanupAfterHost(rc, hostDir)
			return finish(StatusFailed, StateBootOverrideSet, false, err)
		}
	} else {
		logger.Info("forcing restart", "from", power)
		if err := rc.ForceRestart(hostCtx); err != nil {
			_ = cleanupAfterHost(rc, hostDir)
			return finish(StatusFailed, StateBootOverrideSet, false, err)
		}
	}

	state, verified, waitErr := waitForInstall(hostCtx, watcher, rc)
	if waitErr != nil {
		cleanupErr := cleanupAfterHost(rc, hostDir)
		return finish(StatusFailed, state, verified, joinErrors(waitErr, cleanupErr))
	}
	if verified {
		cleanupErr := cleanupAfterHost(rc, hostDir)
		return finish(StatusSuccess, StateRegistrationReady, true, cleanupErr)
	}

	// Installed. Detach media, restore boot, and get the host back onto disk.
	cleanupErr := cleanupAfterHost(rc, hostDir)
	if cleanupErr != nil {
		logger.Warn("cleanup", "error", cleanupErr)
	}
	if power, _ := rc.PowerState(context.Background()); power == schemasOffPowerState {
		if err := rc.PowerOn(context.Background()); err != nil {
			return finish(StatusFailed, state, false, joinErrors(errors.New("install appeared complete but host could not be powered on to disk"), cleanupErr))
		}
	}

	if !cfg.RequireRegistration {
		return finish(StatusSuccessUnverified, StateInstalled, false, cleanupErr)
	}

	regCtx, regCancel := context.WithTimeout(hostCtx, 20*time.Minute)
	defer regCancel()
	regErr := waitForRegistration(regCtx, watcher, logger)
	if regErr != nil {
		return finish(StatusFailed, watcherState(watcher), false, joinErrors(errors.New("install completed but registration mode was not observed"), regErr, cleanupErr))
	}
	return finish(StatusSuccess, StateRegistrationReady, true, cleanupErr)
}

const schemasOffPowerState = "Off"

func waitForInstall(ctx context.Context, watcher *ConsoleWatcher, rc *RedfishClient) (string, bool, error) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	var offSince time.Time
	lastState := StateBooting

	for {
		if watcher != nil {
			lastState = watcher.State()
			if f := watcher.Failure(); f != "" {
				return lastState, false, fmt.Errorf("console failure marker: %s", f)
			}
			switch lastState {
			case StateRegistrationReady:
				return lastState, true, nil
			case StateInstalled:
				return lastState, false, nil
			}
		}

		power, err := rc.PowerState(ctx)
		if err == nil {
			if power == schemasOffPowerState {
				if offSince.IsZero() {
					offSince = time.Now()
				}
				if watcher != nil && watcher.State() == StateInstalled {
					return StateInstalled, false, nil
				}
				if time.Since(offSince) > 2*time.Minute {
					return lastState, false, errors.New("host powered off before the installer reported completion")
				}
			} else {
				offSince = time.Time{}
			}
		}

		select {
		case <-ctx.Done():
			return lastState, false, fmt.Errorf("timed out in state %s: %w", lastState, ctx.Err())
		case <-ticker.C:
		}
	}
}

func waitForRegistration(ctx context.Context, watcher *ConsoleWatcher, logger *slog.Logger) error {
	if watcher == nil {
		return errors.New("console capture was unavailable; cannot verify registration mode")
	}
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		if f := watcher.Failure(); f != "" {
			return fmt.Errorf("console failure marker: %s", f)
		}
		if watcher.State() == StateRegistrationReady {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for registration mode: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func cleanupAfterHost(rc *RedfishClient, hostDir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	var errs []error
	hpeBoot := rc.HPEBootNext
	if hpeBoot {
		if err := rc.SetHPEBootOnNextReset(false); err != nil {
			errs = append(errs, err)
		}
	}
	if err := rc.EjectMedia(ctx); err != nil {
		errs = append(errs, err)
	}
	if !hpeBoot {
		if err := rc.RestoreBoot(); err != nil {
			errs = append(errs, err)
		}
	}
	return joinErrors(errs...)
}

func watcherState(w *ConsoleWatcher) string {
	if w == nil {
		return StateUnknown
	}
	return w.State()
}

func joinErrors(errs ...error) error {
	var parts []string
	for _, err := range errs {
		if err != nil && strings.TrimSpace(err.Error()) != "" {
			parts = append(parts, err.Error())
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return errors.New(strings.Join(parts, "; "))
}

func drainConsoleEvents(w *ConsoleWatcher, logger *slog.Logger) {
	for {
		select {
		case ev := <-w.Events():
			logger.Info("console event", "marker", ev.Marker, "severity", ev.Severity, "state", ev.State, "line", ev.Line)
		case <-w.Done():
			return
		}
	}
}

func writeHostReport(dir string, res *HostResult) {
	writeJSON(filepath.Join(dir, "report.json"), res)
}

func writeJSON(path string, v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, b, 0o600)
}

func safeName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}
