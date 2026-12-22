# bmcprovision

`bmcprovision` is a Linux-run Redfish virtual-media provisioner for Palette Edge
installer ISOs. It reads a CSV, connects to each BMC, mounts the ISO as virtual
media, sets a one-time UEFI CD boot, captures the serial console, waits for
install and registration markers, detaches the media, restores the original boot
configuration, and writes per-host results.

This is the non-PXE path. The PXE/iPXE mechanism is a separate option and is not
implemented here.

Status: v0.1, first working version. Validate on one R670 before running a batch.

## Build

From `internal/`:

```bash
go build -o bin/bmcprovision ./cmd/bmcprovision
```

Cross-compile a static Linux binary:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w" -o bin/bmcprovision-linux-amd64 ./cmd/bmcprovision
```

Or run `cmd/bmcprovision/build.sh`.

Or build through the repo's Earthly target:

```bash
earthly +internal-bmcprovision
# artifact: ./build/bmcprovision
```

The host running the binary needs:

- Network access to the BMC management addresses over IPv4 or IPv6.
- `ipmitool` in `PATH` for SOL capture. Use `--no-console` if it is unavailable.
- An HTTP(S) file server the BMC can reach, serving the ISO.

## Quick start

```bash
cp examples/hosts.csv ./hosts.csv
cp examples/secrets.yaml ./secrets.yaml
chmod 600 ./secrets.yaml
# edit hosts.csv: BMC addresses, serials, credential_ref values
# edit secrets.yaml: usernames, password_env variables, optional tls_sha256

export CANVOS_BMC_CSV=./hosts.csv
export CANVOS_BMC_SECRETS=./secrets.yaml
export CANVOS_BMC_ISO=https://repo.site1.example/edge/1.2.3/edge-installer.iso
export BMC_PASSWORD_SITE1_01='...'
export BMC_PASSWORD_SITE1_02='...'

# Read-only connectivity and identity check
bmcprovision preflight

# Also prove the BMC can fetch the ISO and mount it, without booting
bmcprovision preflight --test-media

# One host first
bmcprovision run --only tmo-site1-r670-01

# Whole batch, then retry failures
bmcprovision run --concurrency 2
bmcprovision run --retry-failed
```

Every flag also has an environment variable, shown in `bmcprovision help`.

## Sharing with a team

Run `cmd/bmcprovision/package.sh` to produce a self-contained bundle:

```bash
./package.sh
# dist/bmcprovision-0.1.0-linux-amd64.tar.gz
# dist/bmcprovision-0.1.0-linux-amd64.tar.gz.sha256
```

The tarball holds the static Linux amd64 binary, this README, `RUNBOOK.md`, and
the example files. The stripped binary is about 6.9 MiB (2.9 MiB compressed).
There are no shared-library dependencies. The only external runtime tool is
`ipmitool`, needed for SOL capture.

Operators should start with `RUNBOOK.md`. It has the step-by-step sequence:
preflight, media test, one-host run, batch, and retry, plus a troubleshooting
table.

## Inventory CSV

The CSV has one row per server. Credentials are never in the CSV.

```csv
hostname,serial,bmc_host,bmc_port,credential_ref,model,iso_url,boot_mode,sol_enabled,sol_baud,nic_mac,wipe_disks,install_disk
tmo-site1-r670-01,7XK2Y93,fd00:10:20::15,443,site1-bmc-01,PowerEdge R670,,uefi,true,115200,aa:bb:cc:dd:ee:01,yes,/dev/disk/by-id/nvme-Dell_BOSS-N1_CN0ABC123
tmo-site1-r670-02,7XK2Y94,[fd00:10:20::16]:443,443,site1-bmc-02,PowerEdge R670,,uefi,true,115200,aa:bb:cc:dd:ee:02,no,/dev/sda
```

| Column | Required | Notes |
|---|---|---|
| `hostname` | yes | Unique. Also used as the artifact directory name. |
| `serial` | strongly recommended | Verified against the BMC before any change. A mismatch aborts the host. |
| `bmc_host` | yes | Bare IPv4, bare IPv6, `[v6]:port`, FQDN, or an `https://` URL. Aliases: `bmc_ip`, `bmc_address`, `idrac`, `bmc_url`. |
| `bmc_port` | no | Default 443. |
| `credential_ref` | yes | Key into the secrets file or directory. |
| `model` | no | Substring check against the BMC model. |
| `iso_url` | no | Per-host override of `--iso`. If no row sets it, pass `--iso`. |
| `boot_mode` | no | `uefi` (default) or `legacy`. |
| `sol_enabled` | no | Default true. |
| `sol_baud` | no | Default 115200. Must match the BMC/iDRAC SOL setting. |
| `bmc_tls_sha256` | no | Per-host certificate pin. Overrides the global pin. |
| `ipmi_port` | no | Default 623. |
| `timeout_min` | no | Per-host timeout. Defaults to `--timeout` (90m). |
| `skip` | no | Exclude the row from the batch. |
| `nic_mac` | no | Reserved for the PXE path and reporting. |
| `wipe_disks` | no | Default `yes`: wipe every local disk before install. `no` keeps the other disks. Needs `--iso-template`. Aliases: `wipe_all_disks`, `wipe`. |
| `install_disk` | no | OS disk as a `/dev` path, for example `/dev/sda`, `/dev/nvme0n1` or `/dev/disk/by-id/<id>`. Only letters, digits, `_` and `-` are allowed in each path segment. Empty lets the installer pick the largest disk. Needs `--iso-template`. Aliases: `os_disk`, `target_disk`. |
| `site`, `rack`, `notes` | no | Reporting only. |

Unknown columns produce a warning. Duplicate hostnames or serials are rejected.

## Credentials

Use a single YAML/JSON file with a `profiles` map, or a directory with one file
per profile. Files must be mode `0600` (or pass `--allow-loose-secrets` in a lab).

File form:

```yaml
profiles:
  site1-bmc-01:
    username: svc-canvos-provision
    password_env: BMC_PASSWORD_SITE1_01
  site1-bmc-02:
    username: svc-canvos-provision
    password_file: /run/secrets/bmc-site1-02
    tls_sha256: "0011223344556677889900112233445566778899001122334455667788990011"
```

Directory form:

```text
secrets/
  site1-bmc-01.yaml
  site1-bmc-02.yaml
```

Each file uses the profile fields directly:

```yaml
username: svc-canvos-provision
password_env: BMC_PASSWORD_SITE1_01
```

Each profile sets exactly one of `password`, `password_env`, or `password_file`.
`tls_sha256` and `insecure` are optional per profile.

Passwords are held in memory only. They are not written to the CSV, run
manifest, results, reports, or logs. The tool redacts known secret values,
`Authorization`/`X-Auth-Token`, password-shaped key/value pairs, URL userinfo,
and token query parameters.

Authentication failures are terminal for that host and are not retried, to avoid
iDRAC account lockout. Connection and 5xx failures are retried by the normal
per-host flow.

## Console capture and install status

Redfish does not stream the console. `bmcprovision` uses `ipmitool` IPMI over LAN
(SOL) and writes:

- `sol.log` with UTC timestamps.
- `events.jsonl` with marker matches.
- `report.json` with the final state and error.

Markers are matched against normalized console text. The built-in set covers
boot, installer start, install progress, install complete, reboot, disk boot,
registration mode, kernel panic, dracut/mount failures, boot failures,
immucore/sysroot failures, and emergency mode. Override them with `--markers`.

The CanvOS UEFI GRUB entry sets:

```text
console=ttyS0,115200n8 console=tty0
```

Kernel output reaches SOL. Userspace output follows the last `console=`, which
is `tty0` in this entry, so the registration UI may not appear on serial. Validate
this on the R670. If it does not, either:

- run with `--require-registration=false` and accept `success_unverified` after
  the install-complete marker, or
- build an ISO variant with `console=ttyS0,115200n8` last, or
- add an in-band first-boot callback/report to the image.

The tool starts SOL before the reset and reconnects if the stream drops during
reboot. Only one SOL session is allowed per host; a session left open by a human
will cause a clear error.

## TLS and IPv6

- TLS verification is on by default. Use `--ca-bundle` for a site CA.
- For self-signed iDRAC certificates, use `--tls-fingerprint` or a per-host
  `bmc_tls_sha256`/`tls_sha256`. Pinning replaces hostname verification and still
  checks the leaf certificate SHA-256.
- `--insecure` exists for lab use only and prints a warning.
- IPv6 literals are bracketed automatically: `fd00::15` becomes
  `https://[fd00::15]:443`. Link-local addresses with a zone become
  `https://[fe80::15%25eth0]:443`.
- The tool does not configure the BMC network. The ISO server must be reachable
  from the BMC management interface.

## Results and retry

Each run writes `runs/<run-id>/results.csv`, `summary.json`, and per-host
directories containing `sol.log`, `events.jsonl`, `report.json`,
`preflight.json`, and `redfish-logs.json`.

Statuses:

- `success`: registration marker observed.
- `success_unverified`: install completed and the host was returned to disk, but
  registration was not verified (`--require-registration=false`).
- `preflight_ok`: dry-run/preflight only.
- `failed`: a step failed, a failure marker matched, or a timeout occurred.
- `unknown`: the result could not be determined.
- `skipped`: row has `skip=true`.

Retry failed and unknown rows from the most recent results:

```bash
bmcprovision run --retry-failed
```

If `--results` points at an existing file, the retry reads it and writes the new
run to a fresh `runs/<run-id>/results.csv` instead of overwriting the input.

## Safety model

- Serial and optional model checks happen before any change.
- The original boot override is saved and restored.
- Media is inserted with write protection and ejected after install/failure.
- A one-time (`Once`) CD boot override is used, never a permanent BIOS change.
- If the host is off, the tool powers it on; if it is on, it forces a restart.
- On failure, the tool still attempts to eject media and restore boot, but leaves
  the host power state alone unless the install had completed.

## Known limitations

- Virtual media must be licensed on the iDRAC. `--test-media` is the
  non-destructive capability and reachability test: it inserts, polls, and ejects
  without changing boot or power state.
- The registration markers are heuristics until validated on the real ISO. Keep
  the raw `sol.log`.
- No PXE/iPXE transport in this version.
- `wipe_disks` and `install_disk` need `--iso-template`: the tool builds one ISO
  per host with `xorriso`, so the tool host needs `xorriso` and about 2 GB of
  free space per concurrent host in `--iso-dir`.
- `ipmitool` is an external dependency. A native Go SOL backend can replace it
  later without changing the state machine.
