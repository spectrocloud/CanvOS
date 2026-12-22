package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const version = "0.1.0"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "run":
		os.Exit(runCommand(os.Args[2:], false))
	case "preflight":
		os.Exit(runCommand(os.Args[2:], true))
	case "console":
		os.Exit(consoleCommand(os.Args[2:]))
	case "version", "--version", "-v":
		fmt.Printf("bmcprovision %s\n", version)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Print(`bmcprovision - Redfish virtual-media provisioning for Linux

Usage:
  bmcprovision preflight --csv hosts.csv --secrets secrets/
  bmcprovision run       --csv hosts.csv --secrets secrets/ --iso https://repo/edge.iso
  bmcprovision console   --csv hosts.csv --secrets secrets/ --only r670-01 --duration 5m
  bmcprovision version

Run-wide options (flags override environment):
  --csv                 CANVOS_BMC_CSV                 inventory CSV
  --secrets             CANVOS_BMC_SECRETS             YAML/JSON file or directory
  --iso                 CANVOS_BMC_ISO                 ISO URL the BMC will fetch
  --iso-template        CANVOS_BMC_ISO_TEMPLATE        local CanvOS ISO; build one ISO per host with
                                                        its wipe_disks and install_disk settings
  --iso-dir             CANVOS_BMC_ISO_DIR             directory the ISO web server serves
  --iso-base-url        CANVOS_BMC_ISO_BASE_URL        URL of --iso-dir as the BMC sees it
  --keep-iso            CANVOS_BMC_KEEP_ISO            keep per-host ISOs after the run
  --iso-serial-console  CANVOS_BMC_ISO_SERIAL_CONSOLE  add console=ttyS0 to the installed system (default true)
  --iso-installer-journal CANVOS_BMC_ISO_INSTALLER_JOURNAL
                                                        stream the installer journal to serial (debug)
  --iso-debug-user      CANVOS_BMC_ISO_DEBUG_USER      add a local sudo user for console debugging; the
                                                        password comes from CANVOS_BMC_DEBUG_PASSWORD and is
                                                        stored in clear text in the per-host ISO (lab only)
  --ca-bundle           CANVOS_BMC_CA_BUNDLE           PEM CA bundle for BMC TLS
  --tls-fingerprint     CANVOS_BMC_TLS_FINGERPRINT     SHA-256 pin (per-host overrides)
  --insecure            CANVOS_BMC_INSECURE            disable TLS verification (lab only)
  --concurrency         CANVOS_BMC_CONCURRENCY         parallel hosts (default 2)
  --timeout             CANVOS_BMC_TIMEOUT             per-host timeout (default 90m)
  --log-dir             CANVOS_BMC_LOG_DIR             run artifacts (default ./bmcprovision-runs)
  --results             CANVOS_BMC_RESULTS             results CSV path
  --markers             CANVOS_BMC_MARKERS             console marker YAML override
  --ipmi-port           CANVOS_BMC_IPMI_PORT           IPMI/SOL port (default 623)
  --sol-baud            CANVOS_BMC_SOL_BAUD            expected SOL baud (default 115200)
  --no-console          CANVOS_BMC_NO_CONSOLE          do not capture console
  --console-backend     CANVOS_BMC_CONSOLE_BACKEND     ipmi (default) or ilo-vsp
  --vsp-port            CANVOS_BMC_VSP_PORT            iLO SSH port for VSP (default 22)
  --ssh-known-hosts     CANVOS_BMC_SSH_KNOWN_HOSTS     known_hosts file for ilo-vsp
  --require-registration CANVOS_BMC_REQUIRE_REGISTRATION
                                                        require registration marker (default true)
  --dry-run             CANVOS_BMC_DRY_RUN             preflight only
  --test-media          CANVOS_BMC_TEST_MEDIA          insert and eject the ISO without booting
  --only                CANVOS_BMC_ONLY                comma-separated hostnames
  --retry-failed        CANVOS_BMC_RETRY_FAILED        rerun failed/unknown hosts
  --retry-status        CANVOS_BMC_RETRY_STATUS        statuses to retry (default failed,unknown)
  --allow-loose-secrets CANVOS_BMC_ALLOW_LOOSE_SECRETS allow secrets files not mode 0600
  --log-level           CANVOS_BMC_LOG_LEVEL           debug, info, warn, error

Per-host install options (CSV, require --iso-template):
  wipe_disks    yes (default) wipes every local disk before install; no keeps them
  install_disk  OS disk as a /dev path, for example /dev/sda, /dev/nvme0n1 or
                /dev/disk/by-id/<id>. Empty lets the installer choose (largest disk).

The tool never reads BMC passwords from the CSV. Put a credential_ref in the CSV
and the username/password in the secrets file or directory. Credentials are not
written to logs.

Console capture requires ipmitool in PATH (IPMI over LAN, UDP 623). The CanvOS
UEFI GRUB entry uses "console=ttyS0,115200n8 console=tty0"; kernel output reaches
SOL, but userspace output follows the last console=. Validate the marker set on
real hardware before relying on registration detection.
`)
}

func runCommand(args []string, preflightOnly bool) int {
	cfg := Config{}
	fs := flag.NewFlagSet("bmcprovision", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var only, retryStatus string
	var insecure, noConsole, requireReg, retryFailed, dryRun, testMedia, allowLoose bool
	var keepISO, isoSerial, isoJournal bool

	fs.StringVar(&cfg.CSVPath, "csv", envOr("CANVOS_BMC_CSV", ""), "inventory CSV")
	fs.StringVar(&cfg.SecretsPath, "secrets", envOr("CANVOS_BMC_SECRETS", ""), "secrets file or directory")
	fs.StringVar(&cfg.ISOURI, "iso", envOr("CANVOS_BMC_ISO", ""), "ISO URL")
	fs.StringVar(&cfg.ISOTemplate, "iso-template", envOr("CANVOS_BMC_ISO_TEMPLATE", ""), "template ISO for per-host ISOs")
	fs.StringVar(&cfg.ISODir, "iso-dir", envOr("CANVOS_BMC_ISO_DIR", ""), "directory served to the BMCs")
	fs.StringVar(&cfg.ISOBaseURL, "iso-base-url", envOr("CANVOS_BMC_ISO_BASE_URL", ""), "URL of --iso-dir")
	fs.BoolVar(&keepISO, "keep-iso", envBool("CANVOS_BMC_KEEP_ISO", false), "keep per-host ISOs")
	fs.BoolVar(&isoSerial, "iso-serial-console", envBool("CANVOS_BMC_ISO_SERIAL_CONSOLE", true), "add serial console to installed system")
	fs.BoolVar(&isoJournal, "iso-installer-journal", envBool("CANVOS_BMC_ISO_INSTALLER_JOURNAL", false), "stream installer journal to serial")
	fs.StringVar(&cfg.ISODebugUser, "iso-debug-user", envOr("CANVOS_BMC_ISO_DEBUG_USER", ""), "debug login added to the installed system")
	fs.StringVar(&cfg.CABundle, "ca-bundle", envOr("CANVOS_BMC_CA_BUNDLE", ""), "CA bundle")
	fs.StringVar(&cfg.TLSFingerprint, "tls-fingerprint", envOr("CANVOS_BMC_TLS_FINGERPRINT", ""), "TLS SHA-256 pin")
	fs.BoolVar(&insecure, "insecure", envBool("CANVOS_BMC_INSECURE", false), "disable TLS verification")
	fs.IntVar(&cfg.Concurrency, "concurrency", envInt("CANVOS_BMC_CONCURRENCY", 2), "parallel hosts")
	fs.DurationVar(&cfg.Timeout, "timeout", envDuration("CANVOS_BMC_TIMEOUT", 90*time.Minute), "per-host timeout")
	fs.StringVar(&cfg.LogDir, "log-dir", envOr("CANVOS_BMC_LOG_DIR", "./bmcprovision-runs"), "artifact directory")
	fs.StringVar(&cfg.ResultsPath, "results", envOr("CANVOS_BMC_RESULTS", ""), "results CSV path")
	fs.StringVar(&cfg.MarkersPath, "markers", envOr("CANVOS_BMC_MARKERS", ""), "marker YAML")
	fs.IntVar(&cfg.IPMIPort, "ipmi-port", envInt("CANVOS_BMC_IPMI_PORT", 623), "IPMI port")
	fs.IntVar(&cfg.SOLBaud, "sol-baud", envInt("CANVOS_BMC_SOL_BAUD", 115200), "expected SOL baud")
	fs.BoolVar(&noConsole, "no-console", envBool("CANVOS_BMC_NO_CONSOLE", false), "disable console capture")
	fs.StringVar(&cfg.ConsoleBackend, "console-backend", envOr("CANVOS_BMC_CONSOLE_BACKEND", "ipmi"), "console backend: ipmi or ilo-vsp")
	fs.IntVar(&cfg.VSPPort, "vsp-port", envInt("CANVOS_BMC_VSP_PORT", 22), "iLO SSH port for VSP")
	fs.StringVar(&cfg.SSHKnownHosts, "ssh-known-hosts", envOr("CANVOS_BMC_SSH_KNOWN_HOSTS", ""), "known_hosts for ilo-vsp")
	fs.BoolVar(&requireReg, "require-registration", envBool("CANVOS_BMC_REQUIRE_REGISTRATION", true), "require registration marker")
	fs.BoolVar(&dryRun, "dry-run", envBool("CANVOS_BMC_DRY_RUN", false), "preflight only")
	fs.BoolVar(&testMedia, "test-media", envBool("CANVOS_BMC_TEST_MEDIA", false), "insert and eject media without booting")
	fs.StringVar(&only, "only", envOr("CANVOS_BMC_ONLY", ""), "comma-separated hostnames")
	fs.BoolVar(&retryFailed, "retry-failed", envBool("CANVOS_BMC_RETRY_FAILED", false), "retry failed/unknown hosts")
	fs.StringVar(&retryStatus, "retry-status", envOr("CANVOS_BMC_RETRY_STATUS", "failed,unknown"), "statuses to retry")
	fs.BoolVar(&allowLoose, "allow-loose-secrets", envBool("CANVOS_BMC_ALLOW_LOOSE_SECRETS", false), "allow loose secret permissions")
	fs.StringVar(&cfg.LogLevel, "log-level", envOr("CANVOS_BMC_LOG_LEVEL", "info"), "log level")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	cfg.Insecure = insecure
	cfg.NoConsole = noConsole
	cfg.RequireRegistration = requireReg
	cfg.RetryFailed = retryFailed
	cfg.DryRun = dryRun
	cfg.TestMedia = testMedia
	cfg.AllowLooseSecrets = allowLoose
	cfg.KeepISO = keepISO
	cfg.ISOSerialConsole = isoSerial
	cfg.ISOInstallerJournal = isoJournal
	cfg.ISODebugPassword = os.Getenv("CANVOS_BMC_DEBUG_PASSWORD")
	cfg.Only = splitList(only)
	cfg.RetryStatuses = splitList(retryStatus)
	if preflightOnly {
		cfg.DryRun = true
	}

	if cfg.CSVPath == "" || cfg.SecretsPath == "" {
		fmt.Fprintln(os.Stderr, "error: --csv and --secrets are required")
		return 2
	}
	if cfg.Concurrency < 1 || cfg.Concurrency > 64 {
		fmt.Fprintln(os.Stderr, "error: --concurrency must be between 1 and 64")
		return 2
	}
	if cfg.Timeout <= 0 {
		fmt.Fprintln(os.Stderr, "error: --timeout must be positive")
		return 2
	}
	if !validConsoleBackend(cfg.ConsoleBackend) {
		fmt.Fprintf(os.Stderr, "error: unknown --console-backend %q (use ipmi or ilo-vsp)\n", cfg.ConsoleBackend)
		return 2
	}
	if cfg.Insecure && cfg.CABundle != "" {
		fmt.Fprintln(os.Stderr, "warning: --insecure overrides --ca-bundle")
	}

	logger, err := newLogger(cfg.LogLevel, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	if cfg.Insecure {
		logger.Warn("TLS verification is disabled; use --ca-bundle or --tls-fingerprint in production")
	}
	redactor := NewRedactor()

	hosts, warnings, err := LoadHosts(cfg.CSVPath, &cfg)
	if err != nil {
		logger.Error("load CSV", "error", err)
		return 2
	}
	for _, w := range warnings {
		logger.Warn("CSV", "warning", w)
	}

	secrets, err := LoadSecrets(cfg.SecretsPath, cfg.AllowLooseSecrets)
	if err != nil {
		logger.Error("load secrets", "error", err)
		return 2
	}
	for _, s := range secrets {
		redactor.Add(s.Password)
	}

	markers, err := LoadMarkers(cfg.MarkersPath)
	if err != nil {
		logger.Error("load markers", "error", err)
		return 2
	}

	hosts = FilterHosts(hosts, cfg.Only)
	if len(hosts) == 0 {
		logger.Error("no hosts selected")
		return 2
	}

	if cfg.ISOTemplate != "" || cfg.ISODir != "" || cfg.ISOBaseURL != "" {
		prep, err := NewISOPrep(context.Background(), cfg.ISOTemplate, cfg.ISODir, cfg.ISOBaseURL)
		if err != nil {
			logger.Error("ISO template", "error", err)
			return 2
		}
		prep.Keep = cfg.KeepISO
		prep.SerialConsole = cfg.ISOSerialConsole
		prep.InstallerJournal = cfg.ISOInstallerJournal
		if err := ValidateDebugUser(cfg.ISODebugUser, cfg.ISODebugPassword); err != nil {
			logger.Error("ISO debug user", "error", err)
			return 2
		}
		prep.DebugUser = cfg.ISODebugUser
		prep.DebugPassword = cfg.ISODebugPassword
		if cfg.ISODebugUser != "" {
			logger.Warn("debug user enabled; its password is stored in clear text in the per-host ISO and install-config.yaml", "user", cfg.ISODebugUser)
		}
		for _, h := range hosts {
			if h.Skip {
				continue
			}
			if h.ISOURI != "" {
				logger.Error("iso_url column cannot be combined with --iso-template", "host", h.Hostname)
				return 2
			}
			if _, err := prep.Render(h); err != nil {
				logger.Error("render install config", "host", h.Hostname, "error", err)
				return 2
			}
			if !h.WipeDisks {
				logger.Warn("wipe_disks=no: other disks keep their data; old COS_* labels on them can make GRUB boot the wrong disk", "host", h.Hostname)
			}
			logger.Info("install options", "host", h.Hostname, "wipe_disks", h.WipeDisks, "install_disk", firstNonEmpty(h.InstallDisk, "auto"))
		}
		cfg.isoPrep = prep
	} else {
		for _, h := range hosts {
			if !h.Skip && (h.InstallDisk != "" || h.WipeDisksSet) {
				logger.Error("install_disk and wipe_disks need --iso-template, --iso-dir and --iso-base-url; with a plain --iso the ISO's own config decides", "host", h.Hostname)
				return 2
			}
		}
	}

	if cfg.RetryFailed {
		input := cfg.ResultsPath
		if input == "" {
			input, err = FindLatestResults(cfg.LogDir)
		} else if _, statErr := os.Stat(input); statErr != nil {
			input, err = FindLatestResults(cfg.LogDir)
		}
		if err != nil {
			logger.Error("retry-failed: cannot find previous results", "error", err)
			return 2
		}
		rows, err := ReadResults(input)
		if err != nil {
			logger.Error("retry-failed: read results", "error", err)
			return 2
		}
		selected, missing := SelectRetryHosts(hosts, rows, cfg.RetryStatuses)
		for _, m := range missing {
			logger.Warn("retry-failed: result row has no matching CSV host", "hostname", m)
		}
		if len(selected) == 0 {
			fmt.Printf("nothing to retry: no hosts with status %s in %s\n", strings.Join(cfg.RetryStatuses, ","), input)
			return 0
		}
		logger.Info("retry selection", "input", input, "hosts", len(selected))
		hosts = selected
		if sameFile(input, cfg.ResultsPath) {
			cfg.ResultsPath = ""
		}
	}

	if err := os.MkdirAll(cfg.LogDir, 0o700); err != nil {
		logger.Error("create log dir", "error", err)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Info("starting", "hosts", len(hosts), "concurrency", cfg.Concurrency, "dry_run", cfg.DryRun)
	results, runDir, err := RunBatch(ctx, &cfg, hosts, secrets, markers, logger, redactor)
	if err != nil {
		logger.Error("run", "error", err)
		return 2
	}
	if err := WriteSummaryJSON(runDir, results); err != nil {
		logger.Warn("write summary", "error", err)
	}
	fmt.Printf("run artifacts: %s\n\n", runDir)
	return PrintSummary(os.Stdout, results)
}

func consoleCommand(args []string) int {
	fs := flag.NewFlagSet("console", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var csvPath, secretsPath, only, logDir, logLevel string
	var ipmiPort, vspPort int
	var consoleBackend, sshKnownHosts string
	var duration time.Duration
	var allowLoose bool

	fs.StringVar(&csvPath, "csv", envOr("CANVOS_BMC_CSV", ""), "inventory CSV")
	fs.StringVar(&secretsPath, "secrets", envOr("CANVOS_BMC_SECRETS", ""), "secrets file or directory")
	fs.StringVar(&only, "only", envOr("CANVOS_BMC_ONLY", ""), "comma-separated hostnames")
	fs.IntVar(&ipmiPort, "ipmi-port", envInt("CANVOS_BMC_IPMI_PORT", 623), "IPMI port")
	fs.DurationVar(&duration, "duration", envDuration("CANVOS_BMC_CONSOLE_DURATION", 2*time.Minute), "capture duration")
	fs.StringVar(&logDir, "log-dir", envOr("CANVOS_BMC_LOG_DIR", "./bmcprovision-runs"), "artifact directory")
	fs.StringVar(&consoleBackend, "console-backend", envOr("CANVOS_BMC_CONSOLE_BACKEND", "ipmi"), "console backend: ipmi or ilo-vsp")
	fs.IntVar(&vspPort, "vsp-port", envInt("CANVOS_BMC_VSP_PORT", 22), "iLO SSH port for VSP")
	fs.StringVar(&sshKnownHosts, "ssh-known-hosts", envOr("CANVOS_BMC_SSH_KNOWN_HOSTS", ""), "known_hosts for ilo-vsp")
	fs.BoolVar(&allowLoose, "allow-loose-secrets", envBool("CANVOS_BMC_ALLOW_LOOSE_SECRETS", false), "allow loose secret permissions")
	fs.StringVar(&logLevel, "log-level", envOr("CANVOS_BMC_LOG_LEVEL", "info"), "log level")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if csvPath == "" || secretsPath == "" {
		fmt.Fprintln(os.Stderr, "error: --csv and --secrets are required")
		return 2
	}
	if duration <= 0 {
		fmt.Fprintln(os.Stderr, "error: --duration must be positive")
		return 2
	}
	if !validConsoleBackend(consoleBackend) {
		fmt.Fprintf(os.Stderr, "error: unknown --console-backend %q (use ipmi or ilo-vsp)\n", consoleBackend)
		return 2
	}

	logger, err := newLogger(logLevel, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	redactor := NewRedactor()
	cfg := Config{IPMIPort: ipmiPort, ConsoleBackend: consoleBackend, VSPPort: vspPort, SSHKnownHosts: sshKnownHosts}
	hosts, _, err := LoadHosts(csvPath, &cfg)
	if err != nil {
		logger.Error("load CSV", "error", err)
		return 2
	}
	secrets, err := LoadSecrets(secretsPath, allowLoose)
	if err != nil {
		logger.Error("load secrets", "error", err)
		return 2
	}
	for _, s := range secrets {
		redactor.Add(s.Password)
	}
	hosts = FilterHosts(hosts, splitList(only))
	if len(hosts) == 0 {
		logger.Error("no hosts selected")
		return 2
	}

	base, err := createRunDir(filepath.Join(logDir, "console-probe"))
	if err != nil {
		logger.Error("create console probe directory", "error", err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	for _, h := range hosts {
		sec, ok := secrets[h.CredentialRef]
		if !ok {
			logger.Error("credential_ref not found", "host", h.Hostname, "ref", h.CredentialRef)
			continue
		}
		h.IPMIPort = ipmiPort
		hostDir := filepath.Join(base, safeName(h.Hostname))
		w, err := NewConsoleWatcher(h.Hostname, DefaultMarkers(), redactor, hostDir, logger.With("host", h.Hostname))
		if err != nil {
			logger.Error("console watcher", "host", h.Hostname, "error", err)
			continue
		}
		fmt.Printf("=== %s (%s), %s, log: %s\n", h.Hostname, h.Endpoint(), duration, w.LogPath())
		go drainConsoleEvents(w, logger.With("host", h.Hostname))
		sess := newConsoleSession(&cfg, h, sec, redactor, logger.With("host", h.Hostname))
		hostCtx, cancel := context.WithTimeout(ctx, duration)
		err = sess.Run(hostCtx, func(line string) {
			w.HandleLine(line)
			fmt.Println(redactor.Redact(sanitizeConsole(line)))
		})
		cancel()
		_ = w.Close()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", h.Hostname, err)
		}
	}
	return 0
}

func newLogger(level string, w *os.File) (*slog.Logger, error) {
	var lvl slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "", "info":
		lvl = slog.LevelInfo
	case "debug":
		lvl = slog.LevelDebug
	case "warn", "warning":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		return nil, fmt.Errorf("unknown log level %q", level)
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: lvl})), nil
}

func envOr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return b
}

func envInt(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return n
}

func envDuration(key string, def time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return d
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && aa == bb
}
