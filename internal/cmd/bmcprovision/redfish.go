package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/stmcginnis/gofish"
	"github.com/stmcginnis/gofish/schemas"
)

type RedfishClient struct {
	API          *gofish.APIClient
	System       *schemas.ComputerSystem
	Manager      *schemas.Manager
	VirtualMedia *schemas.VirtualMedia
	OriginalBoot schemas.Boot
	IsHPE        bool
	HPEBootNext  bool
	Logger       *slog.Logger
	Redactor     *Redactor
}

type PreflightResult struct {
	SystemID             string   `json:"system_id"`
	Serial               string   `json:"serial"`
	Model                string   `json:"model"`
	Manufacturer         string   `json:"manufacturer"`
	PowerState           string   `json:"power_state"`
	BootOverrideEnabled  string   `json:"boot_override_enabled"`
	BootOverrideTarget   string   `json:"boot_override_target"`
	BootOverrideMode     string   `json:"boot_override_mode"`
	ManagerID            string   `json:"manager_id"`
	VirtualMediaID       string   `json:"virtual_media_id"`
	VirtualMediaInserted bool     `json:"virtual_media_inserted"`
	VirtualMediaImage    string   `json:"virtual_media_image"`
	SupportsInsert       bool     `json:"supports_insert"`
	SupportsEject        bool     `json:"supports_eject"`
	Warnings             []string `json:"warnings,omitempty"`
}

func ConnectRedfish(ctx context.Context, host *Host, secret *Secret, cfg *Config, logger *slog.Logger, redactor *Redactor) (*RedfishClient, error) {
	tlsCfg, err := buildTLSConfig(host, secret, cfg)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSClientConfig:       tlsCfg,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ForceAttemptHTTP2:     false,
	}
	httpClient := &http.Client{Transport: transport, Timeout: 60 * time.Second}

	api, err := gofish.ConnectContext(ctx, gofish.ClientConfig{
		Endpoint:              host.Endpoint(),
		Username:              secret.Username,
		Password:              secret.Password,
		HTTPClient:            httpClient,
		NoModifyTransport:     true,
		MaxConcurrentRequests: 1,
	})
	if err != nil {
		return nil, fmt.Errorf("Redfish login to %s: %w", host.Endpoint(), errors.New(redactor.Redact(err.Error())))
	}

	rc := &RedfishClient{API: api, Logger: logger, Redactor: redactor}
	if err := rc.discover(ctx); err != nil {
		api.Logout()
		return nil, err
	}
	rc.OriginalBoot = rc.System.Boot
	return rc, nil
}

func (r *RedfishClient) discover(ctx context.Context) error {
	systems, err := r.API.Service.Systems()
	if err != nil {
		return fmt.Errorf("list systems: %w", err)
	}
	if len(systems) == 0 {
		return errors.New("BMC exposes no ComputerSystem resources")
	}
	r.System = systems[0]
	if len(systems) > 1 {
		r.Logger.Warn("BMC exposes multiple systems; using the first", "system", r.System.ID)
	}

	managers, err := r.API.Service.Managers()
	if err == nil && len(managers) > 0 {
		r.Manager = managers[0]
	}

	mfr := strings.ToLower(r.System.Manufacturer)
	mgrModel := ""
	if r.Manager != nil {
		mgrModel = strings.ToLower(r.Manager.Model)
	}
	r.IsHPE = strings.Contains(mfr, "hpe") || strings.Contains(mfr, "hewlett") || strings.Contains(mgrModel, "ilo")

	vms := r.virtualMedia(ctx)
	r.VirtualMedia = pickCDVirtualMedia(vms)
	if r.VirtualMedia == nil {
		return errors.New("BMC exposes no usable virtual media device")
	}
	return nil
}

func (r *RedfishClient) virtualMedia(ctx context.Context) []*schemas.VirtualMedia {
	var out []*schemas.VirtualMedia
	if r.Manager != nil {
		if vms, err := r.Manager.VirtualMedia(); err == nil {
			out = append(out, vms...)
		}
	}
	if len(out) == 0 {
		if vms, err := r.System.VirtualMedia(); err == nil {
			out = append(out, vms...)
		}
	}
	return out
}

func pickCDVirtualMedia(vms []*schemas.VirtualMedia) *schemas.VirtualMedia {
	for _, vm := range vms {
		for _, t := range vm.MediaTypes {
			if t == schemas.CDVirtualMediaType || t == schemas.DVDVirtualMediaType {
				return vm
			}
		}
		if vm.MediaType == schemas.CDVirtualMediaType || vm.MediaType == schemas.DVDVirtualMediaType {
			return vm
		}
		if strings.Contains(strings.ToLower(vm.ID), "cd") {
			return vm
		}
	}
	if len(vms) > 0 {
		return vms[0]
	}
	return nil
}

func (r *RedfishClient) Preflight(host *Host) (*PreflightResult, error) {
	p := &PreflightResult{
		SystemID:            r.System.ID,
		Serial:              strings.TrimSpace(r.System.SerialNumber),
		Model:               r.System.Model,
		Manufacturer:        r.System.Manufacturer,
		PowerState:          string(r.System.PowerState),
		BootOverrideEnabled: string(r.System.Boot.BootSourceOverrideEnabled),
		BootOverrideTarget:  string(r.System.Boot.BootSourceOverrideTarget),
		BootOverrideMode:    string(r.System.Boot.BootSourceOverrideMode),
	}
	if r.Manager != nil {
		p.ManagerID = r.Manager.ID
	}
	if r.VirtualMedia != nil {
		p.VirtualMediaID = r.VirtualMedia.ID
		p.SupportsInsert = r.VirtualMedia.SupportsMediaInsert
		p.SupportsEject = r.VirtualMedia.SupportsMediaEject
		p.VirtualMediaImage = r.Redactor.Redact(r.VirtualMedia.Image)
		if r.VirtualMedia.Inserted != nil {
			p.VirtualMediaInserted = *r.VirtualMedia.Inserted
		}
	}

	if host.Serial != "" && !strings.EqualFold(strings.TrimSpace(host.Serial), p.Serial) {
		return p, fmt.Errorf("serial mismatch: CSV has %q, BMC reports %q; refusing to provision the wrong server", host.Serial, p.Serial)
	}
	if host.Model != "" && !strings.Contains(strings.ToLower(p.Model), strings.ToLower(host.Model)) {
		return p, fmt.Errorf("model mismatch: CSV has %q, BMC reports %q", host.Model, p.Model)
	}
	if r.VirtualMedia == nil {
		return p, errors.New("no virtual media device")
	}
	if !p.SupportsInsert {
		p.Warnings = append(p.Warnings, "BMC does not advertise VirtualMedia.InsertMedia; the tool will try the PATCH fallback")
	}
	if p.VirtualMediaInserted {
		p.Warnings = append(p.Warnings, fmt.Sprintf("virtual media %s already has %q inserted; it will be ejected first", p.VirtualMediaID, p.VirtualMediaImage))
	}
	return p, nil
}

func (r *RedfishClient) InsertMedia(ctx context.Context, isoURL string) error {
	if r.VirtualMedia == nil {
		return errors.New("no virtual media device")
	}
	if r.VirtualMedia.Inserted != nil && *r.VirtualMedia.Inserted {
		if err := r.EjectMedia(ctx); err != nil {
			return fmt.Errorf("eject existing media: %w", err)
		}
	}

	inserted := true
	writeProtected := true
	proto := schemas.HTTPSTransferProtocolType
	if strings.HasPrefix(strings.ToLower(isoURL), "http://") {
		proto = schemas.HTTPTransferProtocolType
	}
	params := &schemas.VirtualMediaInsertMediaParameters{
		Image:                isoURL,
		Inserted:             &inserted,
		WriteProtected:       &writeProtected,
		TransferProtocolType: &proto,
	}
	if _, err := r.VirtualMedia.InsertMedia(params); err != nil {
		// Some BMCs reject optional fields or report an error after a successful
		// insert. Check the media state before giving up, then retry minimally.
		if mediaLooksInserted(r.virtualMedia(ctx), r.VirtualMedia.ID) {
			return r.waitMedia(ctx, true, 2*time.Minute)
		}
		firstErr := r.Redactor.Redact(err.Error())
		minimal := &schemas.VirtualMediaInsertMediaParameters{Image: isoURL}
		if _, err2 := r.VirtualMedia.InsertMedia(minimal); err2 != nil {
			if strings.Contains(strings.ToLower(err2.Error()), "already") || mediaLooksInserted(r.virtualMedia(ctx), r.VirtualMedia.ID) {
				return r.waitMedia(ctx, true, 2*time.Minute)
			}
			return fmt.Errorf("insert virtual media: %s; minimal retry: %s", firstErr, r.Redactor.Redact(err2.Error()))
		}
	}
	return r.waitMedia(ctx, true, 2*time.Minute)
}

func (r *RedfishClient) EjectMedia(ctx context.Context) error {
	if r.VirtualMedia == nil {
		return nil
	}
	if _, err := r.VirtualMedia.EjectMedia(); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not inserted") ||
			strings.Contains(strings.ToLower(err.Error()), "no media") {
			return nil
		}
		return fmt.Errorf("eject virtual media: %w", errors.New(r.Redactor.Redact(err.Error())))
	}
	return r.waitMedia(ctx, false, 1*time.Minute)
}

func (r *RedfishClient) waitMedia(ctx context.Context, wantInserted bool, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		vms := r.virtualMedia(ctx)
		vm := findVMByID(vms, r.VirtualMedia.ID)
		if vm != nil {
			r.VirtualMedia = vm
			if vm.Inserted != nil && *vm.Inserted == wantInserted {
				if !wantInserted || vm.ConnectedVia == "" || vm.ConnectedVia == schemas.URIConnectedVia || vm.ConnectedVia == schemas.AppletConnectedVia {
					return nil
				}
			}
			if vm.Inserted == nil && wantInserted && vm.Image != "" {
				return nil
			}
		}
		if time.Now().After(deadline) {
			if wantInserted {
				return fmt.Errorf("virtual media did not report Inserted=true within %s", timeout)
			}
			return fmt.Errorf("virtual media did not report Inserted=false within %s", timeout)
		}
		select {
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func mediaLooksInserted(vms []*schemas.VirtualMedia, id string) bool {
	vm := findVMByID(vms, id)
	return vm != nil && vm.Inserted != nil && *vm.Inserted
}

func findVMByID(vms []*schemas.VirtualMedia, id string) *schemas.VirtualMedia {
	for _, vm := range vms {
		if vm.ID == id {
			return vm
		}
	}
	return nil
}

func (r *RedfishClient) SetOneTimeCDBoot(bootMode string) error {
	enabled := schemas.OnceBootSourceOverrideEnabled
	target := schemas.CdBootSource
	mode := schemas.UEFIBootSourceOverrideMode
	if strings.EqualFold(bootMode, "legacy") {
		mode = schemas.LegacyBootSourceOverrideMode
	}
	boot := schemas.Boot{
		BootSourceOverrideEnabled: enabled,
		BootSourceOverrideTarget:  target,
		BootSourceOverrideMode:    mode,
	}
	if err := r.System.SetBoot(&boot); err != nil {
		firstErr := r.Redactor.Redact(err.Error())
		// Some firmware rejects BootSourceOverrideMode. Retry without it.
		boot.BootSourceOverrideMode = ""
		if err2 := r.System.SetBoot(&boot); err2 != nil {
			return fmt.Errorf("set one-time CD boot: %s; retry without mode: %s", firstErr, r.Redactor.Redact(err2.Error()))
		}
	}
	return nil
}

// SetHPEBootOnNextReset toggles iLO's OEM virtual-media one-time boot flag.
// HPE allows this with VirtualMediaPriv, unlike the ComputerSystem Boot override.
func (r *RedfishClient) SetHPEBootOnNextReset(enabled bool) error {
	if r.VirtualMedia == nil || r.VirtualMedia.ODataID == "" {
		return errors.New("no virtual media device")
	}
	payload := map[string]any{
		"Oem": map[string]any{
			"Hpe": map[string]any{
				"BootOnNextServerReset": enabled,
			},
		},
	}
	if _, err := r.API.Patch(r.VirtualMedia.ODataID, payload); err != nil {
		msg := r.Redactor.Redact(err.Error())
		if !enabled {
			// If the media is already gone, iLO has cleared the one-time flag too.
			vms := r.virtualMedia(context.Background())
			if vm := findVMByID(vms, r.VirtualMedia.ID); vm != nil && (vm.Inserted == nil || !*vm.Inserted) {
				r.HPEBootNext = false
				return nil
			}
		}
		return fmt.Errorf("set HPE BootOnNextServerReset=%v: %s", enabled, msg)
	}
	r.HPEBootNext = enabled
	return nil
}

func (r *RedfishClient) RestoreBoot() error {
	enabled := r.OriginalBoot.BootSourceOverrideEnabled
	target := r.OriginalBoot.BootSourceOverrideTarget
	mode := r.OriginalBoot.BootSourceOverrideMode
	if enabled == "" {
		enabled = schemas.DisabledBootSourceOverrideEnabled
	}
	if target == "" {
		target = schemas.NoneBootSource
	}
	attempts := []schemas.Boot{
		{
			BootSourceOverrideEnabled: enabled,
			BootSourceOverrideTarget:  target,
			BootSourceOverrideMode:    mode,
		},
		{
			BootSourceOverrideEnabled: enabled,
			BootSourceOverrideTarget:  target,
		},
	}
	if enabled == schemas.DisabledBootSourceOverrideEnabled {
		attempts = append(attempts, schemas.Boot{BootSourceOverrideEnabled: enabled})
	}
	var lastErr error
	for _, boot := range attempts {
		if err := r.System.SetBoot(&boot); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return fmt.Errorf("restore boot override: %w", errors.New(r.Redactor.Redact(lastErr.Error())))
}

func (r *RedfishClient) PowerState(ctx context.Context) (string, error) {
	sys, err := schemas.GetComputerSystem(r.API, r.System.ODataID)
	if err != nil {
		return "", fmt.Errorf("refresh system: %w", err)
	}
	r.System = sys
	return string(sys.PowerState), nil
}

func (r *RedfishClient) PowerOn(ctx context.Context) error {
	return r.reset(ctx, schemas.OnResetType)
}

func (r *RedfishClient) ForceRestart(ctx context.Context) error {
	return r.reset(ctx, schemas.ForceRestartResetType)
}

func (r *RedfishClient) reset(ctx context.Context, rt schemas.ResetType) error {
	if _, err := r.System.Reset(rt); err != nil {
		return fmt.Errorf("reset %s: %w", rt, errors.New(r.Redactor.Redact(err.Error())))
	}
	return nil
}

func (r *RedfishClient) WaitPowerState(ctx context.Context, want string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		state, err := r.PowerState(ctx)
		if err == nil && state == want {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("power state did not become %s within %s (last: %s)", want, timeout, state)
		}
		select {
		case <-time.After(5 * time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

type logDump struct {
	System  string              `json:"system,omitempty"`
	Manager string              `json:"manager,omitempty"`
	Entries []*schemas.LogEntry `json:"entries"`
	Error   string              `json:"error,omitempty"`
}

// DumpLogs saves the system SEL and manager Lifecycle log entries.
func (r *RedfishClient) DumpLogs(path string) error {
	dump := logDump{System: r.System.ID}
	if r.Manager != nil {
		dump.Manager = r.Manager.ID
	}
	var all []*schemas.LogEntry
	collect := func(services []*schemas.LogService) {
		for _, ls := range services {
			entries, err := ls.Entries()
			if err != nil {
				dump.Error = strings.TrimSpace(dump.Error + " " + err.Error())
				continue
			}
			if len(entries) > 200 {
				entries = entries[len(entries)-200:]
			}
			all = append(all, entries...)
		}
	}
	if services, err := r.System.LogServices(); err == nil {
		collect(services)
	}
	if r.Manager != nil {
		if services, err := r.Manager.LogServices(); err == nil {
			collect(services)
		}
	}
	dump.Entries = all
	b, err := json.MarshalIndent(dump, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func (r *RedfishClient) Logout() {
	if r.API != nil {
		r.API.Logout()
	}
}

func buildTLSConfig(host *Host, secret *Secret, cfg *Config) (*tls.Config, error) {
	pinRaw := firstNonEmpty(secret.TLSSHA256, host.BMCTLS256, cfg.TLSFingerprint)
	insecure := cfg.Insecure
	if secret.Insecure != nil {
		insecure = *secret.Insecure
	}

	if pinRaw != "" {
		pin, err := normalizeFingerprint(pinRaw)
		if err != nil {
			return nil, err
		}
		return &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: true, // hostname verification is replaced by the pin
			VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if len(rawCerts) == 0 {
					return errors.New("BMC presented no certificate")
				}
				got := sha256.Sum256(rawCerts[0])
				if !equalBytes(got[:], pin) {
					return fmt.Errorf("BMC certificate fingerprint mismatch: got %s, want %s",
						hex.EncodeToString(got[:]), hex.EncodeToString(pin))
				}
				return nil
			},
		}, nil
	}
	if insecure {
		return &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}, nil
	}

	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	if cfg.CABundle != "" {
		pem, err := os.ReadFile(cfg.CABundle)
		if err != nil {
			return nil, fmt.Errorf("read CA bundle: %w", err)
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("CA bundle %s contains no PEM certificates", cfg.CABundle)
		}
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, nil
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := range a {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
