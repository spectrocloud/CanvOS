#!/usr/bin/env bash
#
# install-nvidia-drivers.sh
#
# Pre-install the NVIDIA data-center GPU driver and build its kernel modules
# INTO a CanvOS / Kairos Ubuntu base image, so that a node booted from the
# image can run the NVIDIA GPU Operator in a fully air-gapped environment
# WITHOUT any host-side network access and WITHOUT the operator's driver
# container.
#
# WHAT THIS COVERS (OS side only)
# -------------------------------
#   * build toolchain (gcc, make, dkms, kmod, libc headers)
#   * kernel headers that match the kernel shipped in the image
#     (delegated to scripts/install-kernel-headers.sh)
#   * the NVIDIA driver user-space + `nvidia-smi` (nvidia-utils-*-server on
#     branches before 590; libnvidia-compute on 590+)
#   * the NVIDIA kernel modules (nvidia, nvidia-uvm, nvidia-modeset,
#     nvidia-drm, nvidia-peermem) built with DKMS against the IMAGE kernel
#   * nouveau blacklist + nvidia module autoload + nvidia-persistenced
#   * nvidia kept out of the initrd (loads after switch-root via
#     /etc/modules-load.d/nvidia.conf; see section 12)
#   * nvidia-fabricmanager + libnvidia-nscq for HGX / NVSwitch systems
#     (HGX H100/H200, HGX B200, DGX, GB200) -- required for multi-GPU NVLink
#   * nvidia-imex for GB200 NVL72 multi-node NVLink Sharp (Blackwell)
#
# WHAT THIS DOES *NOT* COVER (ships as container images in your content bundle,
# deployed by the GPU Operator itself):
#   * nvidia-container-toolkit / runtime class
#   * k8s-device-plugin, gpu-feature-discovery, DCGM exporter, MIG manager, ...
#
# At Helm-install time you MUST tell the operator the driver is pre-installed:
#     --set driver.enabled=false
#   (and, if you also pre-install the toolkit below, --set toolkit.enabled=false)
#
# WHY THE DKMS DANCE
# ------------------
# In an Earthly/Docker build `uname -r` is the BUILD HOST kernel, not the kernel
# baked into the image. If we let apt/DKMS build "for the running kernel" the
# modules would target the wrong ABI (or fail). We therefore derive the target
# kernel from /lib/modules (the kernel that will actually boot) and force every
# DKMS build + module install + depmod against THAT kernel.
#
# CONNECTIVITY
# ------------
# This script runs at BUILD time, where the builder has internet. It bakes
# everything into the image. The resulting image needs no network at boot.
#
# TUNABLES (environment variables; all optional)
#   NVIDIA_DRIVER_BRANCH        Driver branch to install (e.g. 580, 595, 620).
#                               Default: 620  (GPU Operator 26.7.x)
#   NVIDIA_DRIVER_TYPE          "proprietary" | "open"   Default: open
#                               "open" is REQUIRED on Hopper (H100/H200) and
#                               Blackwell (RTX PRO 6000 Blackwell, B100, B200,
#                               GB200) — the closed modules fail with
#                               "RmInitAdapter (0x22:0x56:897)" on those GPUs
#                               and `nvidia-smi` reports "No devices were found".
#                               Also safe on Turing/Ampere/Ada. Override to
#                               "proprietary" only for pre-Turing hardware
#                               (Pascal/Volta).
#   NVIDIA_USE_CUDA_REPO        "true" to add developer.download.nvidia.com CUDA
#                               repo (recommended, has every -server branch).
#                               "false" to use only Ubuntu's own repos.
#                               Default: true
#   NVIDIA_INSTALL_FABRICMANAGER  "true" for NVSwitch/HGX boxes (H100/B200 HGX,
#                               DGX, GB200). Default: true. Harmless on non-
#                               NVSwitch hosts: the unit exits early and stays
#                               inactive; no restart loop, no kernel effect,
#                               ~60-90 MB image cost. Also installs the
#                               matching libnvidia-nscq-<branch> explicitly.
#                               See docs/nvidia-gpu-airgapped.md.
#   NVIDIA_INSTALL_IMEX         "true" to also install nvidia-imex-<branch>,
#                               the Internode Memory Exchange daemon required
#                               for GB200 NVL72 multi-node NVLink Sharp
#                               (Blackwell, driver 570+). Default: true.
#                               Harmless on non-NVL72 boxes: without
#                               /etc/nvidia-imex/nodes_config.cfg the daemon
#                               exits and the unit stays inactive. Best-effort
#                               -- skipped with a warning on branches that
#                               predate IMEX (pre-570).
#   NVIDIA_INSTALL_CONTAINER_TOOLKIT  "true" to ALSO pre-install
#                               nvidia-container-toolkit on the host (then set
#                               toolkit.enabled=false in the operator).
#                               Default: false (operator ships it)
#   NVIDIA_REBUILD_INITRD       "true" to rebuild the initrd so the nouveau
#                               blacklist and the nvidia omit take effect in
#                               early boot. Default: true
#   GPU_MODULE_SIGNING          required | off. Default: required. Secure Boot
#                               module signing (scripts/sign-kernel-modules.sh).
#                               required: every DKMS-built module under
#                               /lib/modules/<kver>/updates is signed with the MOK
#                               key (MOK_PRIV / MOK_DER, passed as Earthly secrets
#                               and never written into the image) and verified; the
#                               build FAILS if the key is absent, doesn't match the
#                               certificate, or any module ends up unsigned.
#                               off: unsigned modules, which Secure Boot rejects.
#   GPU_MODULE_SIGN_CERT_SHA256 Pin: SHA-256 of the signing certificate (DER). The
#                               build fails if MOK_DER is a different certificate.
#   GPU_MODULE_SIGNING_DEFERRED 1 = the Earthfile signs the modules in a separate,
#                               later RUN (the key is kept out of this one, which
#                               executes third-party package scripts), so this
#                               script neither needs nor uses the key.
#
set -u

log()  { echo "[install-nvidia-drivers] $*"; }
warn() { echo "[install-nvidia-drivers] WARNING: $*" >&2; }
die()  { echo "[install-nvidia-drivers] ERROR: $*" >&2; exit 1; }

# ---------------------------------------------------------------------------
# Config
# ---------------------------------------------------------------------------
NVIDIA_DRIVER_BRANCH="${NVIDIA_DRIVER_BRANCH:-620}"
NVIDIA_DRIVER_TYPE="${NVIDIA_DRIVER_TYPE:-open}"
NVIDIA_USE_CUDA_REPO="${NVIDIA_USE_CUDA_REPO:-true}"
NVIDIA_INSTALL_FABRICMANAGER="${NVIDIA_INSTALL_FABRICMANAGER:-true}"
NVIDIA_INSTALL_IMEX="${NVIDIA_INSTALL_IMEX:-true}"
NVIDIA_INSTALL_CONTAINER_TOOLKIT="${NVIDIA_INSTALL_CONTAINER_TOOLKIT:-false}"
NVIDIA_REBUILD_INITRD="${NVIDIA_REBUILD_INITRD:-true}"
GPU_MODULE_SIGNING="${GPU_MODULE_SIGNING:-required}"
case "${NVIDIA_DRIVER_BRANCH}" in
    ''|*[!0-9]*) die "NVIDIA_DRIVER_BRANCH must be a numeric driver branch (got: '${NVIDIA_DRIVER_BRANCH}')." ;;
esac
if [ "${NVIDIA_DRIVER_BRANCH}" -ge 590 ] && [ "${NVIDIA_USE_CUDA_REPO}" != "true" ]; then
    die "NVIDIA_DRIVER_BRANCH=${NVIDIA_DRIVER_BRANCH} requires NVIDIA_USE_CUDA_REPO=true; the CUDA repo provides the 590+ driver packages."
fi
case "${GPU_MODULE_SIGNING}" in
    required|off) ;;
    *) die "GPU_MODULE_SIGNING must be 'required' or 'off' (got: '${GPU_MODULE_SIGNING}')." ;;
esac

# Secure Boot module signing helper (shared with install-amdgpu-drivers.sh).
SIGN_HELPER=""
for _c in "${BASH_SOURCE[0]%/*}/sign-kernel-modules.sh" /tmp/sign-kernel-modules.sh; do
    [ -r "${_c}" ] && { SIGN_HELPER="${_c}"; break; }
done
if [ "${GPU_MODULE_SIGNING}" = "required" ] && [ "${GPU_MODULE_SIGNING_DEFERRED:-0}" = "1" ]; then
    log "Module signing deferred: the modules are signed by a later build step, not here."
elif [ "${GPU_MODULE_SIGNING}" = "required" ]; then
    # Fail before the long driver install, not after it.
    [ -n "${SIGN_HELPER}" ] || die "GPU_MODULE_SIGNING=required but sign-kernel-modules.sh was not found next to this script or in /tmp."
    bash "${SIGN_HELPER}" check-key \
        || die "GPU_MODULE_SIGNING=required but no usable signing key (MOK_PRIV / MOK_DER). \
Refusing to build NVIDIA modules that Secure Boot would reject."
else
    warn "GPU_MODULE_SIGNING=off: NVIDIA modules will be UNSIGNED and rejected under Secure Boot."
fi

export DEBIAN_FRONTEND=noninteractive

command -v apt-get >/dev/null 2>&1 || die "this script only supports apt-based (Ubuntu/Debian) images."

# ---------------------------------------------------------------------------
# 1. Identify the kernel shipped in the image (NOT the build host kernel)
# ---------------------------------------------------------------------------
KVER="$(printf '%s\n' /lib/modules/* 2>/dev/null | xargs -n1 basename 2>/dev/null | sort -V | tail -1)"
[ -n "${KVER}" ] || die "could not determine target kernel from /lib/modules."
log "Target (image) kernel: ${KVER}"
log "Driver branch: ${NVIDIA_DRIVER_BRANCH} (${NVIDIA_DRIVER_TYPE})"

# ---------------------------------------------------------------------------
# 2. Build toolchain
# ---------------------------------------------------------------------------
log "Installing build toolchain ..."
apt-get update || true
apt-get install -y --no-install-recommends \
    ca-certificates curl wget gnupg \
    build-essential gcc make \
    dkms kmod libc6-dev pkg-config \
    zstd xz-utils openssl \
    || die "failed to install build toolchain."

# ---------------------------------------------------------------------------
# 3. Kernel headers matching the image kernel
#    Reuse the repo's ABI-exact / snapshot-aware header installer if present.
# ---------------------------------------------------------------------------
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
HEADERS_HELPER=""
for cand in "${SCRIPT_DIR}/install-kernel-headers.sh" /tmp/install-kernel-headers.sh; do
    [ -r "${cand}" ] && { HEADERS_HELPER="${cand}"; break; }
done

if [ -n "${HEADERS_HELPER}" ]; then
    log "Installing kernel headers via ${HEADERS_HELPER} ..."
    bash "${HEADERS_HELPER}" || warn "kernel-headers helper returned non-zero; continuing."
else
    log "Header helper not found; attempting a direct header install ..."
    apt-get install -y "linux-headers-${KVER}" || \
        apt-get install -y linux-headers-generic || \
        warn "could not install linux-headers-${KVER}."
fi

# DKMS needs /lib/modules/<KVER>/build to point at the headers source tree.
if [ ! -e "/lib/modules/${KVER}/build" ]; then
    # Find the header tree that matches our kernel and symlink it.
    src="$(ls -d /usr/src/linux-headers-${KVER} 2>/dev/null | head -1)"
    if [ -n "${src}" ]; then
        ln -sfn "${src}" "/lib/modules/${KVER}/build"
        log "Linked /lib/modules/${KVER}/build -> ${src}"
    else
        warn "no /usr/src/linux-headers-${KVER}; DKMS build will likely fail."
    fi
fi

# ---------------------------------------------------------------------------
# 4. NVIDIA package repo (CUDA network repo — has every *-server branch)
# ---------------------------------------------------------------------------
if [ "${NVIDIA_USE_CUDA_REPO}" = "true" ]; then
    # Derive the CUDA repo "distro" tag from the image (e.g. 22.04 -> ubuntu2204)
    osid=""; osver=""
    if [ -r /etc/os-release ]; then
        # shellcheck disable=SC1091
        . /etc/os-release
        osid="${ID:-ubuntu}"
        osver="${VERSION_ID:-22.04}"
    fi
    distro="${osid}$(echo "${osver}" | tr -d '.')"   # ubuntu2204, ubuntu2004, ...
    case "$(uname -m)" in
        x86_64)  cudaarch="x86_64" ;;
        aarch64) cudaarch="sbsa"   ;;
        *)       cudaarch="x86_64" ;;
    esac
    repo_base="https://developer.download.nvidia.com/compute/cuda/repos/${distro}/${cudaarch}"
    log "Adding NVIDIA CUDA repo: ${repo_base}"
    if wget -qO /tmp/cuda-keyring.deb "${repo_base}/cuda-keyring_1.1-1_all.deb"; then
        dpkg -i /tmp/cuda-keyring.deb || warn "cuda-keyring install failed."
        rm -f /tmp/cuda-keyring.deb
        apt-get update || warn "apt-get update after adding CUDA repo failed."
    else
        warn "could not download cuda-keyring; falling back to Ubuntu repos."
    fi
fi

# ---------------------------------------------------------------------------
# 5. Choose driver packages
#    Headless packages (no Xorg / GUI). Branches up to 580 use versioned
#    package names and a separate nvidia-utils package for nvidia-smi. From
#    590 NVIDIA publishes unversioned packages and selects the branch with an
#    apt pin; nvidia-smi ships in libnvidia-compute, which headless pulls in.
# ---------------------------------------------------------------------------
if [ "${NVIDIA_DRIVER_BRANCH}" -ge 590 ]; then
    if [ "${NVIDIA_DRIVER_TYPE}" = "open" ]; then
        HEADLESS_PKG="nvidia-headless-open"
    else
        HEADLESS_PKG="nvidia-headless"
    fi
    PIN_PKG="nvidia-driver-pinning-${NVIDIA_DRIVER_BRANCH}"
    log "Installing NVIDIA driver packages: ${HEADLESS_PKG} (pinned to branch ${NVIDIA_DRIVER_BRANCH})"
    apt-get install -y --no-install-recommends "${PIN_PKG}" \
        || die "failed to install ${PIN_PKG} for branch ${NVIDIA_DRIVER_BRANCH}."
    apt-get install -y --no-install-recommends "${HEADLESS_PKG}" \
        || die "failed to install ${HEADLESS_PKG} for branch ${NVIDIA_DRIVER_BRANCH}."
    installed="$(dpkg-query -W -f '${Version}' "${HEADLESS_PKG}" 2>/dev/null)"
    case "${installed}" in
        "${NVIDIA_DRIVER_BRANCH}".*) ;;
        *) die "${HEADLESS_PKG} resolved to ${installed:-unknown}, expected branch ${NVIDIA_DRIVER_BRANCH}." ;;
    esac
else
    if [ "${NVIDIA_DRIVER_TYPE}" = "open" ]; then
        HEADLESS_PKG="nvidia-headless-${NVIDIA_DRIVER_BRANCH}-server-open"
    else
        HEADLESS_PKG="nvidia-headless-${NVIDIA_DRIVER_BRANCH}-server"
    fi
    UTILS_PKG="nvidia-utils-${NVIDIA_DRIVER_BRANCH}-server"

    log "Installing NVIDIA driver packages: ${HEADLESS_PKG} ${UTILS_PKG}"
    if ! apt-get install -y --no-install-recommends "${HEADLESS_PKG}" "${UTILS_PKG}"; then
        warn "'${HEADLESS_PKG}' not available; retrying with generic (non-server) branch."
        if [ "${NVIDIA_DRIVER_TYPE}" = "open" ]; then
            HEADLESS_PKG="nvidia-headless-${NVIDIA_DRIVER_BRANCH}-open"
        else
            HEADLESS_PKG="nvidia-headless-${NVIDIA_DRIVER_BRANCH}"
        fi
        UTILS_PKG="nvidia-utils-${NVIDIA_DRIVER_BRANCH}"
        apt-get install -y --no-install-recommends "${HEADLESS_PKG}" "${UTILS_PKG}" \
            || die "failed to install NVIDIA driver packages for branch ${NVIDIA_DRIVER_BRANCH}. \
Check available branches with: apt-cache search 'nvidia-headless-.*-server'"
    fi
fi

# ---------------------------------------------------------------------------
# 6. Build the DKMS modules against the IMAGE kernel (not the build host)
# ---------------------------------------------------------------------------
# The apt postinst runs `dkms autoinstall`, which only builds for kernels that
# have headers present -- i.e. our target kernel, since the build host kernel's
# headers are absent in the image. We still force it explicitly to be safe.
if command -v dkms >/dev/null 2>&1; then
    log "Building NVIDIA DKMS modules for kernel ${KVER} ..."
    # Explicitly (re)build every registered nvidia dkms module for the target.
    # `dkms status` output differs across versions:
    #   dkms 2.x: "nvidia, 580.159.03, 6.14.0-36-generic, x86_64: installed"
    #   dkms 3.x: "nvidia/580.159.03, 6.14.0-36-generic, x86_64: installed"
    # Extract the module name (up to the first , / or :) and the first
    # version-looking token, which works for both formats.
    dkms status 2>/dev/null | grep -i nvidia | while read -r line; do
        mod="$(printf '%s\n' "${line}" | sed -E 's/[,/:].*//' | tr -d ' ')"
        ver="$(printf '%s\n' "${line}" | grep -oE '[0-9]+\.[0-9]+[0-9.]*' | head -1)"
        case "${mod}" in nvidia*) ;; *) continue ;; esac
        [ -n "${mod}" ] && [ -n "${ver}" ] || continue
        log "  dkms install ${mod}/${ver} -k ${KVER}"
        dkms build   -m "${mod}" -v "${ver}" -k "${KVER}" 2>/dev/null || true
        dkms install -m "${mod}" -v "${ver}" -k "${KVER}" --force 2>/dev/null || true
    done
    # Belt-and-suspenders: try the autoinstaller pinned to the target kernel
    # (ignored gracefully by older dkms that lack the -k flag).
    dkms autoinstall -k "${KVER}" 2>/dev/null || true
    log "DKMS status:"; dkms status 2>/dev/null || true
else
    warn "dkms not found; relying on apt postinst build."
fi

# ---------------------------------------------------------------------------
# 7. Verify the modules actually landed in the image kernel's module tree
# ---------------------------------------------------------------------------
MODDIR="/lib/modules/${KVER}"
if ls "${MODDIR}"/updates/dkms/nvidia*.ko* >/dev/null 2>&1 || \
   ls "${MODDIR}"/kernel/drivers/video/nvidia*.ko* >/dev/null 2>&1 || \
   find "${MODDIR}" -name 'nvidia*.ko*' 2>/dev/null | grep -q .; then
    log "Verified: nvidia kernel modules present under ${MODDIR}."
    find "${MODDIR}" -name 'nvidia*.ko*' 2>/dev/null | sed 's/^/  /'
else
    die "no nvidia*.ko modules found under ${MODDIR} -- DKMS build did not \
produce modules for the image kernel. Check that linux-headers-${KVER} and a \
matching gcc are installed."
fi

# ---------------------------------------------------------------------------
# 7b. Secure Boot: sign every DKMS-built module (extract-sign-reinsert in place),
#     then verify. Runs before depmod / initrd so nothing downstream sees an
#     unsigned module. DKMS may already have signed with a throw-away key it
#     generated inside the container; that signature is replaced, because no
#     firmware trusts it.
# ---------------------------------------------------------------------------
if [ "${GPU_MODULE_SIGNING}" = "required" ] && [ "${GPU_MODULE_SIGNING_DEFERRED:-0}" != "1" ]; then
    log "Signing NVIDIA kernel modules for ${KVER} (Secure Boot) ..."
    if ! find "${MODDIR}/updates" -name 'nvidia*.ko*' 2>/dev/null | grep -q .; then
        find "${MODDIR}" -name 'nvidia*.ko*' 2>/dev/null | sed 's/^/    /' >&2
        die "no nvidia modules under ${MODDIR}/updates to sign. They came from somewhere \
other than DKMS, and only DKMS-built modules can be signed with our key."
    fi
    GPU_MODULE_SIGN_STATUS_FILE=/etc/canvos/gpu-module-signing.status \
        bash "${SIGN_HELPER}" sign "${KVER}" "${MODDIR}/updates" \
        || die "GPU MODULE SIGNING: FAILED (nvidia): signing the NVIDIA modules failed. Refusing to produce unsigned GPU modules."
    mkdir -p /etc/canvos
    bash "${SIGN_HELPER}" export-cert /etc/canvos/gpu-module-signer.der \
        || die "could not export the signing certificate."
    # Belt and braces: re-verify what is actually on disk, from the exported public cert only.
    GPU_MODULE_SIGN_CERT_FILE=/etc/canvos/gpu-module-signer.der \
        bash "${SIGN_HELPER}" verify "${MODDIR}/updates" \
        || die "post-sign verification of the NVIDIA modules failed."
fi

# ---------------------------------------------------------------------------
# 8. NVIDIA Fabric Manager + libnvidia-nscq + nvlsm (HGX / NVSwitch systems)
#    Required on HGX H100/H200, HGX B200, DGX, GB200 for multi-GPU NVLink.
#    libnvidia-nscq-<branch> is a fabricmanager dep and gets pulled in
#    transitively -- listed explicitly so the install fails loudly if the
#    CUDA repo ever drops the auto-dep.
#
#    NVIDIA 570+ ships the FM unit with ExecStart wrapped in
#    /usr/share/nvidia/fabricmanager/nvidia-fabricmanager-start.sh, which
#    probes `ibstat` (infiniband-diags) and `nvlsm` (NVIDIA Subnet Manager)
#    before invoking nv-fabricmanager -- needed so the NVLink subnet is up
#    on GB200 NVL72. Both binaries must be present or the unit dies:
#       "ibstat command not found! Please install ibstat."
#       "nvlsm command not found! Please install nvlsm."
#    Empirically the wrapper succeeds on standalone HGX topologies once
#    both are installed (verified on HGX with nvlsm 2025.10.14-1 from the
#    NVIDIA CUDA repo we already added in step 4), so we install them
#    alongside FM and let the vendor wrapper stay in charge.
#
#    Package sources: nvlsm ships in the CUDA repo under an unversioned
#    package name (not nvlsm-<branch>). infiniband-diags is Ubuntu-native.
#    On non-NVSwitch hosts nv-fabricmanager still exits "No NvSwitch found"
#    and the unit stays inactive; no kernel side effect, no restart loop.
# ---------------------------------------------------------------------------
if [ "${NVIDIA_INSTALL_FABRICMANAGER}" = "true" ]; then
    if [ "${NVIDIA_DRIVER_BRANCH}" -ge 590 ]; then
        # Ubuntu multiverse also publishes versioned nvidia-fabricmanager-<branch>
        # packages that shadow the CUDA repo's virtual names; the unversioned
        # CUDA names follow the branch pin instead.
        FM_PKG="nvidia-fabricmanager"
        NSCQ_PKG="libnvidia-nscq"
    else
        FM_PKG="nvidia-fabricmanager-${NVIDIA_DRIVER_BRANCH}"
        NSCQ_PKG="libnvidia-nscq-${NVIDIA_DRIVER_BRANCH}"
    fi
    log "Installing ${FM_PKG} + ${NSCQ_PKG} + nvlsm + infiniband-diags ..."
    if apt-get install -y --no-install-recommends \
            "${FM_PKG}" "${NSCQ_PKG}" nvlsm infiniband-diags; then
        systemctl enable nvidia-fabricmanager.service 2>/dev/null || true

        # --- ib_umad autoload for fabricmanager precheck --------------------
        # NVIDIA 570+ nvidia-fabricmanager-start.sh --mode precheck (invoked
        # by the systemd unit's ExecStartPre) takes the "Detected NVL5+
        # system" branch on HGX B200 / GB200 hardware and requires the
        # ib_umad kernel module to be loaded before nv-fabricmanager can
        # start -- the wrapper opens /dev/infiniband/umad* to send MADs to
        # the NVSwitch fabric (NVSwitch reuses the InfiniBand management-
        # datagram shape). Kairos edge images ship the module (it's in the
        # kernel-modules-extra set) but don't auto-load it, so precheck
        # dies with:
        #   Detected NVL5+ system
        #   Kernel module "ib_umad" has not been loaded,
        #     fabric manager cannot be started
        #   Please run "modprobe ib_umad" before starting fabric manager
        # Load it at boot so the service comes up on NVSwitch hardware
        # without any operator intervention. Verified live on 8x HGX B200
        # (driver 580.159.03): with this in place nvidia-fabricmanager.service
        # goes active in ~3s at boot and downstream nvidia-cuda-validator
        # exits 0 on the next GPU-operator reconcile.
        #
        # On non-NVSwitch hosts the module load costs ~10 KiB of RSS and has
        # no other side effect; fabricmanager still exits "No NvSwitch found"
        # and the unit stays inactive as before.
        cat > /etc/modules-load.d/nvidia-fabricmanager.conf <<'EOF'
# Managed by CanvOS install-nvidia-drivers.sh
# Required by nvidia-fabricmanager-start.sh --mode precheck on NVL5+
# systems (HGX B200, GB200) -- see /usr/bin/nvidia-fabricmanager-start.sh.
ib_umad
EOF
    else
        warn "could not install ${FM_PKG} / ${NSCQ_PKG} / nvlsm / infiniband-diags; skipping fabric manager."
    fi
fi

# ---------------------------------------------------------------------------
# 8b. NVIDIA IMEX -- Internode Memory Exchange daemon
#     Required for GB200 NVL72 multi-node NVLink Sharp (Blackwell, driver
#     570+). Not needed for single-node HGX B200 or HGX H100. Package is
#     part of the CUDA repo; older driver branches (pre-570) do not publish
#     it, so this is best-effort. On single-node boxes the daemon has no
#     /etc/nvidia-imex/nodes_config.cfg and exits cleanly -- unit stays
#     inactive, ~10-20 MB image cost.
# ---------------------------------------------------------------------------
if [ "${NVIDIA_INSTALL_IMEX}" = "true" ]; then
    if [ "${NVIDIA_DRIVER_BRANCH}" -ge 590 ]; then
        IMEX_PKG="nvidia-imex"
    else
        IMEX_PKG="nvidia-imex-${NVIDIA_DRIVER_BRANCH}"
    fi
    log "Installing ${IMEX_PKG} (GB200 NVL72 multi-node NVLink Sharp) ..."
    if apt-get install -y --no-install-recommends "${IMEX_PKG}"; then
        systemctl enable nvidia-imex.service 2>/dev/null || true
    else
        warn "${IMEX_PKG} not available (branch ${NVIDIA_DRIVER_BRANCH} may predate IMEX -- 570+ only). Skipping."
    fi
fi

# ---------------------------------------------------------------------------
# 9. Optional: nvidia-container-toolkit on the host
#    (default OFF -- the GPU Operator ships and configures the toolkit)
# ---------------------------------------------------------------------------
if [ "${NVIDIA_INSTALL_CONTAINER_TOOLKIT}" = "true" ]; then
    log "Installing nvidia-container-toolkit on host ..."
    install -d -m 0755 /usr/share/keyrings
    if curl -fsSL https://nvidia.github.io/libnvidia-container/gpgkey \
        | gpg --dearmor -o /usr/share/keyrings/nvidia-container-toolkit-keyring.gpg; then
        curl -fsSL https://nvidia.github.io/libnvidia-container/stable/deb/nvidia-container-toolkit.list \
            | sed 's#deb https://#deb [signed-by=/usr/share/keyrings/nvidia-container-toolkit-keyring.gpg] https://#g' \
            > /etc/apt/sources.list.d/nvidia-container-toolkit.list
        apt-get update && apt-get install -y --no-install-recommends nvidia-container-toolkit \
            || warn "nvidia-container-toolkit install failed."
    else
        warn "could not fetch nvidia-container-toolkit gpg key; skipping."
    fi
fi

# ---------------------------------------------------------------------------
# 10. Host module configuration: blacklist nouveau + autoload nvidia
# ---------------------------------------------------------------------------
log "Configuring nouveau blacklist and nvidia module autoload ..."
cat > /etc/modprobe.d/blacklist-nouveau.conf <<'EOF'
# Managed by CanvOS install-nvidia-drivers.sh
blacklist nouveau
blacklist lbm-nouveau
options nouveau modeset=0
alias nouveau off
alias lbm-nouveau off
EOF

cat > /etc/modules-load.d/nvidia.conf <<'EOF'
# Managed by CanvOS install-nvidia-drivers.sh
# Load the NVIDIA stack at boot so the GPU Operator sees a ready driver.
# nvidia_drm is intentionally omitted: it grabs KMS/DRM and on headless GPU
# nodes can wedge early boot. It loads on demand if anything wants it.
nvidia
nvidia_uvm
nvidia_modeset
EOF

# NVIDIA driver run-time module options recommended for datacenter use:
#   NVreg_OpenRmEnableUnsupportedGpus is only relevant for the open modules.
cat > /etc/modprobe.d/nvidia.conf <<'EOF'
# Managed by CanvOS install-nvidia-drivers.sh
options nvidia NVreg_PreserveVideoMemoryAllocations=1
EOF

# Enable the persistence daemon (recommended for datacenter GPUs).
systemctl enable nvidia-persistenced.service 2>/dev/null || true

# ---------------------------------------------------------------------------
# 11. depmod for the target kernel so modprobe can resolve nvidia at boot
# ---------------------------------------------------------------------------
log "Running depmod -a ${KVER} ..."
depmod -a "${KVER}" || warn "depmod reported an error."

# ---------------------------------------------------------------------------
# 12. Make sure the initrd honors the nouveau blacklist, does NOT ship
#     nouveau.ko, and does NOT ship the NVIDIA driver itself.
#
#     nouveau: the /etc/modprobe.d/blacklist-nouveau.conf we wrote above
#     lives on the rootfs and is only consulted AFTER switchroot; by then
#     nouveau has already been auto-loaded by initramfs udev on modern
#     NVIDIA data-center GPUs (Ada/Hopper/Blackwell), where nouveau's GSP-RM
#     support hangs on device init and stalls udev-settle forever.
#
#     nvidia: the image builds a generic initrd (hostonly="no"), so dracut's
#     kernel-modules-extra copies the DKMS modules from updates/dkms into it.
#     During initrd coldplug, udev auto-loads nvidia for every GPU
#     (80-drivers.rules kmod builtin). With driver branch 620 that load never
#     completes on B200: the udev workers stay stuck, the udev queue never
#     drains, systemd-udev-settle times out, and immucore / initrd.target
#     fail -> emergency mode (AIL-1718). The NVIDIA driver is not needed to
#     mount the rootfs; it loads after switch-root from
#     /etc/modules-load.d/nvidia.conf (and udev modalias autoload there),
#     where there is no udev-settle timeout pressure. This mirrors the
#     amdgpu omit in install-amdgpu-drivers.sh.
#
#     dracut matches each omit_drivers entry as an anchored regex against the
#     module name (underscores, not hyphens), so spell them nvidia_drm etc.
#
#     Fix: write dracut.conf.d snippets so BOTH this script's dracut rebuild
#     AND the later Earthfile-driven dracut rebuild produce an initrd that
#     (a) omits nouveau and nvidia entirely and (b) carries the modprobe
#     blacklist file, so initramfs modprobe honors it too.
# ---------------------------------------------------------------------------
mkdir -p /etc/dracut.conf.d
cat > /etc/dracut.conf.d/95-blacklist-nouveau.conf <<'EOF'
# Managed by CanvOS install-nvidia-drivers.sh
omit_drivers+=" nouveau lbm-nouveau "
install_items+=" /etc/modprobe.d/blacklist-nouveau.conf "
EOF

cat > /etc/dracut.conf.d/98-canvos-nvidia-omit.conf <<'EOF'
# Managed by CanvOS install-nvidia-drivers.sh
# Keep the NVIDIA stack OUT of the initrd. On multi-GPU Blackwell (B200) the
# 620 driver's init from initramfs udev stalls the udev queue past
# systemd-udev-settle's timeout -> emergency mode (AIL-1718). The driver is
# not needed to mount the rootfs; it loads after switch-root via
# /etc/modules-load.d/nvidia.conf and udev modalias autoload.
omit_drivers+=" nvidia nvidia_uvm nvidia_modeset nvidia_drm nvidia_peermem "
EOF

# ---------------------------------------------------------------------------
# 12b. Rebuild the initrd so the nouveau blacklist and nvidia omit apply in
#      early boot
# ---------------------------------------------------------------------------
if [ "${NVIDIA_REBUILD_INITRD}" = "true" ] && command -v dracut >/dev/null 2>&1; then
    log "Rebuilding initrd for ${KVER} (dracut) ..."
    if dracut -f "/boot/initrd-${KVER}" "${KVER}"; then
        ln -sf "initrd-${KVER}" /boot/initrd
    else
        warn "dracut initrd rebuild failed; nouveau blacklist still applies post-switchroot, nvidia may still be in the initrd."
    fi
elif [ "${NVIDIA_REBUILD_INITRD}" = "true" ] && command -v update-initramfs >/dev/null 2>&1; then
    log "Rebuilding initramfs for ${KVER} (update-initramfs) ..."
    update-initramfs -u -k "${KVER}" || warn "update-initramfs failed."
fi

# ---------------------------------------------------------------------------
# 13. Cleanup apt caches to keep the image lean
# ---------------------------------------------------------------------------
apt-get clean
rm -rf /var/lib/apt/lists/*

log "Done. NVIDIA driver ${NVIDIA_DRIVER_BRANCH} (${NVIDIA_DRIVER_TYPE}) baked in for kernel ${KVER}."
log "Reminder: install the GPU Operator with 'driver.enabled=false'."
if [ "${NVIDIA_INSTALL_CONTAINER_TOOLKIT}" = "true" ]; then
    log "Reminder: you pre-installed the container toolkit -> also set 'toolkit.enabled=false'."
fi
