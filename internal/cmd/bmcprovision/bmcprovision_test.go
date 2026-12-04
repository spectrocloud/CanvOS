package main

import (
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
	csv := `hostname,serial,bmc_host,bmc_port,credential_ref,model,iso_url,sol_enabled,nic_mac,install_disk
r670-01,ABC123,fd00::15,443,site-a,PowerEdge R670,,true,aa:bb:cc:dd:ee:ff,/dev/boss-os
r670-02,DEF456,[fd00::16]:8443,443,site-b,PowerEdge R670,https://repo/edge.iso,false,11:22:33:44:55:66,/dev/boss-os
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
	if got := m.Matches("registration mode", StateRebooting); len(got) == 0 || got[0].Name != "registration_ready" {
		t.Fatalf("registration marker not matched after reboot: %#v", got)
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
