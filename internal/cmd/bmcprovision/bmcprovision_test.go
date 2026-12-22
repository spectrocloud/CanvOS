package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testConfig() *Config {
	return &Config{IPMIPort: 623, SOLBaud: 115200, Timeout: 90 * time.Minute}
}

func TestBuildEndpoint(t *testing.T) {
	tests := []struct {
		in   string
		port int
		want string
		err  bool
	}{
		{"10.0.0.5", 443, "https://10.0.0.5:443", false},
		{"idrac-01.example.com", 443, "https://idrac-01.example.com:443", false},
		{"fd00:10::15", 443, "https://[fd00:10::15]:443", false},
		{"[fd00:10::15]", 443, "https://[fd00:10::15]:443", false},
		{"[fd00:10::15]:8443", 443, "https://[fd00:10::15]:8443", false},
		{"fe80::15%eth0", 443, "https://[fe80::15%25eth0]:443", false},
		{"10.0.0.5:8443", 443, "https://10.0.0.5:8443", false},
		{"https://fd00:10::15/redfish/v1", 443, "", true},
		{"https://[fd00:10::15]:9443/redfish/v1", 443, "https://[fd00:10::15]:9443", false},
		{"http://10.0.0.5", 443, "http://10.0.0.5:443", false},
		{"https://user:pass@10.0.0.5", 443, "", true},
		{"", 443, "", true},
		{"not an ip", 443, "https://not an ip:443", false},
	}
	for _, tt := range tests {
		got, err := buildEndpoint(tt.in, tt.port)
		if tt.err {
			if err == nil {
				t.Errorf("buildEndpoint(%q) expected error, got %q", tt.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("buildEndpoint(%q): %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("buildEndpoint(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestLoadHosts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts.csv")
	csv := `hostname,serial,bmc_host,bmc_port,credential_ref,model,iso_url,sol_enabled,nic_mac,install_disk,wipe_disks
r670-01,ABC123,fd00::15,443,site-a,PowerEdge R670,,true,aa:bb:cc:dd:ee:ff,/dev/disk/by-id/nvme-Dell_BOSS-N1_ABC,
r670-02,DEF456,[fd00::16]:8443,443,site-b,PowerEdge R670,https://repo/edge.iso,false,11:22:33:44:55:66,/dev/disk/by-id/wwn-0x5000c500a1b2c3d4,no
`
	if err := os.WriteFile(path, []byte(csv), 0o600); err != nil {
		t.Fatal(err)
	}
	hosts, warnings, err := LoadHosts(path, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if len(hosts) != 2 {
		t.Fatalf("got %d hosts, want 2", len(hosts))
	}
	if !hosts[0].WipeDisks || hosts[0].WipeDisksSet {
		t.Errorf("host 0 should default to wipe_disks=true (unset)")
	}
	if hosts[1].WipeDisks || !hosts[1].WipeDisksSet {
		t.Errorf("host 1 wipe_disks=no not parsed")
	}
	if hosts[0].InstallDisk != "/dev/disk/by-id/nvme-Dell_BOSS-N1_ABC" || hosts[1].InstallDisk != "/dev/disk/by-id/wwn-0x5000c500a1b2c3d4" {
		t.Errorf("install_disk not parsed: %q %q", hosts[0].InstallDisk, hosts[1].InstallDisk)
	}
	if hosts[0].Endpoint() != "https://[fd00::15]:443" {
		t.Errorf("host 0 endpoint = %q", hosts[0].Endpoint())
	}
	if hosts[1].Endpoint() != "https://[fd00::16]:8443" {
		t.Errorf("host 1 endpoint = %q", hosts[1].Endpoint())
	}
	if hosts[1].ISOURI != "https://repo/edge.iso" {
		t.Errorf("host 1 iso = %q", hosts[1].ISOURI)
	}
	if hosts[1].SOLEnabled {
		t.Error("host 1 SOL should be disabled")
	}
	if hosts[0].NICMAC != "aa:bb:cc:dd:ee:ff" {
		t.Errorf("host 0 mac = %q", hosts[0].NICMAC)
	}
}

func TestLoadHostsDuplicates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts.csv")
	csv := `hostname,serial,bmc_host,credential_ref
r670-01,ABC123,10.0.0.5,site-a
r670-01,ABC124,10.0.0.6,site-a
`
	if err := os.WriteFile(path, []byte(csv), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadHosts(path, testConfig()); err == nil {
		t.Fatal("expected duplicate hostname error")
	}
}

func TestLoadSecretsFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.yaml")
	data := `profiles:
  site-a:
    username: svc-a
    password: secret-a
    tls_sha256: "0011223344556677889900112233445566778899001122334455667788990011"
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets, err := LoadSecrets(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if secrets["site-a"] == nil || secrets["site-a"].Username != "svc-a" || secrets["site-a"].Password != "secret-a" {
		t.Fatalf("unexpected secret: %#v", secrets["site-a"])
	}
}

func TestLoadSecretsDirWithEnvAndFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TEST_BMC_PASSWORD", "env-secret")
	pwfile := filepath.Join(dir, "pw")
	if err := os.WriteFile(pwfile, []byte("file-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "site-a.yaml"), []byte("username: svc-a\npassword_env: TEST_BMC_PASSWORD\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "site-b.yaml"), []byte("username: svc-b\npassword_file: "+pwfile+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets, err := LoadSecrets(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if secrets["site-a"].Password != "env-secret" {
		t.Errorf("site-a password = %q", secrets["site-a"].Password)
	}
	if secrets["site-b"].Password != "file-secret" {
		t.Errorf("site-b password = %q", secrets["site-b"].Password)
	}
}

func TestSecretsLoosePermissionsRejected(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.yaml")
	data := "profiles:\n  a:\n    username: u\n    password: p\n"
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSecrets(path, false); err == nil {
		t.Fatal("expected permission error")
	}
	if _, err := LoadSecrets(path, true); err != nil {
		t.Fatalf("allow-loose should succeed: %v", err)
	}
}

func TestNormalizeFingerprint(t *testing.T) {
	raw := "00:11:22:33:44:55:66:77:88:99:00:11:22:33:44:55:66:77:88:99:00:11:22:33:44:55:66:77:88:99:00:11"
	b, err := normalizeFingerprint(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != 32 {
		t.Fatalf("got %d bytes", len(b))
	}
	if _, err := normalizeFingerprint("short"); err == nil {
		t.Fatal("expected error")
	}
}

func TestRedactor(t *testing.T) {
	r := NewRedactor()
	r.Add("hunter2")
	tests := map[string]string{
		"password=hunter2":                    "password=REDACTED",
		"edgeHostToken: abcdef":               "edgeHostToken: REDACTED",
		"https://user:pass@bmc/redfish/v1":    "https://REDACTED@bmc/redfish/v1",
		"https://repo/edge.iso?token=abc&x=1": "https://repo/edge.iso?token=REDACTED&x=1",
		"the password is hunter2 and more":    "the password is REDACTED and more",
		"nothing sensitive here":              "nothing sensitive here",
	}
	for in, want := range tests {
		if got := r.Redact(in); got != want {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMarkers(t *testing.T) {
	m := DefaultMarkers()
	matches := m.Matches("Kernel panic - not syncing", StateInstalling)
	if len(matches) == 0 || matches[0].Name != "fail_kernel_panic" {
		t.Fatalf("panic marker not matched: %#v", matches)
	}
	if got := m.Matches("registration mode", StatePending); len(got) != 0 {
		t.Fatalf("registration marker should be gated before rebooting: %#v", got)
	}
	if got := m.Matches("registration mode", StateRebooting); len(got) != 0 {
		t.Fatalf("old generic registration marker should not match: %#v", got)
	}
	// A line from the installed-disk GRUB menu with the Registration entry.
	grubMenu := `\r      menu.                                                                 Palette eXtended Kubernetes Edge                                            Palette eXtended Kubernetes Edge (fallback)                                 Palette eXtended Kubernetes Edge recovery                                   Palette eXtended Kubernetes Edge state reset (auto)                         Palette eXtended Kubernetes Edge Reset                                     *Palette eXtended Kubernetes Edge Registration`
	if got := m.Matches(grubMenu, StateRebooting); len(got) == 0 || got[0].Name != "registration_entry" {
		t.Fatalf("GRUB registration entry not matched: %#v", got)
	}
	if got := m.Matches(grubMenu, StateInstalling); len(got) != 0 {
		t.Fatalf("GRUB registration entry should be gated before reboot: %#v", got)
	}
	// A login prompt on the live installer must not be treated as disk boot.
	livedisk := "[  OK  ] Started remote-shell.service - Stylus Remote Shell."
	if got := m.Matches(livedisk, StateInstalling); len(got) != 0 {
		t.Fatalf("live installer remote-shell line should not match disk_boot: %#v", got)
	}
	regLine := "Palette Edge registration console: IP Address: 10.0.21.44 (F2) Customize - press F2 to configure"
	if got := m.Matches(regLine, StateInstalled); len(got) == 0 || got[0].Name != "registration_ready" {
		t.Fatalf("registration IP+F2 prompt not matched: %#v", got)
	}
	for _, bare := range []string{"IP Address: 10.0.21.44", "Press F2 to configure"} {
		if got := m.Matches(bare, StateInstalled); len(got) != 0 {
			t.Fatalf("partial registration prompt %q should not match: %#v", bare, got)
		}
	}
	benign := []string{
		`[   38.419377] immucore[2229]: 2026-12-18T02:26:01Z WRN (conditional) Skip 'Skipping stage (if statement error: failed to run [ -d /oem/userdata ] && [ ! -d /oem/95_userdata ]: exit status 1)' stage name: Datasource handling.Move old datasource to new location`,
		`[   38.522437] immucore[2229]: 2026-12-18T02:26:01Z ERR Error on file /system/oem/00_datasource.yaml on stage Pull data from provider: no metadata/userdata found`,
		`[   44.195224] dracut-pre-pivot[2666]: 43.091340 | failed to initialize checkers`,
	}
	for _, line := range benign {
		for _, mk := range m.Matches(line, StateInstalling) {
			if mk.Severity == "failure" {
				t.Errorf("benign line matched failure marker %q: %s", mk.Name, line)
			}
		}
	}
	if got := m.Matches("dracut-initqueue: timeout", StateInstalling); len(got) == 0 {
		t.Errorf("real dracut timeout not matched")
	}
	if got := m.Matches("immucore[2229]: FATAL failed to mount sysroot", StateInstalling); len(got) == 0 {
		t.Errorf("real immucore failure not matched")
	}
}

func TestRegistrationSuccessFlow(t *testing.T) {
	w, err := NewConsoleWatcher("h1", DefaultMarkers(), NewRedactor(), t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	lines := []string{
		"Palette eXtended Kubernetes Edge Installer",
		"kairos-agent[4491]: Processing stage step 'Wipe all local disks before install'",
		"[  OK  ] Started remote-shell.service - Stylus Remote Shell.",
		"Dec 18 06:17:29 kairos-agent[4526]: Rebooting node in 5s, press Ctrl+C to cancel",
		`      menu.    Palette eXtended Kubernetes Edge    Palette eXtended Kubernetes Edge (fallback)    Palette eXtended Kubernetes Edge recovery    Palette eXtended Kubernetes Edge state reset (auto)    Palette eXtended Kubernetes Edge Reset    *Palette eXtended Kubernetes Edge Registration`,
		"Palette eXtended Kubernetes Edge",
		"edge-1234 login: ",
		"IP Address: 10.0.21.44",
		"IP Address: 10.0.21.44 (F2) Customize - press F2 to configure",
	}
	wantStates := []string{
		StateBooting,
		StateInstalling,
		StateInstalling,
		StateRebooting,
		StateInstalled,
		StateDiskBoot,
		StateDiskBoot,
		StateDiskBoot,
		StateRegistrationReady,
	}
	for i, line := range lines {
		w.HandleLine(line)
		if w.State() != wantStates[i] {
			t.Fatalf("after line %d (%q): state = %s, want %s", i, line, w.State(), wantStates[i])
		}
	}
}

func TestSanitizeConsole(t *testing.T) {
	in := "\x1b[32mhello\x1b[0m\r\n"
	if got := sanitizeConsole(in); got != "hello" {
		t.Errorf("sanitizeConsole = %q", got)
	}
}

func TestSafeName(t *testing.T) {
	if got := safeName("r670 01/../../etc"); strings.Contains(got, "/") || strings.Contains(got, "..") {
		t.Errorf("unsafe name %q", got)
	}
}

func TestConsoleBackendSelection(t *testing.T) {
	h := &Host{Hostname: "h1", SOLEnabled: true}
	sec := &Secret{Username: "u", Password: "p"}
	red := NewRedactor()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	if got := newConsoleSession(&Config{ConsoleBackend: "ilo-vsp", VSPPort: 2222}, h, sec, red, log); func() bool {
		v, ok := got.(*VSPSession)
		return ok && v.Port == 2222
	}() == false {
		t.Errorf("ilo-vsp backend not selected")
	}
	if _, ok := newConsoleSession(&Config{}, h, sec, red, log).(*SOLSession); !ok {
		t.Errorf("default backend should be SOLSession")
	}
	for _, b := range []string{"ipmi", "ilo-vsp", "vsp", "hpe-vsp", "ssh-vsp", ""} {
		if !validConsoleBackend(b) {
			t.Errorf("validConsoleBackend(%q) = false", b)
		}
	}
	if validConsoleBackend("bogus") {
		t.Errorf("validConsoleBackend(bogus) = true")
	}
}

func TestVSPBannerFilter(t *testing.T) {
	for _, line := range []string{
		"vsp",
		"</>hpeiLO->vsp",
		"Integrated Lights-Out 7",
		"Starting virtual serial port",
		"Press 'ESC (' to return to the CLI Session",
		"Virtual Serial Port Active: COM1",
	} {
		if !isVSPBanner(line) {
			t.Errorf("isVSPBanner(%q) = false", line)
		}
	}
	for _, line := range []string{"Linux version 6.8", "edge-123 login:"} {
		if isVSPBanner(line) {
			t.Errorf("isVSPBanner(%q) = true", line)
		}
	}
}

func TestConsoleWatcherClose(t *testing.T) {
	w, err := NewConsoleWatcher("h1", DefaultMarkers(), NewRedactor(), t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if w.Done() == nil {
		t.Fatal("Done channel is nil")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}
