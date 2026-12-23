#!/usr/bin/env bash
#
# install-amdgpu-psp-firmware.sh
#
# Install the PSP 13.0.15 firmware blobs for AMD Instinct MI350P (PCI 1002:75a8)
# into an Ubuntu base image.
#
# WHY THIS EXISTS (AIL-1594)
# --------------------------
# Ubuntu 24.04's linux-firmware package (20240318 base) does not ship
# amdgpu/psp_13_0_15_sos.bin or amdgpu/psp_13_0_15_ta.bin, so the in-tree
# amdgpu driver fails GPU init on MI350P with:
#   Direct firmware load for amdgpu/psp_13_0_15_sos.bin failed with error -2
# Upstream added both files in linux-firmware commit
# 23e6cdf0409383e29d681c8c14cd6ffd0f394f02 ("amdgpu: add PSP 13.0.15 firmware",
# 2026-08-10). Install them from that pinned commit so the base image, installer
# ISO and installed OS all carry them without waiting on a distro update.
#
# Only the amdgpu driver reads these paths, so non-AMD (e.g. NVIDIA) systems are
# unaffected. The files land in /lib/firmware/amdgpu, which is on the kernel's
# default firmware search path, so no firmware_class.path change is needed.
#
set -euo pipefail

COMMIT="23e6cdf0409383e29d681c8c14cd6ffd0f394f02"
BASE_URL="https://git.kernel.org/pub/scm/linux/kernel/git/firmware/linux-firmware.git/plain/amdgpu"
DEST_DIR="/lib/firmware/amdgpu"

# filename:sha256 (blobs at COMMIT; hashes verified against upstream@COMMIT)
FILES=(
    "psp_13_0_15_sos.bin:3b28d53e75a88131155e3931378ac8434eca4880ada9211d3b4e8915b6289583"
    "psp_13_0_15_ta.bin:307637c780b5dafa0f87f68499c0cc054d08afba0eea9b4081541087419606ee"
)

log() { echo "[install-amdgpu-psp-firmware] $*"; }
die() { echo "[install-amdgpu-psp-firmware] ERROR: $*" >&2; exit 1; }

command -v curl >/dev/null 2>&1 || die "curl is required."
command -v sha256sum >/dev/null 2>&1 || die "sha256sum is required."

mkdir -p "${DEST_DIR}"
tmpdir="$(mktemp -d)"
trap 'rm -rf "${tmpdir}"' EXIT

for entry in "${FILES[@]}"; do
    name="${entry%%:*}"
    expected="${entry#*:}"
    dest="${DEST_DIR}/${name}"
    url="${BASE_URL}/${name}?id=${COMMIT}"

    if [ -f "${dest}" ] && [ "$(sha256sum "${dest}" | awk '{print $1}')" = "${expected}" ]; then
        log "${dest} already present with expected sha256; skipping."
        continue
    fi

    log "Downloading ${name} from linux-firmware@${COMMIT} ..."
    actual=""
    for attempt in 1 2 3; do
        rm -f "${tmpdir}/${name}"
        if curl -fsSL --proto '=https' --connect-timeout 15 --retry 3 --retry-delay 2 \
            -o "${tmpdir}/${name}" "${url}"; then
            actual="$(sha256sum "${tmpdir}/${name}" | awk '{print $1}')"
            if [ "${actual}" = "${expected}" ]; then
                break
            fi
            log "Attempt ${attempt}: ${name} sha256 mismatch (expected ${expected}, got ${actual})"
        else
            log "Attempt ${attempt}: download failed: ${url}"
        fi
        if [ "${attempt}" -lt 3 ]; then
            sleep 2
        fi
    done
    [ "${actual}" = "${expected}" ] \
        || die "could not fetch ${name} with expected sha256 ${expected} from ${url}"

    install -m 0644 "${tmpdir}/${name}" "${dest}"
    log "Installed ${dest} (${actual})"
done

log "Done. PSP 13.0.15 firmware is in ${DEST_DIR}."
