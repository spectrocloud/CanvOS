# bmcprovision runbook

This is the operator-facing runbook for the non-PXE Redfish virtual-media path.
The full reference is in `README.md`.

## What to hand to the team

Build a shareable bundle with:

```bash
./package.sh
```

Output:

```text
dist/bmcprovision-0.1.0-linux-amd64.tar.gz
dist/bmcprovision-0.1.0-linux-amd64.tar.gz.sha256
```

The tarball contains:

```text
bmcprovision-0.1.0-linux-amd64/
  bmcprovision          # static Linux amd64 binary
  README.md
  RUNBOOK.md
  examples/hosts.csv
  examples/secrets.yaml
  examples/markers.yaml
```

Approximate sizes:

| Build | Size |
|---|---|
| Linux amd64, stripped static (`build.sh`/`package.sh`) | 6.9 MiB |
| The same binary gzipped | 2.8 MiB |
| Linux arm64, stripped static | 6.5 MiB |
| Unstripped developer build | 9.6 MiB |

The binary has no runtime library dependencies. The only external runtime tool
is `ipmitool` for SOL capture.

## Prerequisites

On the Linux box that runs the tool:

- Network route to every BMC management address, over IPv4 or IPv6.
- `ipmitool` installed, for console capture. `--no-console` works without it.
- An HTTP(S) file server reachable from the BMC management network, serving the
  installer ISO.
- Read/write BMC accounts. iDRAC virtual media must be licensed.
- A shell with the CSV and secrets files available locally.

Check `ipmitool`:

```bash
ipmitool -V
```

## 1. Create the inventory CSV

Copy the example and edit it:

```bash
cp examples/hosts.csv hosts.csv
```

Minimal columns:

```csv
hostname,serial,bmc_host,credential_ref
r670-01,7XK2Y93,fd00:10:20::15,site1-bmc-01
r670-02,7XK2Y94,[fd00:10:20::16]:443,site1-bmc-02
```

Useful additional columns:

```csv
hostname,serial,bmc_host,bmc_port,credential_ref,model,iso_url,boot_mode,sol_enabled,sol_baud,timeout_min
r670-01,7XK2Y93,fd00:10:20::15,443,site1-bmc-01,PowerEdge R670,,uefi,true,115200,90
```

The `serial` check is your safety net. If the BMC reports a different serial,
the tool refuses to touch that host.

### Disk wipe and OS disk

Two optional columns control the install target:

```csv
hostname,serial,bmc_host,credential_ref,wipe_disks,install_disk
r670-01,7XK2Y93,fd00:10:20::15,site1-bmc-01,yes,/dev/disk/by-id/nvme-Dell_BOSS-N1_CN0ABC123
r670-02,7XK2Y94,fd00:10:20::16,site1-bmc-02,no,/dev/sda
```

- `wipe_disks`: `yes` (default when blank) wipes every local disk before the
  installer partitions. `no` leaves other disks alone. If an old Palette/Kairos
  install remains on another disk, its `COS_*` labels can make GRUB boot the
  wrong disk, so only use `no` on hosts with data you must keep.
- `install_disk`: the OS disk as a `/dev` path. It goes straight into the
  Kairos `install.device` setting.
  - `/dev/sda` or `/dev/nvme0n1` work, but kernel names can change between
    boots. On the HPE DL380a lab box the NS204i boot device moved between
    `nvme0n1`, `nvme1n1` and `nvme4n1` across reboots.
  - `/dev/disk/by-id/<id>` is stable and preferred. Find it once from any Linux
    boot on the server with `ls -l /dev/disk/by-id/`, for example
    `/dev/disk/by-id/nvme-HPE_NS204i-u_Gen11_Boot_Controller_PYWWC0A6KLT0VJ`.
  - Kairos rejects path segments with characters other than letters, digits,
    `_` and `-`, so `nvme-eui.<hex>` style links cannot be used. Pick the
    model and serial link instead.
  - blank lets the installer pick the largest disk

The live installer logs `bmcprovision: installing to /dev/<name> (...)` on serial
with size, model and serial before the wipe. If the path is not a whole disk on
that host, it prints `bmcprovision: ERROR install disk ...` with the disk list
and powers off before any wipe or partition.

These columns need a per-host ISO, so pass a local template ISO, the directory
your ISO web server serves, and its URL as the BMC sees it:

```bash
--iso-template ./palette-edge-installer.iso \
--iso-dir /srv/iso \
--iso-base-url https://10.0.21.100:18443
```

The tool writes `bmcprov-<run-id>-<host>.iso` into `--iso-dir`, uses it for that
host, and deletes it after the run unless `--keep-iso` is set. Each ISO is about
2 GB, so plan free space for `--concurrency` hosts. The rendered installer config
is saved as `install-config.yaml` in the host's run directory.

`bmc_host` accepts:

- `10.20.30.40`
- `fd00:10:20::15`
- `[fd00:10:20::15]:443`
- `idrac-01.example.com`
- `https://idrac-01.example.com`

Do not put passwords in the CSV.

## 2. Create the credentials file

Copy the example and edit it:

```bash
cp examples/secrets.yaml secrets.yaml
chmod 600 secrets.yaml
```

File form:

```yaml
profiles:
  site1-bmc-01:
    username: svc-canvos-provision
    password_env: BMC_PASSWORD_SITE1_01
  site1-bmc-02:
    username: svc-canvos-provision
    password_file: /run/secrets/bmc-site1-02
    # optional self-signed iDRAC leaf certificate pin
    # tls_sha256: "..."
```

Each profile sets exactly one of `password`, `password_env`, or `password_file`.
The tool exits if the file is readable by group or others; use
`--allow-loose-secrets` only in a lab.

## 3. Set the run parameters

Environment variables:

```bash
export CANVOS_BMC_CSV=./hosts.csv
export CANVOS_BMC_SECRETS=./secrets.yaml
export CANVOS_BMC_ISO=https://repo.site1.example/edge/1.2.3/edge-installer.iso
export BMC_PASSWORD_SITE1_01='...'
export BMC_PASSWORD_SITE1_02='...'
```

Equivalent flags:

```bash
./bmcprovision run \
  --csv ./hosts.csv \
  --secrets ./secrets.yaml \
  --iso https://repo.site1.example/edge/1.2.3/edge-installer.iso
```

If every CSV row has an `iso_url`, `--iso` is optional. With `--iso-template`,
`--iso` and `iso_url` are not used.

For a self-signed BMC certificate, use one of:

```bash
--tls-fingerprint <sha256>
--ca-bundle site-ca.pem
```

`--insecure` is lab-only and prints a warning.

## 4. Preflight without changing anything

```bash
./bmcprovision preflight
```

This connects, logs in, reads the system, checks the serial and model, finds the
virtual media device, and records the current boot configuration. It does not
insert media, change boot, or reset power.

Expected summary:

```text
HOST       STATUS        STATE       VERIFIED  DURATION  ERROR
r670-01    preflight_ok  preflight   false     3s
```

## 5. Prove the BMC can fetch the ISO

```bash
./bmcprovision preflight --test-media
```

This inserts the ISO as virtual media, polls until the BMC reports it inserted
and connected, then ejects it. It does not change boot or power. This is the
non-destructive check for:

- iDRAC virtual-media licensing.
- BMC-to-ISO network reachability.
- ISO URL scheme and TLS acceptance.
- Virtual media already in use by someone else.

If this fails, do not start an install batch.

## 6. Validate the console and markers on one host

```bash
./bmcprovision console --only r670-01 --duration 5m
```

This streams SOL to stdout and writes `sol.log` and `events.jsonl`. Boot the
installer manually or during the first `run` and watch which markers fire.

The CanvOS UEFI GRUB entry uses:

```text
console=ttyS0,115200n8 console=tty0
```

Kernel output reaches SOL. The registration TUI renders on `tty7`, not the
serial console. Success detection uses two markers: `registration_entry` sees
the installed-disk GRUB menu show the `Palette eXtended Kubernetes Edge
Registration` entry (treated as install complete), and `registration_ready`
requires a serial line with `IP Address: <ipv4>` and an `(F2) Customize` or
`press F2 to configure` prompt. The ISO's palette-tui drop-in mirrors that line
to `ttyS0`. If it never appears, tune `--markers` or run with
`--require-registration=false`.

## 7. Run one host end to end

```bash
./bmcprovision run --only r670-01
```

The flow is:

```text
login -> serial/model check -> insert ISO -> one-time CD boot -> reset
      -> SOL capture -> install -> registration marker
      -> eject media -> restore boot -> summary
```

Artifacts are under `bmcprovision-runs/<run-id>/r670-01/`:

```text
sol.log            raw serial console, UTC timestamps
events.jsonl       marker matches and state transitions
preflight.json     BMC identity, power, media, boot state
report.json        final status, state, error, timings
redfish-logs.json  SEL/Lifecycle entries, written on failure
```

## 8. Run the batch and retry failures

```bash
./bmcprovision run --concurrency 2
```

Keep concurrency low until the BMC network and ISO server are measured. Two or
three parallel installs can saturate a management link.

Retry only failed and unknown hosts:

```bash
./bmcprovision run --retry-failed
```

The retry reads the most recent `results.csv`, selects `failed` and `unknown`,
and writes a fresh run directory. To include unverified successes:

```bash
./bmcprovision run --retry-failed --retry-status failed,unknown,success_unverified
```

## Status meanings

| Status | Meaning |
|---|---|
| `success` | Install completed and the registration marker was observed. |
| `success_unverified` | Install completed and the host was returned to disk, but registration was not verified. |
| `preflight_ok` | Read-only preflight, or `--test-media` insert/eject, succeeded. |
| `failed` | A step failed, a failure marker matched, or a timeout occurred. |
| `unknown` | The result could not be determined, often after a tool crash or BMC loss. |
| `skipped` | CSV row has `skip=true`. |

Exit code is `0` when every selected host is success, success_unverified,
preflight_ok, or skipped. It is `1` if any host is failed or unknown. It is `2`
for argument, CSV, or secrets errors.

## Troubleshooting

| Symptom | Check |
|---|---|
| `x509: certificate signed by unknown authority` | Use `--ca-bundle` or a per-host `tls_sha256` pin. Do not default to `--insecure`. |
| `certificate fingerprint mismatch` | The iDRAC certificate changed. Confirm the new fingerprint and update the pin intentionally. |
| `insert virtual media` fails | Run `preflight --test-media`. Check iDRAC virtual-media license, ISO reachability from the BMC, URL scheme, and whether another console session holds the media. |
| `virtual media did not report Inserted=true` | The BMC accepted the action but cannot fetch the ISO. Check firewall, DNS, IPv6 route, and HTTP Range support on the ISO server. |
| `SOL authentication failed` | IPMI over LAN may be disabled, or the account lacks IPMI privilege. Check iDRAC settings and the account role. |
| `another SOL session is already active` | Close the iDRAC web console or another `ipmitool sol activate`, then retry. |
| `ipmitool not found in PATH` | Install `ipmitool`, or use `--no-console` with `--require-registration=false`. |
| Registration never appears | Confirm the registration UI writes to `ttyS0`. Use `console` to inspect raw output, tune `--markers`, or accept `success_unverified`. |
| `bmcprovision: ERROR install disk ... is not a disk on this host` | The `install_disk` path does not exist or is a partition. `sol.log` lists the disks. Fix the CSV and retry. |
| Installer exits early, `sol.log` shows `install.device: Does not match pattern` | `install_disk` has characters Kairos rejects. Use a `/dev/disk/by-id/` link made of letters, digits, `_` and `-`. |
| `xorriso not found in PATH` | Install `xorriso` on the tool host, or drop `--iso-template` and use a prebuilt `--iso`. |
| `serial mismatch` | The CSV row points at the wrong BMC or the serial is stale. Fix the CSV; do not bypass the check. |
| Account locked out | Do not retry 401s. Unlock the iDRAC account, fix the secret, then retry. |

## Safety notes

- Use a one-time boot override. The tool never makes a permanent BIOS boot-order
  change.
- The original boot override is restored after success or failure.
- Media is write-protected and ejected after the run.
- The serial check runs before any change.
- On failure, the tool attempts eject and boot restore, then leaves the host
  power state alone.
- Logs can contain cloud-init output. Run directories are `0700` and files are
  `0600`; secrets are redacted, but treat the logs as sensitive.
