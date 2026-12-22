package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// Paths inside a CanvOS installer ISO.
const (
	isoConfigPath = "/files-iso/config.yaml"
	isoGrubPath   = "/boot/grub2/grub.cfg"
)

// Step names injected by bmcprovision. Every injected step uses this prefix so
// a re-render strips old copies before adding new ones.
const bmcStepPrefix = "bmcprovision: "

// HostInstallOptions are the per-host install settings baked into the ISO.
type HostInstallOptions struct {
	WipeDisks        bool
	InstallDisk      string
	SerialConsole    bool
	InstallerJournal bool
	// DebugUser and DebugPassword add a local sudo user for console debugging.
	DebugUser     string
	DebugPassword string
}

// ISOPrep builds a per-host installer ISO from a template ISO. The output is
// written to a directory that an HTTP(S) server exposes to the BMCs.
type ISOPrep struct {
	Template         string
	OutDir           string
	BaseURL          string
	Keep             bool
	SerialConsole    bool
	InstallerJournal bool
	DebugUser        string
	DebugPassword    string

	xorriso    string
	baseConfig []byte
	baseGrub   []byte
	mu         sync.Mutex
}

// NewISOPrep checks xorriso, the template, and the output directory, and reads
// the template's install config and GRUB config once.
func NewISOPrep(ctx context.Context, template, outDir, baseURL string) (*ISOPrep, error) {
	xorriso, err := exec.LookPath("xorriso")
	if err != nil {
		return nil, errors.New("xorriso not found in PATH; it is required for --iso-template")
	}
	if template == "" || outDir == "" || baseURL == "" {
		return nil, errors.New("--iso-template, --iso-dir and --iso-base-url must be set together")
	}
	st, err := os.Stat(template)
	if err != nil || st.IsDir() {
		return nil, fmt.Errorf("template ISO %s is not a readable file", template)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("create ISO output dir: %w", err)
	}
	lower := strings.ToLower(baseURL)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return nil, fmt.Errorf("--iso-base-url must be http(s): %s", baseURL)
	}

	p := &ISOPrep{
		Template: template, OutDir: outDir, BaseURL: strings.TrimRight(baseURL, "/"),
		SerialConsole: true, xorriso: xorriso,
	}
	tmp, err := os.MkdirTemp("", "bmcprov-iso-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	cfgOut := filepath.Join(tmp, "config.yaml")
	grubOut := filepath.Join(tmp, "grub.cfg")
	cmd := exec.CommandContext(ctx, xorriso, "-osirrox", "on", "-indev", template,
		"-extract", isoConfigPath, cfgOut, "-extract", isoGrubPath, grubOut)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("read template ISO: %v: %s", err, lastLines(string(out), 5))
	}
	if p.baseConfig, err = os.ReadFile(cfgOut); err != nil {
		return nil, fmt.Errorf("template ISO has no %s", isoConfigPath)
	}
	if p.baseGrub, err = os.ReadFile(grubOut); err != nil {
		return nil, fmt.Errorf("template ISO has no %s", isoGrubPath)
	}
	if _, err := patchGrubDefault(p.baseGrub); err != nil {
		return nil, err
	}
	if _, err := RenderInstallConfig(p.baseConfig, HostInstallOptions{WipeDisks: true}); err != nil {
		return nil, fmt.Errorf("template install config: %w", err)
	}
	return p, nil
}

func (p *ISOPrep) optionsFor(h *Host) HostInstallOptions {
	return HostInstallOptions{
		WipeDisks:        h.WipeDisks,
		InstallDisk:      h.InstallDisk,
		SerialConsole:    p.SerialConsole,
		InstallerJournal: p.InstallerJournal,
		DebugUser:        p.DebugUser,
		DebugPassword:    p.DebugPassword,
	}
}

// Render returns the per-host install config without building an ISO.
func (p *ISOPrep) Render(h *Host) ([]byte, error) {
	return RenderInstallConfig(p.baseConfig, p.optionsFor(h))
}

// Build writes <outdir>/bmcprov-<runID>-<host>.iso and returns its path and URL.
// workDir receives the rendered install config for the run record.
func (p *ISOPrep) Build(ctx context.Context, h *Host, runID, workDir string) (string, string, error) {
	cfg, err := p.Render(h)
	if err != nil {
		return "", "", err
	}
	grub, err := patchGrubDefault(p.baseGrub)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return "", "", err
	}
	cfgPath := filepath.Join(workDir, "install-config.yaml")
	grubPath := filepath.Join(workDir, "grub.cfg")
	if err := os.WriteFile(cfgPath, cfg, 0o600); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(grubPath, grub, 0o600); err != nil {
		return "", "", err
	}
	mapArgs := []string{"-map", cfgPath, isoConfigPath, "-map", grubPath, isoGrubPath}

	name := fmt.Sprintf("bmcprov-%s-%s.iso", safeName(runID), safeName(h.Hostname))
	final := filepath.Join(p.OutDir, name)
	part := final + ".part"
	_ = os.Remove(part)
	_ = os.Remove(final)
	args := append([]string{"-indev", p.Template, "-outdev", part}, mapArgs...)
	args = append(args, "-boot_image", "any", "replay")
	cmd := exec.CommandContext(ctx, p.xorriso, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(part)
		return "", "", fmt.Errorf("build per-host ISO: %v: %s", err, lastLines(string(out), 5))
	}
	if err := os.Chmod(part, 0o644); err != nil {
		_ = os.Remove(part)
		return "", "", err
	}
	if err := os.Rename(part, final); err != nil {
		_ = os.Remove(part)
		return "", "", err
	}
	return final, p.BaseURL + "/" + name, nil
}

// Remove deletes a per-host ISO unless --keep-iso is set.
func (p *ISOPrep) Remove(path string) error {
	if p == nil || p.Keep || path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

var grubDefaultRE = regexp.MustCompile(`(?m)^(\s*set\s+default=)\S+`)
var grubEntryRE = regexp.MustCompile(`(?m)^\s*menuentry\s+"([^"]*)"`)

// patchGrubDefault points the ISO GRUB default at the first unattended
// installer entry: a title with "installer" but not "manual" or "interactive".
func patchGrubDefault(grub []byte) ([]byte, error) {
	idx := -1
	for i, m := range grubEntryRE.FindAllSubmatch(grub, -1) {
		title := strings.ToLower(string(m[1]))
		if strings.Contains(title, "installer") && !strings.Contains(title, "manual") && !strings.Contains(title, "interactive") {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, errors.New("template GRUB config has no unattended installer menuentry")
	}
	if !grubDefaultRE.Match(grub) {
		return append([]byte(fmt.Sprintf("set default=%d\n", idx)), grub...), nil
	}
	return grubDefaultRE.ReplaceAll(grub, []byte(fmt.Sprintf("${1}%d", idx))), nil
}

var installDiskRE = regexp.MustCompile(`^/dev(/[A-Za-z0-9_-]+)+$`)

// ValidateInstallDisk checks an install_disk CSV value. Kairos only accepts
// /dev paths whose segments use letters, digits, underscore and hyphen, so the
// same rule is enforced here before the config is rendered.
func ValidateInstallDisk(v string) error {
	if v == "" {
		return nil
	}
	if !installDiskRE.MatchString(v) {
		return fmt.Errorf("install_disk %q must be a /dev path using only letters, digits, _ and - (for example /dev/nvme0n1 or /dev/disk/by-id/nvme-...)", v)
	}
	return nil
}

// RenderInstallConfig returns base with the bmcprovision steps applied.
func RenderInstallConfig(base []byte, opts HostInstallOptions) ([]byte, error) {
	if err := ValidateInstallDisk(opts.InstallDisk); err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(base, &doc); err != nil {
		return nil, fmt.Errorf("parse install config: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("install config is not a YAML mapping")
	}
	root := doc.Content[0]

	install := mapChild(root, "install", true)
	if opts.InstallDisk == "" {
		if dev := mapChild(install, "device", false); dev != nil {
			return nil, errors.New("template install config sets install.device; remove it so install_disk controls the target")
		}
	}
	if opts.SerialConsole {
		grubOpts := mapChild(install, "grub_options", true)
		cmdline := mapChild(grubOpts, "extra_cmdline", false)
		// Keep tty0 last so /dev/console and getty stay on the VGA console;
		// kernel messages still go to both consoles.
		if cmdline == nil {
			setScalar(grubOpts, "extra_cmdline", "console=ttyS0,115200n8 console=tty0")
		} else if !strings.Contains(cmdline.Value, "console=ttyS0") {
			cmdline.Value = strings.TrimSpace(cmdline.Value + " console=ttyS0,115200n8 console=tty0")
			cmdline.Style = yaml.DoubleQuotedStyle
		}
	}

	stages := mapChild(root, "stages", true)
	stripBMCSteps(stages)

	if opts.InstallDisk != "" {
		setScalar(install, "device", opts.InstallDisk)
	}

	var pre []*yaml.Node
	if opts.InstallerJournal {
		pre = append(pre, stepNode(bmcStepPrefix+"stream installer journal to serial", "", journalScript))
	}
	if opts.InstallDisk != "" {
		// InstallDisk passed ValidateInstallDisk, so it is safe to embed.
		pre = append(pre, stepNode(bmcStepPrefix+"log install disk", "", strings.ReplaceAll(installDiskLogScript, "__DISK__", opts.InstallDisk)))
	}
	if opts.WipeDisks {
		pre = append(pre, stepNode(bmcStepPrefix+"wipe all local disks", "", wipeScript))
	} else {
		pre = append(pre, stepNode(bmcStepPrefix+"release stale COS mounts", "", releaseMountsScript))
	}
	prependSteps(stages, "kairos-install.pre", pre)

	appendSteps(stages, "after-install-chroot", []*yaml.Node{registrationMarkerStep()})

	if opts.InstallerJournal {
		// Debug runs also dump registration state to serial after first boot.
		appendSteps(stages, "network", []*yaml.Node{stepNode(bmcStepPrefix+"dump registration state to serial", "", bootDiagScript)})
	}

	if opts.DebugUser != "" {
		if err := ValidateDebugUser(opts.DebugUser, opts.DebugPassword); err != nil {
			return nil, err
		}
		appendSteps(stages, "initramfs", []*yaml.Node{debugUserStep(opts.DebugUser, opts.DebugPassword)})
	}

	var body bytes.Buffer
	enc := yaml.NewEncoder(&body)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	out := body.Bytes()
	if !bytes.HasPrefix(out, []byte("#cloud-config\n")) {
		out = append([]byte("#cloud-config\n"), out...)
	}
	var check map[string]any
	if err := yaml.Unmarshal(out, &check); err != nil {
		return nil, fmt.Errorf("rendered install config is not valid YAML: %w", err)
	}
	return out, nil
}

func mapChild(m *yaml.Node, key string, create bool) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			v := m.Content[i+1]
			if create && v.Kind == yaml.ScalarNode && (v.Tag == "!!null" || v.Value == "") {
				v.Kind, v.Tag, v.Value = yaml.MappingNode, "!!map", ""
			}
			return v
		}
	}
	if !create {
		return nil
	}
	v := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
	return v
}

func setScalar(m *yaml.Node, key, value string) {
	if v := mapChild(m, key, false); v != nil {
		v.Kind, v.Tag, v.Value = yaml.ScalarNode, "!!str", value
		return
	}
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value, Style: yaml.DoubleQuotedStyle})
}

func stageSeq(stages *yaml.Node, name string) *yaml.Node {
	v := mapChild(stages, name, false)
	if v == nil {
		v = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		stages.Content = append(stages.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, v)
	}
	if v.Kind != yaml.SequenceNode {
		v.Kind, v.Tag, v.Value, v.Content = yaml.SequenceNode, "!!seq", "", nil
	}
	return v
}

func prependSteps(stages *yaml.Node, name string, steps []*yaml.Node) {
	if len(steps) == 0 {
		return
	}
	seq := stageSeq(stages, name)
	seq.Content = append(append([]*yaml.Node{}, steps...), seq.Content...)
}

func appendSteps(stages *yaml.Node, name string, steps []*yaml.Node) {
	seq := stageSeq(stages, name)
	seq.Content = append(seq.Content, steps...)
}

// stripBMCSteps removes earlier bmcprovision steps so rendering is idempotent.
func stripBMCSteps(stages *yaml.Node) {
	for i := 1; i < len(stages.Content); i += 2 {
		seq := stages.Content[i]
		if seq.Kind != yaml.SequenceNode {
			continue
		}
		kept := seq.Content[:0]
		for _, step := range seq.Content {
			if n := mapChild(step, "name", false); n != nil && strings.HasPrefix(n.Value, bmcStepPrefix) {
				continue
			}
			kept = append(kept, step)
		}
		seq.Content = kept
	}
}

var debugUserRE = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// ValidateDebugUser checks the optional debug login.
func ValidateDebugUser(name, password string) error {
	if name == "" {
		return nil
	}
	if !debugUserRE.MatchString(name) || name == "root" {
		return fmt.Errorf("debug user %q must be a lowercase Linux user name other than root", name)
	}
	if password == "" {
		return errors.New("debug user needs a password (set CANVOS_BMC_DEBUG_PASSWORD)")
	}
	return nil
}

// debugUserStep creates a sudo-capable local user on every boot of the
// installed system. Kairos keeps /etc ephemeral, so the user lives in the
// initramfs stage of /oem/90_custom.yaml.
func debugUserStep(name, password string) *yaml.Node {
	str := func(v string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v} }
	mapping := func(kv ...*yaml.Node) *yaml.Node {
		return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: kv}
	}
	pw := str(password)
	pw.Style = yaml.DoubleQuotedStyle
	user := mapping(
		str("passwd"), pw,
		str("shell"), str("/bin/bash"),
		str("groups"), &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{str("admin")}},
	)
	return mapping(
		str("name"), str(bmcStepPrefix+"debug user"),
		str("users"), mapping(str(name), user),
	)
}

func stepNode(name, ifCond, script string) *yaml.Node {
	step := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	add := func(k string, v *yaml.Node) {
		step.Content = append(step.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, v)
	}
	add("name", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name})
	if ifCond != "" {
		add("if", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: ifCond, Style: yaml.SingleQuotedStyle})
	}
	add("commands", &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: script, Style: yaml.LiteralStyle},
	}})
	return step
}

func registrationMarkerStep() *yaml.Node {
	file := func(path, perms, content string) *yaml.Node {
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		kv := func(k string, v *yaml.Node) {
			n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, v)
		}
		kv("path", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: path})
		kv("permissions", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: perms})
		kv("owner", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "0"})
		kv("group", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "0"})
		kv("content", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: content, Style: yaml.LiteralStyle})
		return n
	}
	step := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	step.Content = append(step.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "name"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: bmcStepPrefix + "mirror registration prompt to serial"},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "files"},
		&yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{
			file("/usr/local/bin/bmcprovision-registration-serial.sh", "0755", registrationSerialScript),
			file("/etc/systemd/system/bmcprovision-registration-serial.service", "0644", registrationSerialUnit),
			file("/etc/systemd/system/palette-tui.service.d/99-bmcprovision-serial.conf", "0644", registrationDropIn),
		}},
	)
	return step
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

// Scripts run by Kairos stages. Output goes to ttyS0 so the console watcher
// sees it; every line starts with "bmcprovision:".

const journalScript = `setsid sh -c 'journalctl -f -o short-precise > /dev/ttyS0 2>&1' < /dev/null > /dev/null 2>&1 &
sleep 1
`

const installDiskLogScript = `export PATH=/usr/sbin:/usr/bin:/sbin:/bin
exec > /dev/ttyS0 2>&1
dev=$(readlink -f '__DISK__')
if [ ! -b "$dev" ] || [ "$(lsblk -dno TYPE "$dev" 2>/dev/null)" != "disk" ]; then
  echo "bmcprovision: ERROR install disk __DISK__ is not a disk on this host; powering off before any wipe"
  lsblk -dpo NAME,SIZE,MODEL,SERIAL
  sync
  poweroff -f
  exit 1
fi
echo "bmcprovision: installing to $dev (__DISK__: $(lsblk -dno SIZE,MODEL,SERIAL "$dev" 2>/dev/null | tr -s ' '))"
`

const releaseMountsScript = `export PATH=/usr/sbin:/usr/bin:/sbin:/bin
exec > /dev/ttyS0 2>&1
echo "bmcprovision: disk wipe disabled; releasing stale COS mounts"
for m in $(findmnt -rno TARGET | grep -E '^/run/cos/(efi|oem|recovery|state|persistent)$' | sort -r); do
  umount "$m" 2>/dev/null || umount -l "$m" 2>/dev/null || true
  echo "bmcprovision: unmounted $m"
done
`

const wipeScript = `export PATH=/usr/sbin:/usr/bin:/sbin:/bin
exec > /dev/ttyS0 2>&1
echo "bmcprovision: wipe start"
disks=$(lsblk -dnpo NAME,TYPE | awk '$2=="disk" && $1 !~ /^\/dev\/(loop|ram|sr|zram|nbd)/ {print $1}')
echo "bmcprovision: disks: $(echo $disks)"
for d in $disks; do
  for p in $(lsblk -nrpo NAME "$d"); do
    swapoff "$p" 2>/dev/null || true
    for m in $(findmnt -rno TARGET -S "$p" | sort -r); do
      umount "$m" 2>/dev/null || umount -l "$m" 2>/dev/null || true
      echo "bmcprovision: unmounted $m ($p)"
    done
  done
done
mdadm --stop --scan >/dev/null 2>&1 || true
lvm vgchange -an --ignorelockingfailure >/dev/null 2>&1 || true
dmsetup remove_all >/dev/null 2>&1 || true
for d in $disks; do
  echo "bmcprovision: wiping $d"
  for p in $(lsblk -nrpo NAME,TYPE "$d" | awk '$2=="part" {print $1}'); do
    wipefs -af "$p" >/dev/null 2>&1 || true
  done
  wipefs -af "$d" >/dev/null 2>&1 || true
  sgdisk --zap-all "$d" >/dev/null 2>&1 || true
  dd if=/dev/zero of="$d" bs=1M count=16 conv=fsync status=none 2>/dev/null || true
  blockdev --rereadpt "$d" >/dev/null 2>&1 || partprobe "$d" >/dev/null 2>&1 || true
done
udevadm settle --timeout=30 || true
echo "bmcprovision: disk wipe finished"
`

const bootDiagScript = `setsid sh -c '
sleep 180
{
  echo "bmcprovision-diag: begin"
  echo "bmcprovision-diag: cmdline: $(cat /proc/cmdline)"
  ls -la /run/stylus /oem /oem/.spectrocloud 2>&1 | sed "s/^/bmcprovision-diag: /"
  ls -la /etc/systemd/system/palette-tui.service.d 2>&1 | sed "s/^/bmcprovision-diag: /"
  for u in palette-tui stylus-agent stylus-operator; do
    echo "bmcprovision-diag: $u $(systemctl is-active $u)"
    journalctl -u $u -n 40 --no-pager 2>&1 | sed "s/^/bmcprovision-diag: $u: /"
  done
  ip -4 -o addr show scope global 2>&1 | sed "s/^/bmcprovision-diag: /"
  echo "bmcprovision-diag: end"
} > /dev/ttyS0 2>&1
' < /dev/null > /dev/null 2>&1 &
`

const registrationSerialScript = `#!/bin/sh
# palette-tui renders on tty7; mirror its prompt to the serial console.
ip=""
i=0
while [ "$i" -lt 90 ]; do
  ip=$(ip -4 -o addr show scope global 2>/dev/null | awk '{print $4}' | cut -d/ -f1 | head -n1)
  [ -n "$ip" ] && break
  sleep 2
  i=$((i + 1))
done
n=0
while [ "$n" -lt 5 ]; do
  {
    echo
    echo "Palette Edge registration console ready"
    echo "IP Address: ${ip:-unknown} (F2) Customize - press F2 to configure"
  } > /dev/ttyS0
  sleep 5
  n=$((n + 1))
done
`

// registrationSerialUnit runs the mirror script in its own unit. It must not
// be an ExecStartPost= of palette-tui: every command of that unit inherits
// TTYPath=/dev/tty7 with TTYVHangup=yes, so systemd hangs up tty7 for the
// extra command and the TUI dies with SIGHUP, which Restart=on-failure treats
// as a clean exit.
const registrationSerialUnit = `[Unit]
Description=Mirror the Palette registration prompt to the serial console
After=palette-tui.service

[Service]
Type=simple
ExecStart=/usr/local/bin/bmcprovision-registration-serial.sh
StandardInput=null
StandardOutput=null
StandardError=journal
`

const registrationDropIn = `[Unit]
Wants=bmcprovision-registration-serial.service
`
