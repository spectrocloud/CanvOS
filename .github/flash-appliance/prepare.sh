#!/usr/bin/env bash
set -euo pipefail

# Usage: prepare.sh <iso|userdata|templates>
# Builds per-machine preseeded template ISOs and a hosts.csv for the selected
# machines. Runs on the lab jumphost, where the ISO server and BMC network are.

STAGE="${1:?usage: prepare.sh <iso|userdata|templates>}"

: "${ISO_URL:?ISO_URL is required}"
: "${SELECTION:?SELECTION is required (machine id or all)}"
: "${CONFIG_FILE:?CONFIG_FILE is required}"
: "${WORK_DIR:?WORK_DIR is required}"

BMC_DIR="${BMC_DIR:-/home/ubuntu/bmcprov}"
BASE_CACHE="${BMC_DIR}/workflow-cache"
mkdir -p "$BASE_CACHE" "$WORK_DIR/templates"
chmod 700 "$WORK_DIR"

ISO_NAME="$(python3 - "$ISO_URL" <<'PY'
import sys
from urllib.parse import urlparse
from os.path import basename
print(basename(urlparse(sys.argv[1]).path))
PY
)"
[ -n "$ISO_NAME" ] || { echo "Cannot derive ISO file name from $ISO_URL" >&2; exit 1; }

find_iso() {
  for candidate in \
    "$BMC_DIR/template/$ISO_NAME" \
    "$BMC_DIR/iso/$ISO_NAME" \
    "$BASE_CACHE/$ISO_NAME"; do
    if [ -s "$candidate" ]; then
      echo "$candidate"
      return 0
    fi
  done
  return 1
}

resolve_iso() {
  local local_iso
  if local_iso="$(find_iso)"; then
    echo "$local_iso"
    return 0
  fi
  local dest="$BASE_CACHE/$ISO_NAME"
  echo "No local copy of $ISO_NAME; downloading $ISO_URL" >&2
  curl -fL --retry 3 --retry-delay 5 -o "$dest.part" "$ISO_URL" >&2
  mv "$dest.part" "$dest"
  echo "$dest"
}

case "$STAGE" in
  iso)
    BASE_ISO="$(resolve_iso)"
    echo "ISO: $BASE_ISO"
    ls -lh "$BASE_ISO"
    ;;

  userdata)
    : "${ADMIN_PASSWORD_HASH:?ADMIN_PASSWORD_HASH is required (repository secret FLASH_ADMIN_PASSWORD_HASH)}"
    BASE_ISO="$(resolve_iso)"
    xorriso -osirrox on -indev "$BASE_ISO" \
      -extract /files-iso/config.yaml "$WORK_DIR/base-config.yaml" >/dev/null 2>&1 \
      || { echo "ISO has no /files-iso/config.yaml: $BASE_ISO" >&2; exit 1; }

    python3 - "$CONFIG_FILE" "$SELECTION" "$WORK_DIR/selected.json" <<'PY'
import json, sys, yaml
cfg = yaml.safe_load(open(sys.argv[1]))
selection = sys.argv[2]
names = list(cfg["machines"].keys())
if selection == "all":
    selected = names
elif selection in cfg["machines"]:
    selected = [selection]
else:
    raise SystemExit(f"Unknown machine selection {selection!r}; choose one of {names} or all")
out = {"defaults": cfg.get("defaults", {}), "machines": {n: cfg["machines"][n] for n in selected}}
json.dump(out, open(sys.argv[3], "w"), indent=2)
print("Selected machines:", ", ".join(selected))
PY

    rm -f "$WORK_DIR/hosts.csv" "$WORK_DIR/plan.tsv"
    printf 'hostname,serial,bmc_host,bmc_port,credential_ref,model,wipe_disks,install_disk\n' > "$WORK_DIR/hosts.csv"

    python3 - "$WORK_DIR/selected.json" "$WORK_DIR/base-config.yaml" "$WORK_DIR" "$ADMIN_PASSWORD_HASH" <<'PY'
import csv, os, sys, yaml
sel = yaml.safe_load(open(sys.argv[1]))
base_path, work_dir, pw_hash = sys.argv[2], sys.argv[3], sys.argv[4]
defaults = sel.get("defaults", {})
admin_def = defaults.get("admin", {})

def pick(machine, key, fallback=None):
    if key in machine:
        return machine[key]
    return defaults.get(key, fallback)

hosts_rows = []
plan_rows = []
for machine_name, m in sel["machines"].items():
    if str(pick(m, "gpu_flavor", "nvidia")).lower() != "nvidia":
        raise SystemExit(f"{machine_name}: gpu_flavor {pick(m, 'gpu_flavor')} is not enabled yet")
    for req in ("hostname", "bmc_host", "install_disk", "nic1", "nic2"):
        if not m.get(req):
            raise SystemExit(f"{machine_name}: missing {req} in config")
    hostname = m["hostname"]
    d = yaml.safe_load(open(base_path))
    stylus = d.setdefault("stylus", {})
    stylus["installationMode"] = "airgap"
    stylus["includeTui"] = True
    site = stylus.setdefault("site", {})
    site["name"] = hostname
    site["hostName"] = hostname
    ntp = pick(m, "ntp_servers", "")
    if ntp:
        site["ntpServers"] = ntp
    net = site.setdefault("network", {})
    net["nameserver"] = pick(m, "dns_servers", "10.0.21.5 10.0.21.6")
    search = pick(m, "dns_search", "")
    if search:
        net["dnsSearch"] = [search] if isinstance(search, str) else list(search)
    interfaces = net.setdefault("interfaces", {})
    gateway = pick(m, "gateway")
    for key in ("nic1", "nic2"):
        nic = m[key]
        if not nic.get("name") or not nic.get("ipAddress"):
            raise SystemExit(f"{machine_name}: {key} needs name and ipAddress")
        interfaces[nic["name"]] = {
            "type": "static",
            "ipAddress": nic["ipAddress"],
            "gateway": nic.get("gateway", gateway),
            "nameserver": nic.get("nameserver", ""),
        }
    admin = dict(admin_def)
    admin.update(m.get("admin", {}))
    username = admin.get("username", "admin")
    site.setdefault("users", {})[username] = {
        "username": username,
        "passwd": pw_hash,
        "homedir": admin.get("homedir", f"/home/{username}"),
        "groups": admin.get("groups", ["admin"]),
        "passwordExpiry": admin.get("password_expiry", ""),
        "password_expiry": admin.get("password_expiry", ""),
        "expire": admin.get("expire", admin.get("password_expiry", "")),
    }
    cfg_out = os.path.join(work_dir, f"config-{machine_name}.yaml")
    yaml.safe_dump(d, open(cfg_out, "w"), sort_keys=False)
    template = os.path.join(work_dir, "templates", f"{machine_name}.iso")
    plan_rows.append((machine_name, hostname, template, cfg_out))
    port = pick(m, "bmc_port", 443)
    hosts_rows.append([
        hostname, m.get("serial", ""), m["bmc_host"], str(port),
        pick(m, "credential_ref", "lab-bmc"), pick(m, "model", ""),
        str(pick(m, "wipe_disks", "yes")).lower(), m["install_disk"],
    ])

with open(os.path.join(work_dir, "hosts.csv"), "a", newline="") as f:
    csv.writer(f).writerows(hosts_rows)
with open(os.path.join(work_dir, "plan.tsv"), "w") as f:
    for row in plan_rows:
        f.write("\t".join(row) + "\n")
PY

    echo "Hosts CSV:"
    cat "$WORK_DIR/hosts.csv"
    echo "Per-machine userdata configs:"
    for cfg in "$WORK_DIR"/config-*.yaml; do
      echo "--- $cfg"
      grep -n -A20 'site:' "$cfg" | head -30
    done
    ;;

  templates)
    BASE_ISO="$(resolve_iso)"
    while IFS=$'\t' read -r machine host template cfg; do
      echo "::group::Build template for $machine ($host)"
      rm -f "$template"
      xorriso -indev "$BASE_ISO" -outdev "$template" \
        -map "$cfg" /files-iso/config.yaml \
        -boot_image any replay
      test -s "$template"
      ls -lh "$template"
      echo "::endgroup::"
    done < "$WORK_DIR/plan.tsv"
    ;;

  *)
    echo "Usage: prepare.sh <iso|userdata|templates>" >&2
    exit 2
    ;;
esac
