package main

import (
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the run-wide configuration. Per-host values come from the CSV.
type Config struct {
	CSVPath             string
	SecretsPath         string
	ISOURI              string
	CABundle            string
	Insecure            bool
	TLSFingerprint      string
	Concurrency         int
	Timeout             time.Duration
	LogDir              string
	ResultsPath         string
	MarkersPath         string
	IPMIPort            int
	SOLBaud             int
	ConsoleBackend      string
	VSPPort             int
	SSHKnownHosts       string
	NoConsole           bool
	RequireRegistration bool
	DryRun              bool
	TestMedia           bool
	Only                []string
	RetryFailed         bool
	RetryStatuses       []string
	AllowLooseSecrets   bool
	LogLevel            string

	// Per-host ISO generation. When ISOTemplate is set, each host gets its own
	// ISO with its wipe_disks and install_disk settings baked in.
	ISOTemplate         string
	ISODir              string
	ISOBaseURL          string
	KeepISO             bool
	ISOSerialConsole    bool
	ISOInstallerJournal bool
	ISODebugUser        string
	ISODebugPassword    string

	isoPrep *ISOPrep
}

// Host is one row of the inventory CSV.
type Host struct {
	Row           int
	Hostname      string
	Serial        string
	BMCAddress    string
	BMCPort       int
	IPMIPort      int
	CredentialRef string
	Model         string
	ISOURI        string
	BootMode      string
	SOLEnabled    bool
	SOLBaud       int
	BMCTLS256     string
	Site          string
	Rack          string
	Timeout       time.Duration
	Skip          bool
	Notes         string
	NICMAC        string
	InstallDisk   string
	WipeDisks     bool
	WipeDisksSet  bool

	endpoint string
}

// Endpoint returns the normalized Redfish service root, without a trailing slash.
func (h *Host) Endpoint() string { return h.endpoint }

// Secret is a resolved BMC credential. Password is held in memory only.
type Secret struct {
	Ref       string
	Username  string
	Password  string
	TLSSHA256 string
	Insecure  *bool
}

type secretFile struct {
	Profiles map[string]secretProfile `yaml:"profiles" json:"profiles"`
	// Allow a single-profile file when the path is a directory.
	secretProfile `yaml:",inline"`
}

type secretProfile struct {
	Username     string `yaml:"username" json:"username"`
	Password     string `yaml:"password" json:"password"`
	PasswordEnv  string `yaml:"password_env" json:"password_env"`
	PasswordFile string `yaml:"password_file" json:"password_file"`
	TLSSHA256    string `yaml:"tls_sha256" json:"tls_sha256"`
	Insecure     *bool  `yaml:"insecure" json:"insecure"`
}

// LoadHosts reads and validates the inventory CSV.
func LoadHosts(path string, cfg *Config) ([]*Host, []string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("open CSV: %w", err)
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("read CSV: %w", err)
	}
	if len(records) == 0 {
		return nil, nil, errors.New("CSV is empty")
	}

	headers := make([]string, len(records[0]))
	for i, h := range records[0] {
		headers[i] = normHeader(h)
	}
	cols, warnings := mapColumns(headers)

	required := []string{"hostname", "bmc_host", "credential_ref"}
	for _, name := range required {
		if _, ok := cols[name]; !ok {
			return nil, warnings, fmt.Errorf("CSV is missing required column %q (accepted aliases: %s)", name, strings.Join(aliases[name], ", "))
		}
	}

	var hosts []*Host
	seenHost := map[string]int{}
	seenSerial := map[string]int{}
	seenBMC := map[string]int{}

	for i, row := range records[1:] {
		if allEmpty(row) {
			continue
		}
		get := func(name string) string {
			idx, ok := cols[name]
			if !ok || idx >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[idx])
		}

		h := &Host{
			Row:           i + 2,
			Hostname:      get("hostname"),
			Serial:        get("serial"),
			BMCAddress:    get("bmc_host"),
			CredentialRef: get("credential_ref"),
			Model:         get("model"),
			ISOURI:        get("iso_url"),
			BootMode:      strings.ToLower(get("boot_mode")),
			BMCTLS256:     get("bmc_tls_sha256"),
			Site:          get("site"),
			Rack:          get("rack"),
			Notes:         get("notes"),
			NICMAC:        get("nic_mac"),
			InstallDisk:   get("install_disk"),
			WipeDisks:     true,
			BMCPort:       443,
			IPMIPort:      cfg.IPMIPort,
			SOLEnabled:    true,
			SOLBaud:       cfg.SOLBaud,
			Timeout:       cfg.Timeout,
		}

		if h.Hostname == "" {
			return nil, warnings, fmt.Errorf("row %d: hostname is empty", h.Row)
		}
		if h.BMCAddress == "" {
			return nil, warnings, fmt.Errorf("row %d (%s): bmc_host is empty", h.Row, h.Hostname)
		}
		if v := get("bmc_port"); v != "" {
			p, err := strconv.Atoi(v)
			if err != nil || p < 1 || p > 65535 {
				return nil, warnings, fmt.Errorf("row %d (%s): invalid bmc_port %q", h.Row, h.Hostname, v)
			}
			h.BMCPort = p
		}
		if v := get("ipmi_port"); v != "" {
			p, err := strconv.Atoi(v)
			if err != nil || p < 1 || p > 65535 {
				return nil, warnings, fmt.Errorf("row %d (%s): invalid ipmi_port %q", h.Row, h.Hostname, v)
			}
			h.IPMIPort = p
		}
		if v := get("sol_enabled"); v != "" {
			b, err := parseBool(v)
			if err != nil {
				return nil, warnings, fmt.Errorf("row %d (%s): sol_enabled: %w", h.Row, h.Hostname, err)
			}
			h.SOLEnabled = b
		}
		if v := get("sol_baud"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 {
				return nil, warnings, fmt.Errorf("row %d (%s): invalid sol_baud %q", h.Row, h.Hostname, v)
			}
			h.SOLBaud = n
		}
		if v := get("timeout_min"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return nil, warnings, fmt.Errorf("row %d (%s): invalid timeout_min %q", h.Row, h.Hostname, v)
			}
			if n > 0 {
				h.Timeout = time.Duration(n) * time.Minute
			}
		}
		if v := get("skip"); v != "" {
			b, err := parseBool(v)
			if err != nil {
				return nil, warnings, fmt.Errorf("row %d (%s): skip: %w", h.Row, h.Hostname, err)
			}
			h.Skip = b
		}
		if v := get("wipe_disks"); v != "" {
			b, err := parseBool(v)
			if err != nil {
				return nil, warnings, fmt.Errorf("row %d (%s): wipe_disks: %w", h.Row, h.Hostname, err)
			}
			h.WipeDisks = b
			h.WipeDisksSet = true
		}
		if err := ValidateInstallDisk(h.InstallDisk); err != nil {
			return nil, warnings, fmt.Errorf("row %d (%s): %w", h.Row, h.Hostname, err)
		}
		if strings.HasPrefix(h.InstallDisk, "/dev/") && !strings.HasPrefix(h.InstallDisk, "/dev/disk/") {
			warnings = append(warnings, fmt.Sprintf("row %d (%s): install_disk %s is a kernel name; NVMe names can change between boots, prefer /dev/disk/by-id/", h.Row, h.Hostname, h.InstallDisk))
		}
		if h.CredentialRef == "" && !h.Skip {
			return nil, warnings, fmt.Errorf("row %d (%s): credential_ref is empty", h.Row, h.Hostname)
		}

		switch h.BootMode {
		case "":
			h.BootMode = "uefi"
		case "uefi", "legacy":
		default:
			return nil, warnings, fmt.Errorf("row %d (%s): boot_mode must be uefi or legacy, got %q", h.Row, h.Hostname, h.BootMode)
		}

		endpoint, err := buildEndpoint(h.BMCAddress, h.BMCPort)
		if err != nil {
			return nil, warnings, fmt.Errorf("row %d (%s): %w", h.Row, h.Hostname, err)
		}
		h.endpoint = endpoint

		if prev, ok := seenHost[h.Hostname]; ok {
			return nil, warnings, fmt.Errorf("row %d (%s): duplicate hostname, first seen on row %d", h.Row, h.Hostname, prev)
		}
		seenHost[h.Hostname] = h.Row
		if h.Serial != "" {
			key := strings.ToUpper(h.Serial)
			if prev, ok := seenSerial[key]; ok {
				return nil, warnings, fmt.Errorf("row %d (%s): duplicate serial %q, first seen on row %d", h.Row, h.Hostname, h.Serial, prev)
			}
			seenSerial[key] = h.Row
		} else {
			warnings = append(warnings, fmt.Sprintf("row %d (%s): serial is empty; the tool cannot verify it is targeting the right server", h.Row, h.Hostname))
		}
		if prev, ok := seenBMC[h.endpoint]; ok {
			warnings = append(warnings, fmt.Sprintf("row %d (%s): BMC endpoint %s is also used on row %d", h.Row, h.Hostname, h.endpoint, prev))
		}
		seenBMC[h.endpoint] = h.Row

		hosts = append(hosts, h)
	}
	if len(hosts) == 0 {
		return nil, warnings, errors.New("CSV contains no host rows")
	}
	return hosts, warnings, nil
}

var aliases = map[string][]string{
	"hostname":       {"hostname", "host", "name"},
	"serial":         {"serial", "serial_number", "service_tag", "servicetag"},
	"bmc_host":       {"bmc_host", "bmc_address", "bmc_ip", "bmc", "idrac", "idrac_ip", "bmc_url"},
	"bmc_port":       {"bmc_port", "idrac_port"},
	"ipmi_port":      {"ipmi_port", "sol_port"},
	"credential_ref": {"credential_ref", "creds", "credential", "cred", "bmc_credential", "credential_file"},
	"model":          {"model", "server_model"},
	"iso_url":        {"iso_url", "iso", "image_url"},
	"boot_mode":      {"boot_mode", "firmware_mode"},
	"sol_enabled":    {"sol_enabled", "console", "sol"},
	"sol_baud":       {"sol_baud", "console_baud"},
	"bmc_tls_sha256": {"bmc_tls_sha256", "bmc_tls_fingerprint", "tls_sha256", "cert_fingerprint"},
	"site":           {"site"},
	"rack":           {"rack"},
	"timeout_min":    {"timeout_min", "timeout_minutes"},
	"skip":           {"skip", "disabled", "enabled_false"},
	"notes":          {"notes", "note", "comment"},
	"nic_mac":        {"nic_mac", "mac", "mac_address"},
	"install_disk":   {"install_disk", "install_device", "os_disk", "target_disk", "disk"},
	"wipe_disks":     {"wipe_disks", "wipe_all_disks", "wipe_disk", "wipe"},
}

func mapColumns(headers []string) (map[string]int, []string) {
	cols := map[string]int{}
	var warnings []string
	for i, h := range headers {
		matched := false
		for canonical, list := range aliases {
			for _, a := range list {
				if h == a {
					if _, exists := cols[canonical]; exists {
						warnings = append(warnings, fmt.Sprintf("CSV has more than one column for %s; using the first", canonical))
					} else {
						cols[canonical] = i
					}
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if !matched && h != "" {
			warnings = append(warnings, fmt.Sprintf("ignoring unknown CSV column %q", h))
		}
	}
	return cols, warnings
}

func normHeader(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(s, "\ufeff"))
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "-", "_")
	return s
}

func allEmpty(row []string) bool {
	for _, v := range row {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "t", "yes", "y", "1", "on":
		return true, nil
	case "false", "f", "no", "n", "0", "off":
		return false, nil
	default:
		return false, fmt.Errorf("expected true/false, got %q", s)
	}
}

// buildEndpoint accepts a bare IPv4/IPv6/FQDN, a bracketed IPv6 address, or a
// full http(s) URL and returns a normalized Redfish service root.
func buildEndpoint(raw string, defaultPort int) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("empty BMC address")
	}

	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", fmt.Errorf("parse BMC URL %q: %w", raw, err)
		}
		if u.Scheme != "https" && u.Scheme != "http" {
			return "", fmt.Errorf("BMC URL %q must use http or https", raw)
		}
		if u.User != nil {
			return "", errors.New("BMC URL must not contain credentials; use credential_ref instead")
		}
		host := u.Hostname()
		if host == "" {
			return "", fmt.Errorf("BMC URL %q has no host", raw)
		}
		if strings.Count(u.Host, ":") > 1 && !strings.HasPrefix(u.Host, "[") {
			return "", fmt.Errorf("BMC URL %q has an unbracketed IPv6 literal; use https://[addr]:port", raw)
		}
		port := defaultPort
		if p := u.Port(); p != "" {
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 {
				return "", fmt.Errorf("BMC URL %q has invalid port", raw)
			}
			port = n
		}
		return formatEndpoint(u.Scheme, host, port), nil
	}

	host := raw
	port := defaultPort

	// [addr]:port form.
	if strings.HasPrefix(host, "[") {
		if h, p, err := net.SplitHostPort(host); err == nil {
			host = h
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 {
				return "", fmt.Errorf("invalid port in %q", raw)
			}
			port = n
		} else {
			host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
		}
	} else if strings.Count(host, ":") == 1 {
		// host:port, but not IPv6.
		if h, p, err := net.SplitHostPort(host); err == nil {
			host = h
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 {
				return "", fmt.Errorf("invalid port in %q", raw)
			}
			port = n
		}
	}

	if strings.Contains(host, ":") {
		if _, err := netip.ParseAddr(host); err != nil {
			return "", fmt.Errorf("invalid IPv6 address %q: %w", host, err)
		}
	}
	return formatEndpoint("https", host, port), nil
}

func formatEndpoint(scheme, host string, port int) string {
	h := host
	if strings.Contains(host, ":") {
		h = "[" + strings.ReplaceAll(host, "%", "%25") + "]"
	}
	if port > 0 {
		return fmt.Sprintf("%s://%s:%d", scheme, h, port)
	}
	return fmt.Sprintf("%s://%s", scheme, h)
}

// LoadSecrets reads a YAML/JSON file, or a directory of per-profile files.
func LoadSecrets(path string, allowLoose bool) (map[string]*Secret, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("secrets path: %w", err)
	}
	out := map[string]*Secret{}
	if info.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, fmt.Errorf("read secrets directory: %w", err)
		}
		for _, e := range entries {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".yaml" && ext != ".yml" && ext != ".json" {
				continue
			}
			p := filepath.Join(path, e.Name())
			if err := checkSecretPerm(p, allowLoose); err != nil {
				return nil, err
			}
			ref := strings.TrimSuffix(e.Name(), ext)
			sf, err := readSecretFile(p)
			if err != nil {
				return nil, err
			}
			if len(sf.Profiles) > 0 {
				for k, v := range sf.Profiles {
					if err := addSecret(out, k, v, p); err != nil {
						return nil, err
					}
				}
				continue
			}
			if err := addSecret(out, ref, sf.secretProfile, p); err != nil {
				return nil, err
			}
		}
	} else {
		if err := checkSecretPerm(path, allowLoose); err != nil {
			return nil, err
		}
		sf, err := readSecretFile(path)
		if err != nil {
			return nil, err
		}
		if len(sf.Profiles) == 0 {
			return nil, errors.New("secrets file must contain a top-level 'profiles' map")
		}
		for k, v := range sf.Profiles {
			if err := addSecret(out, k, v, path); err != nil {
				return nil, err
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no credential profiles found under %s", path)
	}
	return out, nil
}

func readSecretFile(path string) (*secretFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read secrets file %s: %w", path, err)
	}
	var sf secretFile
	if err := yaml.Unmarshal(b, &sf); err != nil {
		return nil, fmt.Errorf("parse secrets file %s: %w", path, err)
	}
	return &sf, nil
}

func addSecret(out map[string]*Secret, ref string, p secretProfile, source string) error {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return fmt.Errorf("%s: empty credential profile name", source)
	}
	if _, exists := out[ref]; exists {
		return fmt.Errorf("%s: duplicate credential profile %q", source, ref)
	}
	if strings.TrimSpace(p.Username) == "" {
		return fmt.Errorf("%s: profile %q has no username", source, ref)
	}
	password, err := resolvePassword(p, source, ref)
	if err != nil {
		return err
	}
	out[ref] = &Secret{
		Ref:       ref,
		Username:  p.Username,
		Password:  password,
		TLSSHA256: p.TLSSHA256,
		Insecure:  p.Insecure,
	}
	return nil
}

func resolvePassword(p secretProfile, source, ref string) (string, error) {
	n := 0
	for _, v := range []string{p.Password, p.PasswordEnv, p.PasswordFile} {
		if v != "" {
			n++
		}
	}
	if n != 1 {
		return "", fmt.Errorf("%s: profile %q must set exactly one of password, password_env, password_file", source, ref)
	}
	switch {
	case p.Password != "":
		return p.Password, nil
	case p.PasswordEnv != "":
		v, ok := os.LookupEnv(p.PasswordEnv)
		if !ok || v == "" {
			return "", fmt.Errorf("%s: profile %q: environment variable %s is unset or empty", source, ref, p.PasswordEnv)
		}
		return v, nil
	default:
		b, err := os.ReadFile(p.PasswordFile)
		if err != nil {
			return "", fmt.Errorf("%s: profile %q: read password_file: %w", source, ref, err)
		}
		return strings.TrimRight(string(b), "\r\n"), nil
	}
}

func checkSecretPerm(path string, allowLoose bool) error {
	if allowLoose {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s has mode %04o; BMC credentials must not be readable by group or others (chmod 600)", path, info.Mode().Perm())
	}
	return nil
}

func normalizeFingerprint(raw string) ([]byte, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, ":", "")
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return nil, nil
	}
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 32 {
		return nil, fmt.Errorf("TLS fingerprint must be a 64-character SHA-256 hex string")
	}
	return b, nil
}

// LoadMarkers reads a marker file, or returns the built-in defaults.
func LoadMarkers(path string) (*MarkerSet, error) {
	if path == "" {
		return DefaultMarkers(), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read markers file: %w", err)
	}
	var mf markerFile
	if err := yaml.Unmarshal(b, &mf); err != nil {
		return nil, fmt.Errorf("parse markers file: %w", err)
	}
	if len(mf.Markers) == 0 {
		return nil, errors.New("markers file contains no markers")
	}
	set := &MarkerSet{Markers: mf.Markers}
	if err := set.Compile(); err != nil {
		return nil, err
	}
	return set, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
