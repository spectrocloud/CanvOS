package main

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const sampleInstallConfig = `#cloud-config
install:
  partitions:
    persistent:
      size: 250000
  # comment kept for the installer team
  grub_options:
    extra_cmdline: "amdgpu.runpm=0 loglevel=3 nomodeset intel_iommu=off"
stylus:
  installationMode: airgap
stages:
  kairos-install.pre.after:
    - name: Wipe and prepare secondary SSD for CSI...
      if: "vgs drbd-vg >/dev/null 2>&1"
      commands:
        - vgremove drbd-vg
  after-install-chroot:
    - name: Freeze the data volume mountpoint
      commands:
        - mkdir -p /usr/local/.state/opt.bind/data/spectrocloud
`

type renderedConfig struct {
	Install struct {
		Device      string `yaml:"device"`
		GrubOptions struct {
			ExtraCmdline string `yaml:"extra_cmdline"`
		} `yaml:"grub_options"`
		Partitions map[string]any `yaml:"partitions"`
	} `yaml:"install"`
	Stylus map[string]any `yaml:"stylus"`
	Stages map[string][]struct {
		Name     string   `yaml:"name"`
		If       string   `yaml:"if"`
		Commands []string `yaml:"commands"`
		Files    []struct {
			Path    string `yaml:"path"`
			Content string `yaml:"content"`
		} `yaml:"files"`
	} `yaml:"stages"`
}

func renderFor(t *testing.T, base string, opts HostInstallOptions) (renderedConfig, string) {
	t.Helper()
	out, err := RenderInstallConfig([]byte(base), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), "#cloud-config\n") || strings.HasPrefix(string(out), "#cloud-config\n#cloud-config") {
		t.Fatalf("rendered config must start with exactly one #cloud-config header")
	}
	var rc renderedConfig
	if err := yaml.Unmarshal(out, &rc); err != nil {
		t.Fatal(err)
	}
	return rc, string(out)
}

func stepNames(rc renderedConfig, stage string) []string {
	var names []string
	for _, s := range rc.Stages[stage] {
		names = append(names, s.Name)
	}
	return names
}

func TestRenderInstallConfigWipeDefault(t *testing.T) {
	rc, raw := renderFor(t, sampleInstallConfig, HostInstallOptions{WipeDisks: true, SerialConsole: true})
	pre := stepNames(rc, "kairos-install.pre")
	if len(pre) != 1 || pre[0] != "bmcprovision: wipe all local disks" {
		t.Fatalf("kairos-install.pre = %v", pre)
	}
	if !strings.Contains(rc.Stages["kairos-install.pre"][0].Commands[0], "sgdisk --zap-all") {
		t.Errorf("wipe step missing sgdisk")
	}
	if _, ok := rc.Stages["before-install"]; ok {
		t.Errorf("wipe must not run in before-install; it runs after the target is partitioned")
	}
	if rc.Install.Device != "" {
		t.Errorf("install.device should be unset without install_disk, got %q", rc.Install.Device)
	}
	if _, ok := rc.Stages["boot"]; ok {
		t.Errorf("no boot stage expected without install_disk")
	}
	if !strings.Contains(rc.Install.GrubOptions.ExtraCmdline, "console=ttyS0,115200n8") ||
		!strings.HasPrefix(rc.Install.GrubOptions.ExtraCmdline, "amdgpu.runpm=0") {
		t.Errorf("extra_cmdline = %q", rc.Install.GrubOptions.ExtraCmdline)
	}
	if rc.Install.Partitions == nil || rc.Stylus["installationMode"] != "airgap" {
		t.Errorf("template settings were not preserved")
	}
	if got := stepNames(rc, "kairos-install.pre.after"); len(got) != 1 {
		t.Errorf("template stage lost: %v", got)
	}
	chroot := stepNames(rc, "after-install-chroot")
	if len(chroot) != 2 || chroot[0] != "Freeze the data volume mountpoint" || chroot[1] != "bmcprovision: mirror registration prompt to serial" {
		t.Errorf("after-install-chroot = %v", chroot)
	}
	if !strings.Contains(raw, "comment kept for the installer team") {
		t.Errorf("template comments should survive rendering")
	}
}

func TestRenderInstallConfigNoWipeWithDisk(t *testing.T) {
	rc, _ := renderFor(t, sampleInstallConfig, HostInstallOptions{WipeDisks: false, InstallDisk: "/dev/disk/by-id/nvme-HPE_NS204i-u_Gen11_Boot_Controller_X1", SerialConsole: true})
	pre := stepNames(rc, "kairos-install.pre")
	want := []string{"bmcprovision: log install disk", "bmcprovision: release stale COS mounts"}
	if strings.Join(pre, "|") != strings.Join(want, "|") {
		t.Fatalf("kairos-install.pre = %v, want %v", pre, want)
	}
	for _, s := range rc.Stages["kairos-install.pre"] {
		for _, c := range s.Commands {
			if strings.Contains(c, "wipefs") || strings.Contains(c, "sgdisk") || strings.Contains(c, "dd if=/dev/zero") {
				t.Errorf("wipe_disks=no must not wipe: step %q", s.Name)
			}
		}
	}
	if rc.Install.Device != "/dev/disk/by-id/nvme-HPE_NS204i-u_Gen11_Boot_Controller_X1" {
		t.Errorf("install.device = %q", rc.Install.Device)
	}
}

func TestRenderInstallConfigDirectDevice(t *testing.T) {
	rc, _ := renderFor(t, sampleInstallConfig, HostInstallOptions{WipeDisks: true, InstallDisk: "/dev/nvme1n1"})
	if rc.Install.Device != "/dev/nvme1n1" {
		t.Errorf("install.device = %q, want direct path", rc.Install.Device)
	}
	if got := stepNames(rc, "kairos-install.pre"); strings.Join(got, "|") != "bmcprovision: log install disk|bmcprovision: wipe all local disks" {
		t.Errorf("kairos-install.pre = %v", got)
	}
}

func TestRenderInstallConfigNoDisk(t *testing.T) {
	rc, _ := renderFor(t, sampleInstallConfig, HostInstallOptions{WipeDisks: true})
	if rc.Install.Device != "" {
		t.Errorf("install.device = %q, want unset so the template default applies", rc.Install.Device)
	}
}

func TestRenderInstallConfigIdempotent(t *testing.T) {
	opts := HostInstallOptions{WipeDisks: true, InstallDisk: "/dev/sda", SerialConsole: true}
	first, err := RenderInstallConfig([]byte(sampleInstallConfig), opts)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RenderInstallConfig(first, opts)
	if err != nil {
		t.Fatal(err)
	}
	var a, b renderedConfig
	_ = yaml.Unmarshal(first, &a)
	_ = yaml.Unmarshal(second, &b)
	for _, stage := range []string{"kairos-install.pre", "after-install-chroot"} {
		if strings.Join(stepNames(a, stage), "|") != strings.Join(stepNames(b, stage), "|") {
			t.Errorf("stage %s changed on re-render: %v vs %v", stage, stepNames(a, stage), stepNames(b, stage))
		}
	}
	if strings.Count(b.Install.GrubOptions.ExtraCmdline, "console=ttyS0") != 1 {
		t.Errorf("serial console duplicated: %q", b.Install.GrubOptions.ExtraCmdline)
	}
	if !strings.HasSuffix(b.Install.GrubOptions.ExtraCmdline, "console=tty0") {
		t.Errorf("console=tty0 must be last so the VGA console keeps a getty: %q", b.Install.GrubOptions.ExtraCmdline)
	}
}

func TestRenderInstallConfigRejects(t *testing.T) {
	if _, err := RenderInstallConfig([]byte("install:\n  device: /dev/sda\n"), HostInstallOptions{}); err == nil {
		t.Errorf("template with install.device should be rejected")
	}
	if _, err := RenderInstallConfig([]byte("- a\n- b\n"), HostInstallOptions{}); err == nil {
		t.Errorf("non-mapping config should be rejected")
	}
	if _, err := RenderInstallConfig([]byte(sampleInstallConfig), HostInstallOptions{InstallDisk: "/dev/sda'; rm -rf /"}); err == nil {
		t.Errorf("unsafe install_disk should be rejected")
	}
}

func TestValidateInstallDisk(t *testing.T) {
	good := []string{"", "/dev/sda", "/dev/nvme0n1", "/dev/disk/by-id/nvme-HPE_NS204i-u_Gen11_Boot_Controller_PXTKP0ARHI3AAD", "/dev/disk/by-path/pci-0000_01_00_0-nvme-1"}
	for _, v := range good {
		if err := ValidateInstallDisk(v); err != nil {
			t.Errorf("ValidateInstallDisk(%q): %v", v, err)
		}
	}
	bad := []string{"sda", "/dev/sda;reboot", "model:NS204i", "serial:S6XNNA0R123456", "/dev/../etc/passwd", "/dev/disk/by-id/nvme-eui.0025388b21b3c4a1", "/dev/", "/dev/sda\nx", "script:///bin/sh x"}
	for _, v := range bad {
		if err := ValidateInstallDisk(v); err == nil {
			t.Errorf("ValidateInstallDisk(%q) accepted", v)
		}
	}
}

func TestPatchGrubDefault(t *testing.T) {
	grub := `set default=2
set timeout=5
menuentry "Palette eXtended Kubernetes Edge Installer" --class os --unrestricted {
}
menuentry "Palette eXtended Kubernetes Edge Installer (manual)" --class os --unrestricted {
}
menuentry "Palette Edge Interactive Installer" --class os --unrestricted {
}
`
	out, err := patchGrubDefault([]byte(grub))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), "set default=0\n") || strings.Contains(string(out), "default=2") {
		t.Errorf("grub default not patched:\n%s", out)
	}
	if _, err := patchGrubDefault([]byte(`menuentry "Palette Edge Interactive Installer" {}`)); err == nil {
		t.Errorf("expected error without an unattended entry")
	}
}

func TestBMCProvisionMarkers(t *testing.T) {
	m := DefaultMarkers()
	if got := m.Matches("bmcprovision: ERROR wipe failed", StateInstalling); len(got) == 0 || got[0].Severity != "failure" {
		t.Errorf("bmcprovision ERROR not a failure marker: %#v", got)
	}
	if got := m.Matches("bmcprovision: installing to /dev/nvme4n1 (/dev/disk/by-id/nvme-HPE_NS204i-u_X: 447.1G HPE NS204i-u PYWWC0A6KLT0VJ)", StateBooting); len(got) == 0 || got[0].Name != "bmc_install_disk" {
		t.Errorf("install disk resolution not matched: %#v", got)
	}
}

func TestRenderInstallConfigDebugUser(t *testing.T) {
	_, raw := renderFor(t, sampleInstallConfig, HostInstallOptions{WipeDisks: true, DebugUser: "kairos", DebugPassword: "kairos"})
	var doc struct {
		Stages map[string][]struct {
			Name  string                    `yaml:"name"`
			Users map[string]map[string]any `yaml:"users"`
		} `yaml:"stages"`
	}
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, st := range doc.Stages["initramfs"] {
		if st.Name == "bmcprovision: debug user" {
			u := st.Users["kairos"]
			if u["passwd"] != "kairos" || u["shell"] != "/bin/bash" {
				t.Errorf("debug user = %v", u)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("debug user step missing in initramfs stage")
	}
	if _, err := RenderInstallConfig([]byte(sampleInstallConfig), HostInstallOptions{DebugUser: "kairos"}); err == nil {
		t.Errorf("debug user without password should be rejected")
	}
	if _, err := RenderInstallConfig([]byte(sampleInstallConfig), HostInstallOptions{DebugUser: "root", DebugPassword: "x"}); err == nil {
		t.Errorf("root debug user should be rejected")
	}
	_, plain := renderFor(t, sampleInstallConfig, HostInstallOptions{WipeDisks: true})
	if strings.Contains(plain, "debug user") || strings.Contains(plain, "bmcprovision-diag") {
		t.Errorf("debug content must be opt-in")
	}
}

func TestRegistrationMirrorDoesNotTouchTUITTY(t *testing.T) {
	_, raw := renderFor(t, sampleInstallConfig, HostInstallOptions{WipeDisks: true})
	if strings.Contains(raw, "ExecStartPost=") {
		t.Errorf("palette-tui must not get an ExecStartPost: it inherits TTYVHangup on tty7 and kills the TUI")
	}
	if !strings.Contains(raw, "Wants=bmcprovision-registration-serial.service") || !strings.Contains(raw, "StandardInput=null") {
		t.Errorf("serial mirror should run as its own unit pulled in by palette-tui")
	}
}

func TestRebootMarkerWithoutInstallerJournal(t *testing.T) {
	m := DefaultMarkers()
	for _, line := range []string{"The system will reboot now!", "[  322.105008] reboot: Restarting system"} {
		if got := m.Matches(line, StateInstalling); len(got) == 0 || got[0].Name != "rebooting" {
			t.Errorf("line %q did not match rebooting marker", line)
		}
	}
}
