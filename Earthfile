VERSION --arg-scope-and-set --shell-out-anywhere 0.6
ARG TARGETOS
ARG TARGETARCH

# Default image repositories used in the builds.
ARG SPECTRO_PUB_REPO=us-docker.pkg.dev/palette-images
ARG BUILDER_3RDPARTY_VERSION=4.8
ARG SPECTRO_THIRD_PARTY_IMAGE=us-docker.pkg.dev/palette-images/third-party/spectro-third-party:$BUILDER_3RDPARTY_VERSION
ARG ALPINE_TAG=3.20
ARG ALPINE_IMG=$SPECTRO_PUB_REPO/edge/canvos/alpine:$ALPINE_TAG
FROM $ALPINE_IMG

ARG FIPS_ENABLED=false
IF [ "$FIPS_ENABLED" = "true" ] && [ "$SPECTRO_PUB_REPO" = "us-docker.pkg.dev/palette-images" ]
    LET SPECTRO_PUB_REPO=us-docker.pkg.dev/palette-images-fips
    LET ALPINE_IMG=$SPECTRO_PUB_REPO/edge/canvos/alpine:$ALPINE_TAG
END

ARG SPECTRO_LUET_REPO=us-docker.pkg.dev/palette-images/edge
ARG KAIROS_BASE_IMAGE_URL=$SPECTRO_PUB_REPO/edge

# Spectro Cloud and Kairos tags.
ARG PE_VERSION=v4.10.0-rc.2
ARG KAIROS_VERSION=v4.1.2
# Version component of the base image tags produced by .github/workflows/base-images.yaml.
# Those images are tagged with the kairos-init version, so this must track the
# kairos_init_image input of that workflow — NOT KAIROS_VERSION.
ARG KAIROS_INIT_VERSION=v0.17.1
ARG BASE_IMAGE_SUFFIX=-r1
ARG K3S_FLAVOR_TAG=k3s1
ARG RKE2_FLAVOR_TAG=rke2r1
ARG BASE_IMAGE_URL=quay.io/kairos
# v0.26.2: hybrid MBR+GPT ISO (ESXi/OVMF/SuperMicro BMC) + gcdx64.efi.signed
# (kairos-sdk v0.25.2). Kairos upstream: AuroraBoot#713, kairos-sdk#0.25.2.
ARG AURORABOOT_VERSION=v0.26.2
ARG AURORABOOT_IMAGE=quay.io/kairos/auroraboot:$AURORABOOT_VERSION
ARG K3S_PROVIDER_VERSION=v4.10.12
ARG KUBEADM_PROVIDER_VERSION=v4.10.13
ARG RKE2_PROVIDER_VERSION=v4.10.11
ARG NODEADM_PROVIDER_VERSION=v4.10.8
ARG CANONICAL_PROVIDER_VERSION=v4.10.9

# Variables used in the builds. Update for ADVANCED use cases only. Modify in .arg file or via CLI arguments.
ARG OS_DISTRIBUTION
ARG OS_VERSION
ARG K8S_VERSION
ARG IMAGE_REGISTRY
ARG IMAGE_REPO=$OS_DISTRIBUTION
ARG ISO_NAME=installer
ARG K8S_DISTRIBUTION
ARG CUSTOM_TAG
ARG CLUSTERCONFIG
ARG EDGE_CUSTOM_CONFIG=.edge-custom-config.yaml
ARG ARCH
ARG DISABLE_SELINUX=true
ARG CIS_HARDENING=false
# Keep the default serial console ("console=ttyS0") in /etc/cos/bootargs.cfg.
# The kernel writes serial-console printk synchronously; when ttyS0 is absent,
# uninitialized, or held off by hardware flow control, every log line waits on
# a UART transmit timeout and boot stalls (AIL-1718: on B200/PAIL 1.4.0 early
# boot overran systemd-udev-settle's timeout and shut down). Set to false on
# platforms without a serial console: only the bare ttyS0 default is removed,
# console=tty1 stays, and model-specific consoles set later in setExtraConsole
# (rpi, Jetson, Thor, DGX Spark) are untouched.
ARG ENABLE_SERIAL_CONSOLE=true
# Ubuntu Pro toggle. The token itself is NEVER passed as a build arg.
# Recommended flow: use the earthly.sh wrapper. Set UBUNTU_PRO_ATTACH=true in
# .arg (or pass --UBUNTU_PRO_ATTACH=true on the CLI), then run e.g.
#   ./earthly.sh +iso
# The wrapper prompts for the token without echoing it and forwards it as an
# Earthly --secret, so the value never lands in .arg, in `docker history`,
# in build-arg metadata, in the build cache, or in shell history.
# For non-interactive (CI) runs, export UBUNTU_PRO_KEY before invoking the
# script and the prompt is skipped:
#   read -rs UBUNTU_PRO_KEY && export UBUNTU_PRO_KEY
#   ./earthly.sh +iso
# Note: `earthly secret set ...` requires Earthly Cloud (earthly account login)
# and is not available on a stock CLI install - use the earthly.sh flow above.
ARG UBUNTU_PRO_ATTACH=false

# DRBD version for Piraeus pack
ARG DRBD_VERSION="9.2.13"

ARG HTTP_PROXY
ARG HTTPS_PROXY
ARG NO_PROXY
ARG http_proxy=${HTTP_PROXY}
ARG https_proxy=${HTTPS_PROXY}
ARG no_proxy=${NO_PROXY}

ARG UPDATE_KERNEL=false

# NVIDIA GPU driver pre-install (for air-gapped GPU Operator with driver.enabled=false).
# When true, the NVIDIA data-center driver + DKMS kernel modules are baked into the
# Ubuntu base image so GPU nodes need no host-side network at boot.
ARG INSTALL_NVIDIA_GPU_DRIVERS=false
ARG NVIDIA_DRIVER_BRANCH=620
ARG NVIDIA_DRIVER_TYPE=open
ARG NVIDIA_USE_CUDA_REPO=true
ARG NVIDIA_INSTALL_FABRICMANAGER=true
ARG NVIDIA_INSTALL_IMEX=true
ARG NVIDIA_INSTALL_CONTAINER_TOOLKIT=false
ARG NVIDIA_REBUILD_INITRD=true

# AMD Instinct GPU driver pre-install (for air-gapped AMD GPU Operator with
# driver.enable=false). See scripts/install-amdgpu-drivers.sh + docs/amd-gpu-airgapped.md.
ARG INSTALL_AMD_GPU_DRIVERS=false
# dkms | inbox. "dkms" builds AMD's amdgpu-dkms against the image kernel (default,
# recommended for Instinct silicon). "inbox" uses the in-tree amdgpu module shipped
# with linux-modules-* and skips the AMD apt repo — use only when the DKMS build
# fails against your image kernel and you accept the in-tree driver's feature set.
ARG AMDGPU_DRIVER_SOURCE=dkms
# amdgpu-install release marker (URL segment under repo.radeon.com/amdgpu-install/<x>/).
# Default 31.40 = ROCm 7.14 GA (amdgpu 6.19.14), the PRODUCTION driver for AMD GPU
# Operator v1.5.1 and the baseline for MI350P + Radeon AI PRO (RDNA4). (7.14 went GA
# on 2026-07-15; the earlier "31.x = tech-preview" note referred to the ROCm 7.13.0
# preview and is obsolete.) For an older fleet staying on Operator v1.5.0, use 7.2.1
# (amdgpu 6.16.13, 30.30.1 line). AMD publishes both ROCm-alias (7.2.1, 7.2.4) and
# driver-release-marker (30.30.x, 31.40) URL segments; either form is accepted here.
# See docs/amd-gpu-airgapped.md for the operator<->driver compatibility matrix.
ARG AMDGPU_DRIVER_RELEASE=31.40
# Path to a driver artifact produced by scripts/prebuild-amdgpu-artifact.sh
# on the build host. Threaded in by earthly.sh when INSTALL_AMD_GPU_DRIVERS=true
# and AMDGPU_DRIVER_SOURCE=dkms. When set, the base-image AMD block skips the
# in-buildkit DKMS install (which fails in buildkit's RUN sandbox -- see docs)
# and simply extracts the pre-built modules + firmware + config drop-ins.
ARG AMDGPU_ARTIFACT_PATH=""
# Secure Boot signing of the GPU kernel modules (AMD amdgpu + NVIDIA nvidia*).
# required (default): the build fails unless every module is signed by the pinned
# certificate. The key itself is NEVER a build arg: earthly.sh forwards MOK_PRIV /
# MOK_DER as Earthly secrets (NVIDIA) or signs on the host (AMD) and passes only the
# public certificate's SHA-256 here. off: unsigned modules (no Secure Boot).
# See scripts/sign-kernel-modules.sh.
ARG GPU_MODULE_SIGNING=required
ARG GPU_MODULE_SIGN_CERT_SHA256=""
# Default false: amdgpu is intentionally omitted from the initrd (see
# scripts/install-amdgpu-drivers.sh -- multi-GPU amdgpu init emits enough
# udev events to blow past dracut-initqueue's udev-settle timeout, dropping
# the node into emergency mode). amdgpu loads after switch-root via
# /etc/modules-load.d/amdgpu.conf where there is no timeout pressure.
ARG AMDGPU_REBUILD_INITRD=false
# Install the amd-smi / rocm-smi host CLI on PATH (parity with nvidia-smi). Default
# true. Pulls a small slice of ROCm user-space from repo.radeon.com/rocm; best-effort.
ARG AMDGPU_INSTALL_SMI=true

# NVIDIA and AMD driver pre-install are mutually exclusive within a single image.
IF [ "$INSTALL_NVIDIA_GPU_DRIVERS" = "true" ] && [ "$INSTALL_AMD_GPU_DRIVERS" = "true" ]
    RUN echo "ERROR: INSTALL_NVIDIA_GPU_DRIVERS and INSTALL_AMD_GPU_DRIVERS are mutually exclusive. Enable only one." >&2 && \
        exit 1
END

IF [ "$FIPS_ENABLED" = "true" ] && [ "$UPDATE_KERNEL" = "true" ]
    RUN echo "ERROR: UPDATE_KERNEL and FIPS_ENABLED are mutually exclusive. Cannot set both to true." >&2 && \
        exit 1
END

ARG ETCD_VERSION="v3.5.13"

# Two node variables
ARG TWO_NODE=false
ARG KINE_VERSION=0.15.0

# MAAS Variables
ARG IS_MAAS=false
ARG MAAS_IMAGE_NAME=kairos-ubuntu-maas

# UKI Variables
ARG IS_UKI=false
ARG INCLUDE_MS_SECUREBOOT_KEYS=true
ARG AUTO_ENROLL_SECUREBOOT_KEYS=false
ARG UKI_BRING_YOUR_OWN_KEYS=false
# When UKI_BRING_YOUR_OWN_KEYS=true, set false to skip merging Spectro extension cert into db
ARG ENROLL_SPECTRO_EXTENSION_CERT=true
# OCI image (scratch) with the system-extension signing CA
# (/palette-sysext-cert.pem); merged into UEFI db during +uki-genkey
ARG SPECTRO_EXTENSION_SIGNING_CA_IMAGE=us-docker.pkg.dev/palette-images/edge/kubernetes/palette-sysext-signing-ca:latest

# palette-sysext OCI image containing the CLI binary + built-in extensions/ tree.
# Consumed by +palette-sysext-bin and +build-signed-extensions.
ARG PALETTE_SYSEXT_IMAGE=us-docker.pkg.dev/palette-images/edge/kubernetes/extensions/palette-sysext:v1.0.1

# Bundle the Kubernetes binaries and the agent-provider binaries into the
# provider image (both UKI and non-UKI). Default: true
# Set to false for OS with systemd extensions support
ARG BUNDLE_K8S_AND_AGENT_PROVIDER=true

ARG CMDLINE="stylus.registration"
ARG BRANDING="Palette eXtended Kubernetes Edge"
ARG FORCE_INTERACTIVE_INSTALL=false

# EFI size check
ARG EFI_MAX_SIZE=2048
ARG EFI_IMG_SIZE=2200

# internal variables
ARG GOLANG_VERSION=1.23
ARG DEBUG=false


IF [ "$OS_DISTRIBUTION" = "ubuntu" ] && [ "$BASE_IMAGE" = "" ]
    IF [ "$OS_VERSION" == 20 ]
        # 20.04 has no -r1 rebuild.
        ARG BASE_IMAGE_TAG=kairos-$OS_DISTRIBUTION:$OS_VERSION.04-core-$ARCH-generic-$KAIROS_INIT_VERSION
    ELSE IF [ "$OS_VERSION" == 22 ]
        ARG BASE_IMAGE_TAG=kairos-$OS_DISTRIBUTION:$OS_VERSION.04-core-$ARCH-generic-$KAIROS_INIT_VERSION$BASE_IMAGE_SUFFIX
    ELSE
        IF [ "$IS_UKI" = "true" ]
            ARG BASE_IMAGE_TAG=kairos-$OS_DISTRIBUTION:$OS_VERSION-core-$ARCH-generic-$KAIROS_INIT_VERSION-uki$BASE_IMAGE_SUFFIX
        ELSE
            ARG BASE_IMAGE_TAG=kairos-$OS_DISTRIBUTION:$OS_VERSION-core-$ARCH-generic-$KAIROS_INIT_VERSION$BASE_IMAGE_SUFFIX
        END
    END
    ARG BASE_IMAGE=$KAIROS_BASE_IMAGE_URL/$BASE_IMAGE_TAG
ELSE IF [ "$OS_DISTRIBUTION" = "opensuse-leap" ] && [ "$BASE_IMAGE" = "" ]
    ARG BASE_IMAGE_TAG=kairos-opensuse:leap-$OS_VERSION-core-$ARCH-generic-$KAIROS_INIT_VERSION$BASE_IMAGE_SUFFIX
    ARG BASE_IMAGE=$KAIROS_BASE_IMAGE_URL/$BASE_IMAGE_TAG
ELSE IF [ "$OS_DISTRIBUTION" = "hadron" ] && [ "$BASE_IMAGE" = "" ]
    IF [ "$IS_UKI" = "true" ]
        LET VARIANT="${KAIROS_INIT_VERSION}-uki"
    ELSE IF [ "$FIPS_ENABLED" = "true" ]
        LET VARIANT="${KAIROS_INIT_VERSION}-fips"
    ELSE
        LET VARIANT=$KAIROS_INIT_VERSION
    END
    ARG BASE_IMAGE_TAG=kairos-$OS_DISTRIBUTION:$OS_VERSION-core-generic-$VARIANT$BASE_IMAGE_SUFFIX
    ARG BASE_IMAGE=$KAIROS_BASE_IMAGE_URL/$BASE_IMAGE_TAG
ELSE
    ARG BASE_IMAGE
END

IF [[ "$BASE_IMAGE" =~ "nvidia-jetson-agx-orin" ]]
    ARG IS_JETSON=true
END

ARG STYLUS_BASE=$SPECTRO_PUB_REPO/edge/stylus-framework-linux-$ARCH:$PE_VERSION
ARG STYLUS_PACKAGE_BASE=$SPECTRO_PUB_REPO/edge/stylus-linux-$ARCH:$PE_VERSION

IF [ "$FIPS_ENABLED" = "true" ]
    ARG BIN_TYPE=vertex
ELSE
    ARG BIN_TYPE=palette
END

IF [ "$CUSTOM_TAG" != "" ]
    ARG IMAGE_TAG=$PE_VERSION-$CUSTOM_TAG
ELSE
    ARG IMAGE_TAG=$PE_VERSION
END

ARG IMAGE_PATH=$IMAGE_REGISTRY/$IMAGE_REPO:$K8S_DISTRIBUTION-$K8S_VERSION-$IMAGE_TAG

alpine-all:
    BUILD --platform=linux/amd64 --platform=linux/arm64 +alpine

alpine:
    FROM alpine:$ALPINE_TAG
    RUN apk add --no-cache bash curl jq ca-certificates upx
    RUN update-ca-certificates

    SAVE IMAGE --push gcr.io/spectro-dev-public/canvos/alpine:$ALPINE_TAG

build-all-images:
    IF $FIPS_ENABLED
        BUILD +build-provider-images-fips
    ELSE
        BUILD +build-provider-images
    END
    IF [ "$ARCH" = "arm64" ]
        BUILD --platform=linux/arm64 +iso-image
        BUILD --platform=linux/arm64 +iso
    ELSE IF [ "$ARCH" = "amd64" ]
        BUILD --platform=linux/amd64 +iso-image
        BUILD --platform=linux/amd64 +iso
    END

build-provider-images:
    FROM $ALPINE_IMG

    IF [ !-n "$K8S_DISTRIBUTION"]
        RUN echo "K8S_DISTRIBUTION is not set. Please set K8S_DISTRIBUTION to kubeadm, kubeadm-fips, k3s, nodeadm, rke2 or canonical." && exit 1
    END

    IF [ "$IS_UKI" = "true" ]
        ARG TARGET=uki-provider-image
    ELSE
        ARG TARGET=provider-image
    END

    IF [ "$K8S_VERSION" = "" ]
        WORKDIR /workdir
        COPY k8s_version.json k8s_version.json
        ENV K8S_DISTRIBUTION=$K8S_DISTRIBUTION
        RUN jq -r --arg key "$K8S_DISTRIBUTION" 'if .[$key] then .[$key][] else empty end' k8s_version.json > k8s_version.txt
        FOR version IN $(cat k8s_version.txt)
            BUILD +$TARGET --K8S_VERSION=$version
        END
    ELSE
        BUILD +$TARGET --K8S_VERSION=$K8S_VERSION
    END

build-provider-images-fips:
   BUILD +build-provider-images

BASE_ALPINE:
    COMMAND
    COPY --if-exists certs/ /etc/ssl/certs/
    RUN update-ca-certificates


# Probe $BASE_IMAGE for systemd >= 255; used only by +CHECK_SYSTEMD_VERSION.
systemd-extensions-support:
    ARG ARCH
    ARG BASE_IMAGE
    FROM --platform=linux/${ARCH} $BASE_IMAGE
    # Missing/failed systemctl detection must not fail the RUN under set -e;
    # always emit supports-systemd-extensions as "true" or "false".
    RUN SYSTEMCTL="" ; \
        for c in systemctl /usr/bin/systemctl /bin/systemctl /usr/local/bin/systemctl /usr/sbin/systemctl /sbin/systemctl /usr/local/sbin/systemctl; do \
            if command -v "$c" >/dev/null 2>&1; then SYSTEMCTL="$c"; break; fi; \
        done ; \
        SYSTEMD_VER=0 ; \
        if [ -n "$SYSTEMCTL" ]; then \
            SYSTEMD_VER=$("$SYSTEMCTL" --version 2>/dev/null | awk 'NR==1{print $2}') || SYSTEMD_VER=0 ; \
        fi ; \
        case "$SYSTEMD_VER" in ''|*[!0-9]*) SYSTEMD_VER=0 ;; esac ; \
        echo "CHECK_SYSTEMD_VERSION: detected systemd version $SYSTEMD_VER (systemctl: ${SYSTEMCTL:-not found})" ; \
        if [ "$SYSTEMD_VER" -ge 255 ]; then \
            echo true > /supports-systemd-extensions ; \
            echo "CHECK_SYSTEMD_VERSION: systemd >= 255 — supports-systemd-extensions=true"; \
        else \
            echo false > /supports-systemd-extensions ; \
            echo "CHECK_SYSTEMD_VERSION: systemd < 255 — supports-systemd-extensions=false"; \
        fi
    SAVE ARTIFACT /supports-systemd-extensions

# Loads true/false into the caller's build env at /tmp/supports-systemd-extensions.
# BUNDLE_K8S_AND_AGENT_PROVIDER=true short-circuits the probe to "false" so the
# caller bundles k8s + agent-provider regardless of the base's systemd version.
# Only the provider-image callers pass this through; +iso-image intentionally
# omits it so the ISO always sees the real probe result.
CHECK_SYSTEMD_VERSION:
    COMMAND
    ARG ARCH
    ARG BASE_IMAGE
    ARG BUNDLE_K8S_AND_AGENT_PROVIDER=false
    IF [ "$BUNDLE_K8S_AND_AGENT_PROVIDER" = "true" ]
        RUN mkdir -p /tmp && echo false > /tmp/supports-systemd-extensions && \
            echo "SUPPORTS_SYSTEMD_EXTENSIONS=false (forced via BUNDLE_K8S_AND_AGENT_PROVIDER)"
    ELSE
        COPY (+systemd-extensions-support/supports-systemd-extensions --ARCH=$ARCH --BASE_IMAGE=$BASE_IMAGE) /tmp/supports-systemd-extensions
        RUN echo "SUPPORTS_SYSTEMD_EXTENSIONS=$(cat /tmp/supports-systemd-extensions)"
    END

DISTRUST_EMUDHRA:
    COMMAND
    ARG ALLOW_MISSING=false
    # Mozilla bug 2083449: a package step can restore the trust store.
    # Call this at the end of every final image, after all package steps.
    COPY scripts/distrust-emudhra-roots.sh /tmp/distrust-emudhra-roots.sh
    IF [ "$ALLOW_MISSING" = "true" ]
        RUN EMUDHRA_ALLOW_MISSING_STORE=1 sh /tmp/distrust-emudhra-roots.sh; _rc=$?; rm -f /tmp/distrust-emudhra-roots.sh; exit $_rc
    ELSE
        RUN sh /tmp/distrust-emudhra-roots.sh; _rc=$?; rm -f /tmp/distrust-emudhra-roots.sh; exit $_rc
    END

iso-image-rootfs:
    FROM --platform=linux/${ARCH} +iso-image
    SAVE ARTIFACT --keep-ts --keep-own /. rootfs

uki-iso:
    WORKDIR /build
    COPY --platform=linux/${ARCH} +build-uki-iso/ .
    SAVE ARTIFACT /build/* AS LOCAL ./build/

uki-provider-image:
    FROM --platform=linux/${ARCH} +ubuntu
    RUN apt-get update && apt-get install -y rsync

    WORKDIR /
    COPY --if-exists overlay/files/etc/ /etc/
    IF [ -f /etc/logrotate.d/stylus.conf ]
        RUN chmod 644 /etc/logrotate.d/stylus.conf
    END
    COPY (+third-party/luet --binary=luet) /usr/bin/luet
    COPY +kairos-agent/kairos-agent /usr/bin/kairos-agent
    COPY --platform=linux/${ARCH} +trust-boot-unpack/ /trusted-boot
    DO +CHECK_SYSTEMD_VERSION --ARCH=$ARCH --BASE_IMAGE=$BASE_IMAGE --BUNDLE_K8S_AND_AGENT_PROVIDER=$BUNDLE_K8S_AND_AGENT_PROVIDER
    IF [ "$(cat /tmp/supports-systemd-extensions)" != "true" ]
        COPY --keep-ts --platform=linux/${ARCH} +install-k8s/output/ /k8s
        # Sentinel: presence indicates this provider image was built by CanvOS
        # with k8s bundled
        RUN mkdir -p /etc/spectro-sysext && touch /etc/spectro-sysext/k8s-and-agent-provider-bundled
    END
    COPY --if-exists "$EDGE_CUSTOM_CONFIG" /oem/.edge_custom_config.yaml
    COPY --if-exists +stylus-image/etc/kairos/80_stylus.yaml /etc/kairos/80_stylus.yaml

    DO +DISTRUST_EMUDHRA --ALLOW_MISSING=true

    SAVE IMAGE --push $IMAGE_PATH

trust-boot-unpack:
    COPY (+third-party/luet --binary=luet) /usr/bin/luet
    COPY --platform=linux/${ARCH} +build-provider-trustedboot-image/ /image
    RUN FILE="file:/$(find /image -type f -name "*.tar" | head -n 1)" && \
        luet util unpack $FILE /trusted-boot

    # kairos-agent < v2.26.0 shim (kairos-io/kairos#4345, kairos-agent#1106):
    # rewrite type-2 "uki <path>" to type-1 "efi <path>" and add loader.conf
    # default. Drop when source-image agent >= v2.26.0. Skip on Hadron (no
    # existing clusters to support upgrade from).
    IF [ "$OS_DISTRIBUTION" != "hadron" ]
        RUN set -e; \
            entries=/trusted-boot/loader/entries; \
            loader=/trusted-boot/loader/loader.conf; \
            test -d "$entries" && test -f "$loader"; \
            find "$entries" -maxdepth 1 -name '*.conf' -exec sed -i 's|^uki |efi |' {} +; \
            if ! grep -q '^default ' "$loader"; then \
                { printf 'default norole.conf\n'; cat "$loader"; } > "$loader.new" && mv "$loader.new" "$loader"; \
            fi; \
            grep -q '^efi /EFI/kairos/norole.efi$' "$entries/norole.conf"; \
            grep -q '^default norole.conf$' "$loader"
    END

    SAVE ARTIFACT /trusted-boot/*

stylus-image-pack:
    COPY (+third-party/luet --binary=luet) /usr/bin/luet
    COPY --keep-ts --platform=linux/${ARCH} +stylus-package-image/ /stylus
    RUN cd stylus && tar -czf ../stylus.tar *
    RUN luet util pack $STYLUS_BASE stylus.tar stylus-image.tar
    SAVE ARTIFACT --keep-ts stylus-image.tar AS LOCAL ./build/

kairos-agent:
    FROM --platform=linux/${ARCH} $BASE_IMAGE
    SAVE ARTIFACT /usr/bin/kairos-agent /kairos-agent

install-k8s:
    FROM --platform=linux/${ARCH} $ALPINE_IMG
    DO +BASE_ALPINE
    COPY (+third-party/luet --binary=luet) /usr/bin/luet

    IF [ "$K8S_DISTRIBUTION" = "kubeadm" ] || [ "$K8S_DISTRIBUTION" = "kubeadm-fips" ] || [ "$K8S_DISTRIBUTION" = "nodeadm" ] || [ "$K8S_DISTRIBUTION" = "canonical" ]
        ARG BASE_K8S_VERSION=$K8S_VERSION
    ELSE IF [ "$K8S_DISTRIBUTION" = "k3s" ]
        ARG K8S_DISTRIBUTION_TAG=$K3S_FLAVOR_TAG
        ARG BASE_K8S_VERSION=$K8S_VERSION-$K8S_DISTRIBUTION_TAG
    ELSE IF [ "$K8S_DISTRIBUTION" = "rke2" ]
        ARG K8S_DISTRIBUTION_TAG=$RKE2_FLAVOR_TAG
        ARG BASE_K8S_VERSION=$K8S_VERSION-$K8S_DISTRIBUTION_TAG
    END

    WORKDIR /output

    IF [ "$ARCH" = "arm64" ]
        LET LUET_REPO=luet-repo-arm
    ELSE IF [ "$ARCH" = "amd64" ]
        LET LUET_REPO=luet-repo-amd
    END

    RUN mkdir -p /etc/luet/repos.conf.d && \
        luet repo add spectro --type docker --url $SPECTRO_LUET_REPO/$LUET_REPO  --priority 1 -y
    COPY --if-exists spectro-luet-auth.yaml spectro-luet-auth.yaml
    RUN --no-cache if [ -f spectro-luet-auth.yaml ]; then cat spectro-luet-auth.yaml >> /etc/luet/repos.conf.d/spectro.yaml; fi
    RUN --no-cache luet repo update

    RUN luet install -y k8s/$K8S_DISTRIBUTION@$BASE_K8S_VERSION --system-target /output && luet cleanup

    RUN rm -rf /output/var/cache/*
    SAVE ARTIFACT --keep-ts /output/ .

build-uki-iso:
    FROM --platform=linux/${ARCH} $AURORABOOT_IMAGE
    ENV ISO_NAME=${ISO_NAME}
    COPY overlay/files-iso/ /overlay/
    COPY --if-exists +validate-user-data/user-data /overlay/config.yaml
    COPY --platform=linux/${ARCH} +stylus-image-pack/stylus-image.tar /overlay/stylus-image.tar
    COPY --platform=linux/${ARCH} (+third-party/luet --binary=luet)  /overlay/luet
    COPY --if-exists "$EDGE_CUSTOM_CONFIG" /overlay/.edge_custom_config.yaml

    # Add content files (split if > 3GB)
    COPY --if-exists content-*/*.zst /overlay/opt/spectrocloud/content/
    RUN if [ -n "$(ls /overlay/opt/spectrocloud/content/*.zst 2>/dev/null)" ]; then \
        for file in /overlay/opt/spectrocloud/content/*.zst; do \
            split --bytes=3GB --numeric-suffixes "$file" /overlay/opt/spectrocloud/content/$(basename "$file")_part; \
        done; \
        rm -f /overlay/opt/spectrocloud/content/*.zst; \
    fi

    # Add cluster config (SPC) if provided
    IF [ "$CLUSTERCONFIG" != "" ]
        COPY --if-exists "$CLUSTERCONFIG" /overlay/opt/spectrocloud/clusterconfig/spc.tgz
    END

    # Add local-ui if provided (extract it)
    COPY --if-exists local-ui.tar /overlay/opt/spectrocloud/
    RUN if [ -f /overlay/opt/spectrocloud/local-ui.tar ]; then \
        tar -xf /overlay/opt/spectrocloud/local-ui.tar -C /overlay/opt/spectrocloud && \
        rm -f /overlay/opt/spectrocloud/local-ui.tar; \
    fi

    WORKDIR /build
    COPY --platform=linux/${ARCH} --keep-own +iso-image-rootfs/rootfs /build/image
    RUN mkdir -p /iso
    IF [ "$ARCH" = "arm64" ]
       # No UKI ISO on arm64 upstream; fall through to a plain installer ISO.
       RUN CMD="auroraboot" && \
           if [ "$DEBUG" = "true" ]; then CMD="$CMD --debug"; fi && \
           $CMD build-iso --overlay-iso /overlay --arch arm64 \
               --output /iso --override-name "$ISO_NAME" \
               dir:/build/image
    ELSE IF [ "$ARCH" = "amd64" ]
       COPY secure-boot/enrollment/ secure-boot/private-keys/ secure-boot/public-keys/ /keys
       RUN ls -liah /keys
       # enki -k /keys unbundled: --public-keys (PK/KEK/db .auth),
       # --sb-key/--sb-cert (UKI signing), --tpm-pcr-private-key (PCR policy).
       IF [ "$AUTO_ENROLL_SECUREBOOT_KEYS" = "true" ]
           LET SECURE_BOOT_ENROLL=force
       ELSE
           LET SECURE_BOOT_ENROLL=if-safe
       END
       RUN CMD="auroraboot" && \
           if [ "$DEBUG" = "true" ]; then CMD="$CMD --debug"; fi && \
           $CMD build-uki -t iso -d /iso \
               --extend-cmdline "$CMDLINE" \
               --overlay-iso /overlay \
               --boot-branding "$BRANDING" \
               --public-keys /keys \
               --sb-key /keys/db.key \
               --sb-cert /keys/db.pem \
               --tpm-pcr-private-key /keys/tpm2-pcr-private.pem \
               --secure-boot-enroll "$SECURE_BOOT_ENROLL" \
               --name "$ISO_NAME" \
               dir:/build/image
    END
    WORKDIR /iso
    SAVE ARTIFACT /iso/*

iso:
    WORKDIR /build
    IF [ "$IS_UKI" = "true" ]
        COPY --platform=linux/${ARCH} +build-uki-iso/ .
    ELSE
        COPY --keep-ts --platform=linux/${ARCH} +build-iso/ .
    END
    SAVE ARTIFACT /build/* AS LOCAL ./build/

validate-user-data:
    FROM --platform=linux/${ARCH} $ALPINE_IMG
    COPY --platform=linux/${ARCH} +stylus-package-image/opt/spectrocloud/bin/palette-agent /usr/local/bin/palette-agent
    COPY --if-exists user-data /user-data

    RUN if [ -f /user-data ]; then \
            /usr/local/bin/palette-agent validate-user-data /user-data; \
        else \
            echo "user-data file does not exist."; \
        fi
    SAVE ARTIFACT --if-exists /user-data


build-iso:
    # Switched from quay.io/kairos/osbuilder-tools (archived kairos-io/osbuilder
    # + kairos-io/enki) to AuroraBoot, which is the maintained successor. The
    # build-iso subcommand accepts a "dir:" source with the same semantics as
    # osbuilder's /entrypoint.sh build-iso, so the rootfs preparation path
    # above is unchanged; only the final CLI invocation differs.
    FROM --platform=linux/${ARCH} $AURORABOOT_IMAGE
    ENV ISO_NAME=${ISO_NAME}
    COPY overlay/files-iso/ /overlay/
    COPY --if-exists +validate-user-data/user-data /overlay/files-iso/config.yaml
    COPY --if-exists "$EDGE_CUSTOM_CONFIG" /overlay/.edge_custom_config.yaml

    # Generate grub.cfg based on FORCE_INTERACTIVE_INSTALL setting (without modifying source)
    RUN if [ "$FORCE_INTERACTIVE_INSTALL" = "true" ]; then \
        sed 's/{{DEFAULT_ENTRY}}/2/g' /overlay/boot/grub2/grub.cfg > /overlay/boot/grub2/grub.cfg.tmp && \
        mv /overlay/boot/grub2/grub.cfg.tmp /overlay/boot/grub2/grub.cfg; \
    else \
        sed 's/{{DEFAULT_ENTRY}}/0/g' /overlay/boot/grub2/grub.cfg > /overlay/boot/grub2/grub.cfg.tmp && \
        mv /overlay/boot/grub2/grub.cfg.tmp /overlay/boot/grub2/grub.cfg; \
    fi

    # Append Kairos debug flags to installer kernel cmdline when DEBUG is enabled
    RUN if [ "$DEBUG" = "true" ]; then \
        sed -i '/rd.immucore.sysrootwait/s/$/ rd.immucore.debug console=tty0 rd.debug/' /overlay/boot/grub2/grub.cfg; \
    fi

    # Add content files (split if > 3GB)
    COPY --if-exists content-*/*.zst /overlay/opt/spectrocloud/content/
    RUN if [ -n "$(ls /overlay/opt/spectrocloud/content/*.zst 2>/dev/null)" ]; then \
        for file in /overlay/opt/spectrocloud/content/*.zst; do \
            split --bytes=3GB --numeric-suffixes "$file" /overlay/opt/spectrocloud/content/$(basename "$file")_part; \
        done; \
        rm -f /overlay/opt/spectrocloud/content/*.zst; \
    fi

    # Add cluster config (SPC) if provided
    IF [ "$CLUSTERCONFIG" != "" ]
        COPY --if-exists "$CLUSTERCONFIG" /overlay/opt/spectrocloud/clusterconfig/spc.tgz
    END

    WORKDIR /build
    COPY --platform=linux/${ARCH} --keep-ts --keep-own +iso-image-rootfs/rootfs /build/image

    # Add local-ui if provided (extract it)
    COPY --if-exists local-ui.tar /build/image/opt/spectrocloud/
    RUN if [ -f /build/image/opt/spectrocloud/local-ui.tar ]; then \
        tar -xf /build/image/opt/spectrocloud/local-ui.tar -C /build/image/opt/spectrocloud && \
        rm -f /build/image/opt/spectrocloud/local-ui.tar; \
    fi

    # AuroraBoot uses Go arch names for both amd64 and arm64 (osbuilder used
   
    IF [ "$ARCH" = "arm64" ]
        RUN CMD="auroraboot" && \
            if [ "$DEBUG" = "true" ]; then CMD="$CMD --debug"; fi && \
            $CMD build-iso --overlay-iso /overlay --arch arm64 \
                --output /iso --override-name "$ISO_NAME" \
                dir:/build/image
    ELSE IF [ "$ARCH" = "amd64" ]
        RUN CMD="auroraboot" && \
            if [ "$DEBUG" = "true" ]; then CMD="$CMD --debug"; fi && \
            $CMD build-iso --overlay-iso /overlay --arch amd64 \
                --output /iso --override-name "$ISO_NAME" \
                dir:/build/image
    END
    WORKDIR /iso
    RUN sha256sum "$ISO_NAME.iso" > "$ISO_NAME.iso.sha256"
    SAVE ARTIFACT --keep-ts /iso/*

### UKI targets
## Generate UKI keys
#  Default Expiry 15 years
## earthly +uki-genkey --MY_ORG="ACME Corp" --EXPIRATION_IN_DAYS=5475
uki-genkey:
    ARG MY_ORG="ACME Corp"
    ARG EXPIRATION_IN_DAYS=5475
    ARG ARCH
    FROM --platform=linux/${ARCH} $AURORABOOT_IMAGE

    IF [ "$UKI_BRING_YOUR_OWN_KEYS" = "true" ]
        COPY +uki-byok/ /keys
        SAVE ARTIFACT --if-exists /keys AS LOCAL ./secure-boot/enrollment
    ELSE
        IF [ "$ENROLL_SPECTRO_EXTENSION_CERT" = "true" ]
            RUN dnf install -y efitools
        END

        COPY --if-exists secure-boot/exported-keys/ /custom-keys
        LET GENKEY_EXTRA=""
        IF [ "$INCLUDE_MS_SECUREBOOT_KEYS" = "false" ]
            LET GENKEY_EXTRA="$GENKEY_EXTRA --skip-microsoft-certs-I-KNOW-WHAT-IM-DOING"
        END
        IF [ -f /custom-keys/KEK ] && [ -f /custom-keys/db ]
            LET GENKEY_EXTRA="$GENKEY_EXTRA --custom-cert-dir /custom-keys"
        END

        RUN --no-cache echo "Generating Secure Boot keys (org=$MY_ORG, expiry=${EXPIRATION_IN_DAYS}d)..." && \
            auroraboot genkey "$MY_ORG" --expiration-in-days $EXPIRATION_IN_DAYS -o /keys $GENKEY_EXTRA
        RUN mkdir -p /private-keys /public-keys && \
            cd /keys && \
            mv *.key tpm2-pcr-private.pem /private-keys && \
            mv *.pem /public-keys && \
            chmod 0600 /private-keys/*

        IF [ "$ENROLL_SPECTRO_EXTENSION_CERT" = "true" ]
            DO +ENROLL_SPECTRO_EXTENSION_CERT \
                --ARCH=$ARCH \
                --ENROLLMENT_DIR=/keys \
                --KEK_CERT=/public-keys/KEK.pem \
                --KEK_KEY=/private-keys/KEK.key
        END

        SAVE ARTIFACT --if-exists /keys AS LOCAL ./secure-boot/enrollment
        SAVE ARTIFACT --if-exists /private-keys AS LOCAL ./secure-boot/private-keys
        SAVE ARTIFACT --if-exists /public-keys AS LOCAL ./secure-boot/public-keys
    END

download-sbctl:
    FROM $ALPINE_IMG
    DO +BASE_ALPINE
    RUN curl -Ls https://github.com/Foxboron/sbctl/releases/download/0.13/sbctl-0.13-linux-amd64.tar.gz | tar -xvzf - && mv sbctl/sbctl /usr/bin/sbctl
    SAVE ARTIFACT /usr/bin/sbctl

spectro-extension-cert:
    ARG ARCH
    FROM --platform=linux/${ARCH} $SPECTRO_EXTENSION_SIGNING_CA_IMAGE
    SAVE ARTIFACT /palette-sysext-cert.pem cert.pem

spectro-extension-cert-esl:
    ARG ARCH
    FROM --platform=linux/${ARCH} $ALPINE_IMG
    DO +BASE_ALPINE
    RUN apk add --no-cache efitools
    COPY (+spectro-extension-cert/cert.pem --ARCH=$ARCH) /cert/spectro-cert.pem
    RUN cert-to-efi-sig-list -g 8be4df61-93ca-11d2-aa0d-00e098032b8c \
        /cert/spectro-cert.pem /cert/spectro-db.esl
    SAVE ARTIFACT /cert/spectro-db.esl spectro-db.esl

# Extract the palette-sysext CLI + built-in extensions/ tree from the OCI
# distribution image so downstream targets can consume them directly.
palette-sysext-bin:
    ARG ARCH=amd64
    FROM --platform=linux/${ARCH} $PALETTE_SYSEXT_IMAGE
    SAVE ARTIFACT /bin/palette-sysext palette-sysext
    SAVE ARTIFACT /share/palette-sysext/extensions extensions

# Build and sign a Palette systemd extension using the CanvOS UKI BYOK
# db key/cert pair, so the same certificate that signs the boot chain also
# signs the k8s sysext extensions. Runs docker-in-docker via WITH DOCKER
# because palette-sysext delegates to `docker buildx` (repack) and
# `docker run` (auroraboot) internally.
#
# Inputs from .arg:
#   K8S_DISTRIBUTION  distro to sign (kubeadm[-fips], k3s, rke2, canonical)
#   K8S_VERSION       bare semver; k3s/rke2 get their flavor suffix appended
#   ARCH              target arch(es); comma-separated for multi-arch
#   IMAGE_REGISTRY    when set, tags the OCI image as
#                     $IMAGE_REGISTRY/palette-sysext-extensions:<tag>
#   FIPS_ENABLED      when true, adds --fips (in addition to whatever
#                     kubeadm-fips already implies)
#
# Signing material is COPIed from secure-boot/private-keys/db.key +
# secure-boot/public-keys/db.pem — same files, same mechanism +uki-byok
# uses to sign the UKI itself. The key sits in this target's build-cache
# layer but is never pushed anywhere (the target only SAVE ARTIFACT AS
# LOCAL). See the SECURITY note in the target body before adding push.
# Just run:
#
#   ./earthly.sh +build-signed-extensions
#
# The signed OCI image is loaded into the WITH DOCKER daemon, saved as a tar
# via `docker save`, and exposed as a local artifact under
# ./build/signed-extensions/. Push is intentionally out of scope for this
# target — `docker load` + `docker push` the tar into whatever registry the
# fleet consumes, using whichever credentials that registry needs.
build-signed-extensions:
    FROM --allow-privileged earthly/dind:alpine-3.19-docker-25.0.5-r0
    RUN apk add --no-cache bash jq

    ARG --required K8S_DISTRIBUTION
    ARG --required K8S_VERSION
    ARG ARCH=amd64
    # IMAGE_REGISTRY and FIPS_ENABLED are Earthfile-scope globals (lines 13
    # and 51) — no need to re-declare. IMAGE_REGISTRY drives palette-sysext
    # --repo (OCI tag host/path); FIPS_ENABLED forwards --fips on top of
    # whatever kubeadm-fips already implies.
    #
    #
    # Optional override for the package source image used by palette-sysext.
    # Useful when the default source (e.g. us-docker.pkg.dev/palette-images/…)
    # has been mirrored to a private registry.
    ARG SOURCE_IMAGE
    # DRY_RUN=true prints the exact docker + auroraboot commands without
    # executing them — matches palette-sysext's own --dry-run flag.
    ARG DRY_RUN=false
    # FORCE=true rebuilds even when palette-sysext detects a matching
    # fingerprint in the target registry. Defaults to true because the
    # whole point of this target is to sign with the caller's own key —
    # the registry image was signed by someone else and must be rebuilt.
    ARG FORCE=true

    # palette-sysext ships as a statically-linked linux/amd64 binary and
    # runs on the Earthly host (DinD image is amd64); the target output arch
    # is passed through via --arch (may be a comma-separated multi-arch list).
    COPY (+palette-sysext-bin/palette-sysext --ARCH=amd64) /usr/local/bin/palette-sysext
    COPY (+palette-sysext-bin/extensions --ARCH=amd64) /extensions
    RUN chmod +x /usr/local/bin/palette-sysext

    # Distro → extension mapping. Also normalizes K8S_VERSION to match how
    # palette-sysext's extension.yaml lists it per distro:
    #   kubeadm / canonical: bare semver (e.g. 1.34.5)
    #   k3s:                 1.34.5-<K3S_FLAVOR_TAG>   (e.g. 1.34.5-k3s1)
    #   rke2:                1.34.5-<RKE2_FLAVOR_TAG>  (e.g. 1.34.5-rke2r1)
    # If K8S_VERSION already carries the suffix (users may set the full
    # form), leave it alone.
    # kubeadm-fips selects the kubeadm extension with --fips;
    # nodeadm has no palette-sysext extension and is rejected explicitly.
    RUN set -eu; \
        VER="$K8S_VERSION"; \
        case "$K8S_DISTRIBUTION" in \
            kubeadm)      echo "k8s/kubeadm"   > /extid; :         > /fips ;; \
            kubeadm-fips) echo "k8s/kubeadm"   > /extid; echo --fips > /fips ;; \
            k3s) \
                echo "k8s/k3s" > /extid; : > /fips; \
                case "$VER" in *-k3s*) ;; *) VER="${VER}-${K3S_FLAVOR_TAG}" ;; esac ;; \
            rke2) \
                echo "k8s/rke2" > /extid; : > /fips; \
                case "$VER" in *-rke2*) ;; *) VER="${VER}-${RKE2_FLAVOR_TAG}" ;; esac ;; \
            canonical)    echo "k8s/canonical" > /extid; :         > /fips ;; \
            nodeadm) \
                echo "ERROR: K8S_DISTRIBUTION=nodeadm has no palette-sysext extension." >&2; \
                exit 1 ;; \
            *) \
                echo "ERROR: unsupported K8S_DISTRIBUTION=$K8S_DISTRIBUTION" >&2; \
                exit 1 ;; \
        esac; \
        echo "$VER" > /extver; \
        echo "resolved: extension=$(cat /extid) version=$(cat /extver) fips=$(cat /fips)"

    RUN mkdir -p /output

    # Same COPY pattern +uki-byok uses to consume the BYOK db key/cert.
    # The COPY runs as root inside BuildKit, so 0600 root-owned files
    # (as produced by +uki-genkey) are readable regardless of the host
    # user's perms. The key lands in this target's build-cache layer;
    # this target only does SAVE ARTIFACT AS LOCAL, so nothing is pushed.
    # SECURITY: if you add SAVE IMAGE --push to this target later, the
    # key WILL end up in a layer of the pushed image (visible via
    # `docker history`). Split into a separate stage that doesn't COPY
    # the key before enabling push.
    COPY secure-boot/private-keys/db.key /keys/db.key
    COPY secure-boot/public-keys/db.pem  /keys/db.pem
    RUN chmod 0600 /keys/db.key /keys/db.pem

    WITH DOCKER --pull $AURORABOOT_IMAGE
        RUN --secret DOCKER_AUTH_CONFIG \
            set -eu; \
            EXT_ID="$(cat /extid)"; \
            EXT_VER="$(cat /extver)"; \
            FIPS_ARG="$(cat /fips)"; \
            # FIPS_ENABLED=true also selects --fips even if K8S_DISTRIBUTION
            # is the non-FIPS form (matches how the rest of CanvOS flips
            # between FIPS and non-FIPS off this single knob).
            if [ "$FIPS_ENABLED" = "true" ] && [ -z "$FIPS_ARG" ]; then \
                FIPS_ARG="--fips"; \
            fi; \
            REPO_ARG=""; \
            if [ -n "${IMAGE_REGISTRY:-}" ]; then \
                REPO_ARG="--repo=$IMAGE_REGISTRY/palette-sysext-extensions"; \
            fi; \
            SRC_ARG=""; [ -n "${SOURCE_IMAGE:-}" ] && SRC_ARG="--source-image=$SOURCE_IMAGE"; \
            DRY_RUN_ARG=""; [ "$DRY_RUN" = "true" ] && DRY_RUN_ARG="--dry-run"; \
            FORCE_ARG=""; [ "$FORCE" = "true" ] && FORCE_ARG="--force"; \
            PUSH_ARG=""; \
            if [ "${EARTHLY_PUSH:-false}" = "true" ]; then \
                PUSH_ARG="--push"; \
                # palette-sysext calls `docker push` inside WITH DOCKER's
                # fresh dockerd — it has no auth by default. earthly.sh
                # forwards ~/.docker/config.json as the DOCKER_AUTH_CONFIG
                # secret when +build-signed-extensions is invoked; we
                # materialize it as /root/.docker/config.json so the CLI
                # picks it up.
                if [ -z "${DOCKER_AUTH_CONFIG:-}" ]; then \
                    echo "ERROR: --push requires DOCKER_AUTH_CONFIG secret." >&2; \
                    echo "       Run './earthly.sh --push +build-signed-extensions' which" >&2; \
                    echo "       auto-forwards ~/.docker/config.json, or make sure that" >&2; \
                    echo "       file exists and is readable by the invoking user." >&2; \
                    exit 1; \
                fi; \
                mkdir -p /root/.docker; \
                printf '%s' "$DOCKER_AUTH_CONFIG" > /root/.docker/config.json; \
                chmod 0600 /root/.docker/config.json; \
            fi; \
            echo "==> palette-sysext build --extension=$EXT_ID --version=$EXT_VER --arch=$ARCH $FIPS_ARG $REPO_ARG $FORCE_ARG $PUSH_ARG $DRY_RUN_ARG"; \
            palette-sysext doctor || true; \
            palette-sysext build \
                --extension="$EXT_ID" \
                --version="$EXT_VER" \
                --arch="$ARCH" \
                --extensions-dir=/extensions \
                --private-key=/keys/db.key \
                --certificate=/keys/db.pem \
                --report-file=/output \
                $FIPS_ARG $REPO_ARG $SRC_ARG $FORCE_ARG $PUSH_ARG $DRY_RUN_ARG; \
            # Clear registry auth from the target FS before any subsequent
            # SAVE ARTIFACT. Belt-and-braces — /root/.docker/config.json is
            # inside a WITH DOCKER container that gets torn down anyway.
            rm -f /root/.docker/config.json 2>/dev/null || true; \
            # When pushing, palette-sysext has already put the images in
            # the registry; skip the local docker-save tar step.
            if [ "$DRY_RUN" != "true" ] && [ "${EARTHLY_PUSH:-false}" != "true" ]; then \
                for report in /output/*.json; do \
                    [ -f "$report" ] || continue; \
                    for tag in $(jq -r '.archs[]? | select(.built == true) | .image // empty' "$report"); do \
                        [ -n "$tag" ] || continue; \
                        safe="$(echo "$tag" | tr '/:' '__')"; \
                        echo "==> docker save $tag -> /output/${safe}.tar"; \
                        docker save "$tag" -o "/output/${safe}.tar"; \
                    done; \
                done; \
            fi
    END

    SAVE ARTIFACT /output AS LOCAL ./build/signed-extensions/

# Self-contained merge of the Spectro extension cert into the UEFI db enrollment
# material. Gated on ENROLL_SPECTRO_EXTENSION_CERT: when true, it fetches the ESL,
# appends it to db.esl and (re)generates db.auth/db.der so the db is fully ready;
# when false it is a no-op.
ENROLL_SPECTRO_EXTENSION_CERT:
    COMMAND
    ARG ARCH
    ARG ENROLLMENT_DIR
    ARG KEK_CERT
    ARG KEK_KEY
    # Append the Spectro extension cert to the db signature list and re-sign db.auth
    # with the KEK so the resulting db enrolls both the OS db cert and the Spectro
    # cert into UEFI firmware. db.der is kept as the OS cert (db-0.der) since the UKI
    # itself is signed with the OS db key, not the Spectro cert.
    # efitools (sign-efi-sig-list / sig-list-to-certs) must already be present in the
    # caller's image: uki-genkey installs it via dnf, uki-byok via apt-get.
    # With --arg-scope-and-set, CLI build-arg overrides (e.g. --MY_ORG / --EXPIRATION_IN_DAYS)
    # cause COPY +target inside a COMMAND to see only the COMMAND's args — not .arg
    # globals like ARCH. Forward ARCH explicitly.
    COPY (+spectro-extension-cert-esl/spectro-db.esl --ARCH=$ARCH) /spectro/spectro-db.esl
    RUN cat /spectro/spectro-db.esl >> "$ENROLLMENT_DIR/db.esl" && \
        sign-efi-sig-list -c "$KEK_CERT" -k "$KEK_KEY" db "$ENROLLMENT_DIR/db.esl" "$ENROLLMENT_DIR/db.auth" && \
        cd "$ENROLLMENT_DIR" && sig-list-to-certs 'db.esl' 'db' && \
        (cp db-0.der db.der 2>/dev/null || true)

uki-byok:
    FROM +ubuntu

    RUN apt-get update && apt-get install -y efitools curl
    COPY +download-sbctl/sbctl /usr/bin/sbctl
    COPY --if-exists secure-boot/exported-keys/ /exported-keys
    COPY secure-boot/private-keys/ secure-boot/public-keys /keys
    WORKDIR /keys
    RUN sbctl import-keys \
        --pk-key /keys/PK.key \
        --pk-cert /keys/PK.pem \
        --kek-key /keys/KEK.key \
        --kek-cert /keys/KEK.pem \
        --db-key /keys/db.key \
        --db-cert /keys/db.pem
    RUN sbctl create-keys
    IF [ "$INCLUDE_MS_SECUREBOOT_KEYS" = "false" ]
        RUN sbctl enroll-keys --export esl --yes-this-might-brick-my-machine
    ELSE
        RUN sbctl enroll-keys --export esl --yes-this-might-brick-my-machine --microsoft
    END
    RUN mkdir -p /output
    RUN cp PK.esl  /output/PK.esl  2>/dev/null
    RUN cp KEK.esl /output/KEK.esl 2>/dev/null
    RUN cp db.esl  /output/db.esl  2>/dev/null
    RUN if [ -f dbx.esl ]; then cp dbx.esl /output/dbx.esl; else touch /output/dbx.esl; fi
    RUN [ -f /exported-keys/KEK ] && cat /exported-keys/KEK >> /output/KEK.esl || true
    RUN [ -f /exported-keys/db ]  && cat /exported-keys/db  >> /output/db.esl  || true
    RUN [ -f /exported-keys/dbx ] && cat /exported-keys/dbx >> /output/dbx.esl || true

    IF [ "$ENROLL_SPECTRO_EXTENSION_CERT" = "true" ]
        DO +ENROLL_SPECTRO_EXTENSION_CERT \
            --ARCH=$ARCH \
            --ENROLLMENT_DIR=/output \
            --KEK_CERT=/keys/KEK.pem \
            --KEK_KEY=/keys/KEK.key
    END

    WORKDIR /output
    RUN sign-efi-sig-list -c /keys/PK.pem  -k /keys/PK.key  PK  PK.esl  PK.auth
    RUN sign-efi-sig-list -c /keys/PK.pem  -k /keys/PK.key  KEK KEK.esl KEK.auth
    RUN sign-efi-sig-list -c /keys/KEK.pem -k /keys/KEK.key db  db.esl  db.auth
    RUN sign-efi-sig-list -c /keys/KEK.pem -k /keys/KEK.key dbx dbx.esl dbx.auth

    RUN sig-list-to-certs 'PK.esl' 'PK'
    RUN sig-list-to-certs 'KEK.esl' 'KEK'
    RUN sig-list-to-certs 'db.esl' 'db'

    RUN cp PK-0.der  PK.der  2>/dev/null
    RUN cp KEK-0.der KEK.der 2>/dev/null
    RUN cp db-0.der  db.der  2>/dev/null

    SAVE ARTIFACT /output/*

secure-boot-dirs:
    FROM --platform=linux/${ARCH} ubuntu:latest
    RUN mkdir -p --mode=0644 /secure-boot/enrollment
    RUN mkdir -p --mode=0600 /secure-boot/exported-keys
    RUN mkdir -p --mode=0600 /secure-boot/private-keys
    RUN mkdir -p --mode=0644 /secure-boot/public-keys
    COPY --if-exists --keep-ts secure-boot/enrollment/ /secure-boot/enrollment
    COPY --if-exists --keep-ts secure-boot/exported-keys/ /secure-boot/exported-keys
    COPY --if-exists --keep-ts secure-boot/private-keys/ /secure-boot/private-keys
    COPY --if-exists --keep-ts secure-boot/public-keys/ /secure-boot/public-keys
    RUN chmod 0600 /secure-boot/exported-keys
    RUN chmod 0600 /secure-boot/private-keys
    RUN chmod 0644 /secure-boot/public-keys
    SAVE ARTIFACT --keep-ts /secure-boot AS LOCAL ./secure-boot

# Used to create the provider images. The --K8S_VERSION will be passed in the earthly build.
provider-image:
    FROM --platform=linux/${ARCH} +base-image
    # added PROVIDER_K8S_VERSION to fix missing image in ghcr.io/kairos-io/provider-*
    ARG IMAGE_REPO

    # Generic, version-agnostic kernel-header installer. Resolves the ABI-exact
    # headers for the kernel shipped in the base image, falling back to Ubuntu's
    # immutable snapshot archive when the live mirror has rotated the ABI out
    # (see scripts/install-kernel-headers.sh). Used by both the kubeadm and the
    # UPDATE_KERNEL paths below.
    COPY scripts/install-kernel-headers.sh /tmp/install-kernel-headers.sh
    RUN chmod 755 /tmp/install-kernel-headers.sh

    IF [ "$K8S_DISTRIBUTION" = "kubeadm" ] || [ "$K8S_DISTRIBUTION" = "kubeadm-fips" ] || [ "$K8S_DISTRIBUTION" = "nodeadm" ]
        ARG BASE_K8S_VERSION=$K8S_VERSION
        IF [ "$OS_DISTRIBUTION" = "ubuntu" ] &&  [ "$ARCH" = "amd64" ] && [ "$K8S_DISTRIBUTION" = "kubeadm" ]
            RUN /tmp/install-kernel-headers.sh
        END
    ELSE IF [ "$K8S_DISTRIBUTION" = "k3s" ]
        ARG K8S_DISTRIBUTION_TAG=$K3S_FLAVOR_TAG
        ARG BASE_K8S_VERSION=$K8S_VERSION-$K8S_DISTRIBUTION_TAG
    ELSE IF [ "$K8S_DISTRIBUTION" = "rke2" ]
        ARG K8S_DISTRIBUTION_TAG=$RKE2_FLAVOR_TAG
        ARG BASE_K8S_VERSION=$K8S_VERSION-$K8S_DISTRIBUTION_TAG
    END
    IF [ "$UPDATE_KERNEL" = true ]
        IF [ "$OS_DISTRIBUTION" = "ubuntu" ] &&  [ "$ARCH" = "amd64" ]
            RUN /tmp/install-kernel-headers.sh
        ELSE IF [ "$OS_DISTRIBUTION" = "opensuse-leap" ] || [ "$OS_DISTRIBUTION" = "sles" ]
            RUN zypper --non-interactive ref && \
                kernel=$(printf '%s\n' /lib/modules/* | xargs -n1 basename | sort -V | tail -1) && \
                echo "kernel module: $kernel" && \
                version=$(echo $kernel | sed 's/-default$//') && \
                echo "kernel version: $version" && \
                if ! zypper --non-interactive install --no-recommends kernel-default-devel-$version; then \
                    echo "Exact kernel-default-devel-$version not found, searching for closest match..."; \
                    match=$(zypper se -s kernel-default-devel | awk -F'|' '/kernel-default-devel/ && $3 ~ /^ *[0-9]/ {gsub(/^ +| +$/,"",$3); if (index($3,"'"$version"'")==1) print $3}' | sort -Vr | head -n1); \
                    if [ -n "$match" ]; then \
                        echo "Trying to install kernel-default-devel-$match"; \
                        zypper --non-interactive install --no-recommends kernel-default-devel-$match || echo "Failed to install kernel-default-devel-$match"; \
                    else \
                        echo "No matching kernel-default-devel package found, trying generic kernel-devel"; \
                        zypper --non-interactive install --no-recommends kernel-devel || echo "kernel development packages not available, continuing without them"; \
                    fi \
                fi
        ELSE IF [ "$OS_DISTRIBUTION" = "rhel" ]
            RUN yum clean all && yum makecache && \
                # Enable additional repositories that might contain kernel-devel packages
                yum-config-manager --enable ubi-8-baseos-rpms ubi-8-appstream-rpms ubi-8-codeready-builder-rpms && \
                # Try to add EPEL repository for additional packages
                yum install -y https://dl.fedoraproject.org/pub/epel/epel-release-latest-8.noarch.rpm || echo "EPEL repo not available" && \
                yum makecache && \
                kernel=$(printf '%s\n' /lib/modules/* | xargs -n1 basename | sort -V | tail -1) && echo "kernel version: $kernel" && \
                if ! yum install -y kernel-devel-$kernel; then \
                    echo "kernel-devel-$kernel not available, trying alternative packages" && \
                    yum install -y kernel-devel || \
                    echo "Trying to install from different source..." && \
                    yum install -y gcc make || echo "kernel development packages not available, continuing without them"; \
                fi
        END
    END


    COPY --if-exists overlay/files/etc/ /etc/
    IF [ -f /etc/logrotate.d/stylus.conf ]
        RUN chmod 644 /etc/logrotate.d/stylus.conf
    END

    DO +CHECK_SYSTEMD_VERSION --ARCH=$ARCH --BASE_IMAGE=$BASE_IMAGE --BUNDLE_K8S_AND_AGENT_PROVIDER=$BUNDLE_K8S_AND_AGENT_PROVIDER
    IF [ "$(cat /tmp/supports-systemd-extensions)" != "true" ]
        COPY --platform=linux/${ARCH} +kairos-provider-image/ /
        # Newer kairos providers place agent-provider-* at /usr/local/system/providers/
        # instead of /system/providers/. Move to /system/providers/ and remove the new
        # path so consumers always find the binary at the legacy location.
        RUN if ls /usr/local/system/providers/agent-provider-* >/dev/null 2>&1; then \
                mkdir -p /system/providers && \
                mv /usr/local/system/providers/agent-provider-* /system/providers/ && \
                rm -rf /usr/local/system/providers; \
            fi
        # Sentinel: presence indicates this provider image was built by CanvOS
        # with k8s bundled
        RUN mkdir -p /etc/spectro-sysext && touch /etc/spectro-sysext/k8s-and-agent-provider-bundled
    END
    COPY +stylus-image/etc/kairos/branding /etc/kairos/branding
    COPY --if-exists +stylus-image/etc/kairos/80_stylus.yaml /etc/kairos/80_stylus.yaml
    COPY +stylus-image/oem/stylus_config.yaml /etc/kairos/branding/stylus_config.yaml
    COPY +stylus-image/etc/elemental/config.yaml /etc/elemental/config.yaml
    COPY --if-exists "$EDGE_CUSTOM_CONFIG" /oem/.edge_custom_config.yaml

    # As part of PE-8315, kairos-provider binaries are in /usr/local/system/providers instead of earlier /system/providers.
    # To avoid breaking existing functionality for non systemd extensions supported paths we move the binary back to original path.
    IF [ "$(cat /tmp/supports-systemd-extensions)" != "true" ]
        IF [ "$IS_UKI" = "true" ]
            COPY +internal-slink/slink /usr/bin/slink
            COPY --keep-ts +install-k8s/output/ /k8s
            RUN slink --source /k8s/ --target /opt/k8s
            RUN rm -f /usr/bin/slink
            RUN rm -rf /k8s
            RUN ln -sf /opt/spectrocloud/bin/agent-provider-stylus /usr/local/bin/agent-provider-stylus
        ELSE
            COPY --keep-ts +install-k8s/output/ /
        END
    END

    RUN rm -f /etc/ssh/ssh_host_* /etc/ssh/moduli

    COPY (+third-party/etcdctl --binary=etcdctl) /usr/bin/

    RUN touch /etc/machine-id \
        && chmod 444 /etc/machine-id

    IF [ "$OS_DISTRIBUTION" = "ubuntu" ] && [ "$K8S_DISTRIBUTION" = "nodeadm" ]
        RUN apt-get update -y && apt-get install -y gnupg && \
            /opt/nodeadmutil/bin/nodeadm install -p iam-ra $K8S_VERSION && \
            /opt/nodeadmutil/bin/nodeadm install -p ssm $K8S_VERSION && \
            # ssm-setup-cli fails to install amazon-ssm-agent via snap after downloading the package
            # due to PID 1 not being systemd, so we do it manually
            find /opt/ssm -type f -name "amazon-ssm-agent.deb" -exec sudo dpkg -i {} \; && \
            apt-get remove gnupg -y && apt autoremove -y && \
            # nodeadm installs these bins under /usr/local/bin, which gets wiped during kairos upgrade,
            # so we install to /usr/bin and provider-nodeadm symlinks to /usr/local/bin
            mv /usr/local/bin/aws-iam-authenticator /usr/bin && \
            mv /usr/local/bin/aws_signing_helper /usr/bin && \
            # nodeadm is hardcoded to check for snap.amazon-ssm-agent.amazon-ssm-agent.service, so we alias it
            cp /lib/systemd/system/amazon-ssm-agent.service /etc/systemd/system/snap.amazon-ssm-agent.amazon-ssm-agent.service
    END

    IF $TWO_NODE
        # Install postgresql 16
        IF [ "$OS_DISTRIBUTION" = "ubuntu" ] &&  [ "$ARCH" = "amd64" ]
            RUN apt-get update && \
                echo "tzdata tzdata/Areas select Etc" | debconf-set-selections && \
                echo "tzdata tzdata/Zones/Etc select UTC" | debconf-set-selections && \
                DEBIAN_FRONTEND=noninteractive apt-get install -y ca-certificates curl && \
                install -d /usr/share/postgresql-common/pgdg && \
                curl -o /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc --fail https://www.postgresql.org/media/keys/ACCC4CF8.asc && \
                DEBIAN_FRONTEND=noninteractive apt-get install -y lsb-release && \
                echo "deb [signed-by=/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc] https://apt.postgresql.org/pub/repos/apt $(lsb_release -cs)-pgdg main" > /etc/apt/sources.list.d/pgdg.list && \
                apt-get update && \
                DEBIAN_FRONTEND=noninteractive apt-get install -y postgresql-16 postgresql-contrib-16 iputils-ping
        ELSE IF [ "$OS_DISTRIBUTION" = "opensuse-leap" ] && [ "$ARCH" = "amd64" ]
            RUN zypper --non-interactive --quiet addrepo --refresh -p 90 http://download.opensuse.org/repositories/server:database:postgresql/openSUSE_Tumbleweed/ PostgreSQL && \
                zypper --gpg-auto-import-keys ref && \
                zypper install -y postgresql-16 postgresql-server-16 postgresql-contrib iputils
        END

        # Install kine
        RUN mkdir -p /opt/spectrocloud/bin && \
            curl -L https://github.com/k3s-io/kine/releases/download/v${KINE_VERSION}/kine-amd64 | install -m 755 /dev/stdin /opt/spectrocloud/bin/kine

        # Ensure psql works ootb for the postgres user.
        # postgresql-common >= 294 creates the postgres user via systemd-sysusers and
        # relies on systemd-tmpfiles to create its home directory; tmpfiles only runs
        # when systemd is PID 1, which is not the case in this build container. The
        # home then falls to pg_createcluster and ends up root-owned, so the postgres
        # user cannot write into it. Make sure the home exists and belongs to postgres
        # before writing the profile (home path is taken from the passwd entry so this
        # also covers openSUSE's /var/lib/pgsql).
        RUN install -d -o postgres -g postgres -m 0755 "$(getent passwd postgres | cut -d: -f6)" && \
            su postgres -c 'echo "export PERL5LIB=/usr/share/perl/5.34:/etc/perl:/usr/lib/x86_64-linux-gnu/perl5/5.34:/usr/share/perl5:/usr/lib/x86_64-linux-gnu/perl/5.34:/usr/lib/x86_64-linux-gnu/perl-base" > ~/.bash_profile'

        # Ensure psql waits for the network to be online
        RUN sed -i 's/After=network.target/After=network-online.target/' /lib/systemd/system/postgresql@.service

        # Disable psql by default, Stylus will enable it when it needs it
        RUN systemctl disable postgresql
    END

    # Build-time helper only; don't ship it in the final image.
    RUN rm -f /tmp/install-kernel-headers.sh

    DO +DISTRUST_EMUDHRA

    SAVE IMAGE --push $IMAGE_PATH

provider-image-rootfs:
    FROM --platform=linux/${ARCH} +provider-image
    SAVE ARTIFACT --keep-own /. rootfs

build-provider-trustedboot-image:
    FROM --platform=linux/${ARCH} $AURORABOOT_IMAGE
    COPY --platform=linux/${ARCH} --keep-own +provider-image-rootfs/rootfs /build/image
    COPY secure-boot/enrollment/ secure-boot/private-keys/ secure-boot/public-keys/ /keys
    RUN mkdir -p /output
    RUN CMD="auroraboot" && \
        if [ "$DEBUG" = "true" ]; then CMD="$CMD --debug"; fi && \
        $CMD build-uki -t container -d /output \
            --boot-branding "$BRANDING" \
            --public-keys /keys \
            --sb-key /keys/db.key \
            --sb-cert /keys/db.pem \
            --tpm-pcr-private-key /keys/tpm2-pcr-private.pem \
            dir:/build/image
    SAVE ARTIFACT /output/* AS LOCAL ./trusted-boot/

stylus-image:
    FROM --platform=linux/${ARCH} $STYLUS_BASE
    SAVE ARTIFACT --keep-ts --keep-own  ./*
    # SAVE ARTIFACT /etc/kairos/branding
    # SAVE ARTIFACT /etc/elemental/config.yaml
    # SAVE ARTIFACT /oem/stylus_config.yaml

stylus-package-image:
    FROM --platform=linux/${ARCH} $STYLUS_PACKAGE_BASE
    SAVE ARTIFACT --keep-ts --keep-own  ./*

kairos-provider-image:
    IF [ "$K8S_DISTRIBUTION" = "kubeadm" ]
        ARG PROVIDER_BASE=$SPECTRO_PUB_REPO/edge/kairos-io/provider-kubeadm:$KUBEADM_PROVIDER_VERSION
    ELSE IF [ "$K8S_DISTRIBUTION" = "kubeadm-fips" ]
        ARG PROVIDER_BASE=$SPECTRO_PUB_REPO/edge/kairos-io/provider-kubeadm:$KUBEADM_PROVIDER_VERSION
    ELSE IF [ "$K8S_DISTRIBUTION" = "k3s" ]
        ARG PROVIDER_BASE=$SPECTRO_PUB_REPO/edge/kairos-io/provider-k3s:$K3S_PROVIDER_VERSION
    ELSE IF [ "$K8S_DISTRIBUTION" = "rke2" ] && $FIPS_ENABLED
        ARG PROVIDER_BASE=$SPECTRO_PUB_REPO/edge/kairos-io/provider-rke2:$RKE2_PROVIDER_VERSION
    ELSE IF [ "$K8S_DISTRIBUTION" = "rke2" ]
         ARG PROVIDER_BASE=$SPECTRO_PUB_REPO/edge/kairos-io/provider-rke2:$RKE2_PROVIDER_VERSION
    ELSE IF [ "$K8S_DISTRIBUTION" = "nodeadm" ]
         ARG PROVIDER_BASE=$SPECTRO_PUB_REPO/edge/kairos-io/provider-nodeadm:$NODEADM_PROVIDER_VERSION
    ELSE IF [ "$K8S_DISTRIBUTION" = "canonical" ]
         ARG PROVIDER_BASE=$SPECTRO_PUB_REPO/edge/kairos-io/provider-canonical:$CANONICAL_PROVIDER_VERSION
    END
    FROM --platform=linux/${ARCH} $PROVIDER_BASE
    SAVE ARTIFACT ./*

# base build image used to create the base image for all other image types
base-image:
    FROM DOCKERFILE --build-arg BASE=$BASE_IMAGE \
    --build-arg OS_DISTRIBUTION=$OS_DISTRIBUTION --build-arg OS_VERSION=$OS_VERSION \
    --build-arg HTTP_PROXY=$HTTP_PROXY --build-arg HTTPS_PROXY=$HTTPS_PROXY \
    --build-arg NO_PROXY=$NO_PROXY --build-arg DRBD_VERSION=$DRBD_VERSION .

    IF [ "$IS_JETSON" = "true" ]
        COPY cloudconfigs/mount.yaml /etc/kairos/mount.yaml
    END

    IF [ "$IS_UKI" = "true" ]
        # create empty boot directory to support services like longhorn which require /boot
        COPY cloudconfigs/80_stylus_uki.yaml /etc/kairos/80_stylus_uki.yaml
    END

    IF [ "$IS_MAAS" = "true" ]
        COPY cloudconfigs/80_stylus_maas.yaml /system/oem/80_stylus_maas.yaml
    END

    # Ship shim's MokManager onto the installed ESP. The Kairos installer copies
    # shim + GRUB to the EFI System Partition but not mmx64.efi, so MokManager
    # cannot launch and `mokutil --import` never reaches the enrollment screen.
    # The cloud-config seeds EFI/boot/mmx64.efi on the running system. UKI images
    # boot via systemd-boot and never load shim, so they are excluded.
    IF [ "$OS_DISTRIBUTION" = "ubuntu" ] && [ "$ARCH" = "amd64" ] && [ "$IS_UKI" = "false" ]
        COPY cloudconfigs/90_seed_mokmanager.yaml /system/oem/90_seed_mokmanager.yaml
    END

    # Ensure the Renesas xHCI (USB 3.0) host controller driver is bundled into the
    # initramfs so installation from USB media works on hardware using that chipset.
    # Must run before the distro dracut regeneration below so the driver is included.
    RUN mkdir -p /etc/dracut.conf.d && \
        printf '%s\n' 'hostonly="no"' 'add_drivers+=" xhci_pci_renesas "' 'force_drivers+=" xhci_pci_renesas "' > /etc/dracut.conf.d/99-usb-media.conf

    # OS == Ubuntu
    IF [ "$OS_DISTRIBUTION" = "ubuntu" ] &&  [ "$ARCH" = "amd64" ]
        # Note which FIPS userspace packages the base image ships (name or
        # version carries "fips"; kernel packages are handled separately
        # below), for the check after the package steps.
        IF [ "$FIPS_ENABLED" = "true" ]
            RUN dpkg-query -W -f '${db:Status-Status} ${binary:Package} ${Version}\n' | \
                awk '$1 == "installed" && tolower($2 " " $3) ~ /fips/ && $2 !~ /^linux-/ {print $2}' > /tmp/.fips-pkgs-base
        END

        RUN apt-get update && \
            DEBIAN_FRONTEND=noninteractive apt-get install --no-install-recommends \
                -o Dpkg::Options::="--force-confold" \
                -o Dpkg::Options::="--force-confdef" \
                snapd kbd zstd vim iputils-ping bridge-utils curl tcpdump ethtool rsyslog logrotate libpam-pwquality -y
            
        IF [ "$UBUNTU_PRO_ATTACH" = "true" ]
            # The token is mounted via Earthly's secret store as an env var
            # that lives only for the duration of this RUN. It is materialized
            # into an attach-config file using the shell builtin `printf`, so
            # the value never appears in any process argv (/proc/<pid>/cmdline)
            # or in docker build history. The env var is unset and the temp
            # file removed before the RUN exits, so nothing about the token
            # survives in the resulting layer. If `--secret UBUNTU_PRO_KEY`
            # is not supplied, Earthly aborts before this RUN is invoked.
            RUN --secret UBUNTU_PRO_KEY \
                sed -i '/^[[:space:]]*$/d' /etc/os-release && \
                umask 077 && \
                printf 'token: %s\n' "$UBUNTU_PRO_KEY" > /tmp/.pro-attach.yaml && \
                unset UBUNTU_PRO_KEY && \
                pro attach --attach-config /tmp/.pro-attach.yaml && \
                rm -f /tmp/.pro-attach.yaml
        END

        LET APT_UPGRADE_FLAGS="-y"
        IF [ "$UPDATE_KERNEL" = "false" ]
            RUN if dpkg -l "linux-image-generic-hwe-$OS_VERSION" > /dev/null; then apt-mark hold "linux-image-generic-hwe-$OS_VERSION" "linux-headers-generic-hwe-$OS_VERSION" "linux-generic-hwe-$OS_VERSION" ; fi && \
                if dpkg -l linux-image-generic > /dev/null; then apt-mark hold linux-image-generic linux-headers-generic linux-generic; fi
        ELSE
            SET APT_UPGRADE_FLAGS="-y --with-new-pkgs"
            RUN export DEBIAN_FRONTEND=noninteractive && \
                apt-get update && \
                apt-get install -y \
                    -o Dpkg::Options::="--force-confold" \
                    -o Dpkg::Options::="--force-confdef" \
                    linux-image-generic-hwe-$OS_VERSION
        END

        # https://www.reddit.com/r/Ubuntu/comments/1bd46t3/i_did_an_aptget_updateupgrade_but_the_kernel/
        # tldr: apt-get upgrade -y doesn't install new packages, so we need to use --with-new-pkgs

        IF [ "$IS_UKI" = "false" ]
            # DEBIAN_FRONTEND=noninteractive does not suppress dpkg conffile prompts.
            # The FIPS/STIG base images carry locally-modified conffiles (e.g. /etc/issue),
            # and when an apt upgrade ships new content for one of them, dpkg prompts on
            # stdin EOF in headless CI and fails with "end of file on stdin at conffile
            # prompt" (PE-9572). confdef+confold resolves every configure-time conffile
            # decision silently, keeping the on-disk (hardened) version when modified.
            RUN export DEBIAN_FRONTEND=noninteractive && \
                apt-get update && \
                apt-get upgrade $APT_UPGRADE_FLAGS \
                    -o Dpkg::Options::="--force-confold" \
                    -o Dpkg::Options::="--force-confdef" && \
                apt-get install --no-install-recommends -y \
                    -o Dpkg::Options::="--force-confold" \
                    -o Dpkg::Options::="--force-confdef" \
                    util-linux \ # Provides essential utilities for Linux systems, including disk management tools.
                    parted \ # Used for creating and managing disk partitions.
                    cloud-guest-utils \ # Includes utilities for cloud environments, such as resizing root partitions.
                    gawk \ # Required for text processing and scripting in build scripts.
                    fdisk \ # A partitioning tool for managing disk partitions.
                    gdisk \ # GPT partitioning tool, complementing fdisk for modern systems.
                    e2fsprogs \ # Provides tools for managing ext2/ext3/ext4 file systems.
                    dosfstools \ # Utilities for creating and checking FAT file systems.
                    xfsprogs \ # Provides tools for creating and checking XFS file systems.
                    rsync \ # Used for efficient file synchronization and transfer.
                    cryptsetup-bin mokutil \ # cryptsetup-bin sets up encrypted disks; mokutil manages MOK enrollment.
                    udev && \ # Device manager for the Linux kernel, required for managing device nodes.
                latest_kernel=$(printf '%s\n' /lib/modules/* | xargs -n1 basename | sort -V | tail -1 | awk -F '-' '{print $1"-"$2}') && \
                if [ "$FIPS_ENABLED" = "true" ]; then \
                    # When FIPS is enabled, we need to remove any non-FIPS kernel packages (e.g., 5.15 HWE) to avoid conflicts.
                    # However, some kernel packages may be held (apt-mark hold), which causes `apt-get purge` to fail with:
                    #   "E: Held packages were changed and -y was used without --allow-change-held-packages."
                    # To fix this, we first unhold all matching non-FIPS and non-latest kernel packages before purging them.
                    # This ensures a clean, FIPS-only environment without apt resolver errors.
                    for pkg in $(dpkg -l | awk '/^.i\s+linux-(image|headers|modules)/ {print $2}' \
                        | grep -v "$latest_kernel" | grep -v fips); do \
                        apt-mark unhold "$pkg" || true; \
                    done && \
                    apt-get purge -y $(dpkg -l | awk '/^.i\s+linux-(image|headers|modules)/ {print $2}' | grep -v "${latest_kernel}" | grep -v fips); \
                else \
                    apt-get purge -y $(dpkg -l | awk '/^ii\s+linux-(image|headers|modules)/ {print $2}' | grep -v "${latest_kernel}"); \
                fi && \
                apt-get autoremove -y && \
                rm -rf /var/lib/apt/lists/*
            RUN kernel=$(ls /boot/vmlinuz-* | tail -n1) && \
           	ln -sf "${kernel#/boot/}" /boot/vmlinuz
            # AIL-1594: PSP 13.0.15 firmware for AMD Instinct MI350P (PCI 1002:75a8).
            # Ubuntu 24.04's linux-firmware package lacks psp_13_0_15_{sos,ta}.bin, so
            # the in-tree amdgpu driver fails GPU init on MI350P. Installed on every
            # non-UKI Ubuntu amd64 image (~0.5 MiB, only amdgpu reads it, so
            # NVIDIA/non-AMD systems are unaffected). Must run BEFORE dracut below so
            # the initrd carries the blobs if amdgpu probes from initrd. The script
            # skips any file already present with the expected sha256.
            COPY scripts/install-amdgpu-psp-firmware.sh /tmp/install-amdgpu-psp-firmware.sh
            RUN chmod 755 /tmp/install-amdgpu-psp-firmware.sh && \
                /tmp/install-amdgpu-psp-firmware.sh && \
                rm -f /tmp/install-amdgpu-psp-firmware.sh

            # Skip dracut when FIPS is enabled - the Dockerfile will include custom dracut modules.fips
            IF [ "$FIPS_ENABLED" = "false" ]
                RUN kernel=$(printf '%s\n' /lib/modules/* | xargs -n1 basename | sort -V | tail -1) && \
                   dracut -f "/boot/initrd-${kernel}" "${kernel}" && \
                   ln -sf "initrd-${kernel}" /boot/initrd
            END
            RUN kernel=$(printf '%s\n' /lib/modules/* | xargs -n1 basename | sort -V | tail -1) && \
           	depmod -a "${kernel}"

            RUN if [ ! -f /usr/bin/grub2-editenv ]; then \
                ln -s /usr/sbin/grub-editenv /usr/bin/grub2-editenv; \
            fi

            # Fail the build if shim-signed did not provide MokManager, otherwise
            # the 90_seed_mokmanager.yaml stage would silently do nothing.
            RUN ls /usr/lib/shim/mmx64.efi* >/dev/null 2>&1 || \
                { echo "ERROR: shim-signed did not provide mmx64.efi under /usr/lib/shim/"; exit 1; }
        END

        # NVIDIA GPU driver + DKMS kernel modules, built against the now-finalized
        # image kernel. Runs here (not in the Dockerfile) so the kernel is settled
        # first. Reuses install-kernel-headers.sh for ABI-exact headers.
        IF [ "$INSTALL_NVIDIA_GPU_DRIVERS" = "true" ]
            COPY scripts/install-kernel-headers.sh /tmp/install-kernel-headers.sh
            COPY scripts/install-nvidia-drivers.sh /tmp/install-nvidia-drivers.sh
            COPY scripts/sign-kernel-modules.sh /tmp/sign-kernel-modules.sh
            IF [ "$GPU_MODULE_SIGNING" = "off" ]
                RUN chmod 755 /tmp/install-kernel-headers.sh /tmp/install-nvidia-drivers.sh && \
                    GPU_MODULE_SIGNING=off \
                    NVIDIA_DRIVER_BRANCH="$NVIDIA_DRIVER_BRANCH" \
                    NVIDIA_DRIVER_TYPE="$NVIDIA_DRIVER_TYPE" \
                    NVIDIA_USE_CUDA_REPO="$NVIDIA_USE_CUDA_REPO" \
                    NVIDIA_INSTALL_FABRICMANAGER="$NVIDIA_INSTALL_FABRICMANAGER" \
                    NVIDIA_INSTALL_IMEX="$NVIDIA_INSTALL_IMEX" \
                    NVIDIA_INSTALL_CONTAINER_TOOLKIT="$NVIDIA_INSTALL_CONTAINER_TOOLKIT" \
                    NVIDIA_REBUILD_INITRD="$NVIDIA_REBUILD_INITRD" \
                    /tmp/install-nvidia-drivers.sh && \
                    rm -f /tmp/install-nvidia-drivers.sh /tmp/install-kernel-headers.sh /tmp/sign-kernel-modules.sh
            ELSE
                # Two RUNs, so the signing key never shares a process tree with the
                # third-party package scripts (NVIDIA / Ubuntu postinst, DKMS) that
                # the install script executes:
                #   1. install + build the modules, no key present;
                #   2. a RUN that signs the built modules in place (extract-sign-
                #      reinsert) and verifies them. The key arrives as an Earthly
                #      secret (env var that exists only for that RUN; never a build
                #      arg, a layer, the cache key or `docker history`).
                # If MOK_PRIV / MOK_DER are missing, Earthly aborts before RUN 2,
                # and the helper fails on a missing or mismatched key. Either way
                # no unsigned image is produced.
                RUN chmod 755 /tmp/install-kernel-headers.sh /tmp/install-nvidia-drivers.sh && \
                    GPU_MODULE_SIGNING=required \
                    GPU_MODULE_SIGNING_DEFERRED=1 \
                    NVIDIA_DRIVER_BRANCH="$NVIDIA_DRIVER_BRANCH" \
                    NVIDIA_DRIVER_TYPE="$NVIDIA_DRIVER_TYPE" \
                    NVIDIA_USE_CUDA_REPO="$NVIDIA_USE_CUDA_REPO" \
                    NVIDIA_INSTALL_FABRICMANAGER="$NVIDIA_INSTALL_FABRICMANAGER" \
                    NVIDIA_INSTALL_IMEX="$NVIDIA_INSTALL_IMEX" \
                    NVIDIA_INSTALL_CONTAINER_TOOLKIT="$NVIDIA_INSTALL_CONTAINER_TOOLKIT" \
                    NVIDIA_REBUILD_INITRD="$NVIDIA_REBUILD_INITRD" \
                    /tmp/install-nvidia-drivers.sh && \
                    rm -f /tmp/install-nvidia-drivers.sh /tmp/install-kernel-headers.sh
                RUN --secret MOK_PRIV --secret MOK_DER \
                    kver=$(printf '%s\n' /lib/modules/* | xargs -n1 basename | sort -V | tail -1) && \
                    find "/lib/modules/${kver}/updates" -name 'nvidia*.ko*' | grep -q . && \
                    echo "Signing NVIDIA kernel modules for ${kver} (Secure Boot); key supplied as an Earthly secret" && \
                    GPU_MODULE_SIGN_CERT_SHA256="$GPU_MODULE_SIGN_CERT_SHA256" \
                    GPU_MODULE_SIGN_STATUS_FILE=/etc/canvos/gpu-module-signing.status \
                        bash /tmp/sign-kernel-modules.sh sign "${kver}" "/lib/modules/${kver}/updates" && \
                    GPU_MODULE_SIGN_CERT_SHA256="$GPU_MODULE_SIGN_CERT_SHA256" \
                        bash /tmp/sign-kernel-modules.sh export-cert /etc/canvos/gpu-module-signer.der && \
                    GPU_MODULE_SIGN_CERT_FILE=/etc/canvos/gpu-module-signer.der \
                        bash /tmp/sign-kernel-modules.sh verify "/lib/modules/${kver}/updates" && \
                    rm -f /tmp/sign-kernel-modules.sh
            END
        END

        # AMD Instinct GPU driver (amdgpu-dkms) + kernel module, built against the
        # now-finalized image kernel. Mutually exclusive with the NVIDIA block above.
        IF [ "$INSTALL_AMD_GPU_DRIVERS" = "true" ]
            # dkms mode with a pre-built artifact (default path when earthly.sh
            # produced one via scripts/prebuild-amdgpu-artifact.sh). Buildkit's
            # RUN sandbox breaks AMD's amdgpu-dkms ./configure heredoc probe --
            # see docs/amd-gpu-airgapped.md. The prebuild runs on the host in a
            # plain `docker run --privileged` against the same base image, and
            # this stage just extracts the resulting modules + firmware + drop-ins.
            IF [ "$AMDGPU_DRIVER_SOURCE" = "dkms" ] && [ "$AMDGPU_ARTIFACT_PATH" != "" ]
                COPY scripts/install-amdgpu-drivers.sh /tmp/install-amdgpu-drivers.sh
                COPY scripts/sign-kernel-modules.sh /tmp/sign-kernel-modules.sh
                COPY "$AMDGPU_ARTIFACT_PATH" /tmp/amdgpu-artifact.tar.gz
                # The artifact was signed on the build host (scripts/prebuild-amdgpu-artifact.sh).
                # No key is needed here: install-amdgpu-drivers.sh verifies every module in the
                # artifact against the pinned GPU_MODULE_SIGN_CERT_SHA256 and fails the build
                # if any is unsigned or signed by another key.
                RUN --privileged \
                    chmod 755 /tmp/install-amdgpu-drivers.sh && \
                    AMDGPU_DRIVER_SOURCE=dkms \
                    AMDGPU_DRIVER_RELEASE="$AMDGPU_DRIVER_RELEASE" \
                    AMDGPU_REBUILD_INITRD="$AMDGPU_REBUILD_INITRD" \
                    AMDGPU_INSTALL_SMI="$AMDGPU_INSTALL_SMI" \
                    GPU_MODULE_SIGNING="$GPU_MODULE_SIGNING" \
                    GPU_MODULE_SIGN_CERT_SHA256="$GPU_MODULE_SIGN_CERT_SHA256" \
                    AMDGPU_ARTIFACT_PATH=/tmp/amdgpu-artifact.tar.gz \
                    /tmp/install-amdgpu-drivers.sh && \
                    rm -f /tmp/install-amdgpu-drivers.sh /tmp/amdgpu-artifact.tar.gz /tmp/sign-kernel-modules.sh
            ELSE
                # inbox mode, OR dkms mode without a pre-built artifact (which
                # will fail in buildkit's sandbox, but we let install-amdgpu-
                # drivers.sh emit its own clear error rather than short-circuit
                # here). install-kernel-headers.sh is only needed for the
                # in-buildkit DKMS path; inbox mode doesn't use it.
                COPY scripts/install-kernel-headers.sh /tmp/install-kernel-headers.sh
                COPY scripts/install-amdgpu-drivers.sh /tmp/install-amdgpu-drivers.sh
                COPY scripts/sign-kernel-modules.sh /tmp/sign-kernel-modules.sh
                # No key is available here, so in required mode the in-buildkit DKMS path
                # fails rather than producing unsigned modules. Inbox mode keeps Ubuntu's
                # own (distro-signed) in-tree driver and is not touched by module signing.
                RUN --privileged \
                    chmod 755 /tmp/install-kernel-headers.sh /tmp/install-amdgpu-drivers.sh && \
                    AMDGPU_DRIVER_SOURCE="$AMDGPU_DRIVER_SOURCE" \
                    AMDGPU_DRIVER_RELEASE="$AMDGPU_DRIVER_RELEASE" \
                    AMDGPU_REBUILD_INITRD="$AMDGPU_REBUILD_INITRD" \
                    AMDGPU_INSTALL_SMI="$AMDGPU_INSTALL_SMI" \
                    GPU_MODULE_SIGNING="$GPU_MODULE_SIGNING" \
                    /tmp/install-amdgpu-drivers.sh && \
                    rm -f /tmp/install-amdgpu-drivers.sh /tmp/install-kernel-headers.sh /tmp/sign-kernel-modules.sh
            END
        END

        # kdump and pstore, Ubuntu 24.04 amd64 only (this sits in the ubuntu + amd64 block).
        # kdump is not in FIPS/CIS images (hardening disables kdump) or UKI images.
        IF [ "$OS_VERSION" = "24" ] || [ "$OS_VERSION" = "24.04" ]
            IF [ "$IS_UKI" = "false" ] && [ "$FIPS_ENABLED" = "false" ] && [ "$CIS_HARDENING" = "false" ]
                DO +KDUMP_UBUNTU --ARCH=$ARCH --BASE_IMAGE=$BASE_IMAGE
            END
            # pstore records to the persistent journal on every non-UKI image, kdump or not
            # (FIPS, STIG and CIS included).
            IF [ "$IS_UKI" = "false" ]
                COPY overlay/pstore/usr /usr
            END
        END

        IF [ "$CIS_HARDENING" = "true" ]
            COPY cis-harden/harden.sh /tmp/harden.sh
            RUN /tmp/harden.sh && rm /tmp/harden.sh
        END

        # The FIPS userspace has no repo behind it once Ubuntu Pro is detached
        # from the base image, and the stock archive carries higher version
        # numbers for the same packages. The FIPS base image holds them so the
        # package steps above leave them alone. Fail the build if one of them
        # was still replaced by a non-FIPS build, e.g. on a base image built
        # before the hold was added.
        IF [ "$FIPS_ENABLED" = "true" ]
            RUN if [ ! -f /tmp/.fips-pkgs-base ]; then \
                    echo "ERROR: the FIPS package list recorded at the start of the package steps is missing; cannot verify the FIPS packages" >&2 && \
                    exit 1; \
                fi && \
                if [ ! -s /tmp/.fips-pkgs-base ]; then \
                    echo "WARNING: FIPS_ENABLED=true but the base image ships no FIPS userspace packages; nothing to verify" >&2; \
                fi && \
                replaced="" && \
                for pkg in $(cat /tmp/.fips-pkgs-base); do \
                    if dpkg-query -W -f '${db:Status-Status} ${binary:Package} ${Version}\n' "$pkg" 2>/dev/null | \
                        awk '$1 == "installed" && tolower($2 " " $3) !~ /fips/ {bad=1} END {exit !bad}'; then \
                        replaced="$replaced $pkg"; \
                    fi; \
                done && \
                rm -f /tmp/.fips-pkgs-base && \
                if [ -n "$replaced" ]; then \
                    echo "ERROR: FIPS packages were replaced by non-FIPS builds:$replaced" >&2 && \
                    echo "Use a FIPS base image that holds its FIPS packages (see ubuntu-fips/)." >&2 && \
                    exit 1; \
                fi
        END

        IF [ "$UBUNTU_PRO_ATTACH" = "true" ]
            # Detach the entitlement, then scrub any on-disk traces. `pro` may
            # echo or log token fragments under /var/log/ubuntu-advantage* and
            # leave private state under /var/lib/ubuntu-advantage/private; we
            # truncate those so the resulting image carries no residue.
            RUN pro detach --assume-yes && \
                find /var/log -maxdepth 3 -name 'ubuntu-advantage*' -type f -exec sh -c ': > "$1"' _ {} \; 2>/dev/null || true && \
                rm -rf /var/lib/ubuntu-advantage/private 2>/dev/null || true && \
                rm -f /tmp/.pro-attach.yaml 2>/dev/null || true
        END

    # OS == Opensuse
    ELSE IF [ "$OS_DISTRIBUTION" = "opensuse-leap" ] && [ "$ARCH" = "amd64" ]
        # Enable or Disable Kernel Updates
        IF [ "$UPDATE_KERNEL" = "false" ]
            RUN zypper al kernel-de*
        END

        RUN zypper refresh && zypper update -y

        IF [ -e "/usr/bin/dracut" ]
            RUN --no-cache kernel=$(printf '%s\n' /lib/modules/* | xargs -n1 basename | sort -V | tail -1) && depmod -a "${kernel}"
            RUN --no-cache kernel=$(printf '%s\n' /lib/modules/* | xargs -n1 basename | sort -V | tail -1) && dracut -f "/boot/initrd-${kernel}" "${kernel}" && ln -sf "initrd-${kernel}" /boot/initrd
        END

        RUN zypper install -y zstd vim iputils bridge-utils curl ethtool tcpdump && \
            zypper cc && \
            zypper clean
    END

    IF [ "$OS_DISTRIBUTION" = "opensuse-leap" ] || [ "$OS_DISTRIBUTION" = "sles" ]
        RUN zypper install -y apparmor-parser apparmor-profiles rsyslog logrotate
        RUN zypper cc && \
            zypper clean
        RUN if [ ! -e /usr/bin/apparmor_parser ]; then cp /sbin/apparmor_parser /usr/bin/apparmor_parser; fi
    END

    IF [ "$OS_DISTRIBUTION" = "rhel" ]
        # Ensure the packages are present; do not install-or-upgrade (PE-9573).
        # FIPS/STIG ISO builds run without RHSM entitlements, so only anonymous
        # UBI + EPEL repos are reachable here, and UBI carries no rsyslog-gnutls
        # update. Upgrading rsyslog past the base image's strict
        # rsyslog-gnutls Requires: rsyslog pin therefore cannot resolve; the
        # errata cycle belongs in base image bumps, not this step. rpm -q
        # short-circuits when the frozen base already ships the package.
        RUN for pkg in openssl rsyslog logrotate; do rpm -q $pkg >/dev/null 2>&1 || yum install -y $pkg; done
    END

    DO +OS_RELEASE --OS_VERSION=$KAIROS_VERSION

    DO +KAIROS_RELEASE --OS_VERSION=$OS_VERSION --OS_DISTRIBUTION=$OS_DISTRIBUTION --ARCH=$ARCH --IS_MAAS=$IS_MAAS

    RUN find /var/cache -mindepth 1 -maxdepth 1 ! -name 'cracklib' -exec rm -rf {} + && \
        journalctl --vacuum-size=1K && \
        rm -rf /etc/machine-id && \
        rm -rf /var/lib/dbus/machine-id
    RUN touch /etc/machine-id && \
        chmod 444 /etc/machine-id
    RUN rm /tmp/* -rf

    IF [ "$IS_UKI" != "true" ]
        IF [ "$DISABLE_SELINUX" = "true" ]
        # Ensure SElinux gets disabled
            RUN if grep "security=selinux" /etc/cos/bootargs.cfg > /dev/null; then sed -i 's/security=selinux //g' /etc/cos/bootargs.cfg; fi &&\
                if grep "selinux=1" /etc/cos/bootargs.cfg > /dev/null; then sed -i 's/selinux=1/selinux=0/g' /etc/cos/bootargs.cfg; fi
        END

        # Enable cgroup v2 (unified hierarchy) — required for Kubernetes >= 1.31 (deprecated in 1.31, hard-fail in 1.35)
        RUN if ! grep -Fq "systemd.unified_cgroup_hierarchy=1" /etc/cos/bootargs.cfg; then \
                sed -i 's|\(set baseCmd="[^"]*\)"|\1 systemd.unified_cgroup_hierarchy=1"|' /etc/cos/bootargs.cfg; \
            fi

        # Boot FIPS builds with the kernel in FIPS mode. Every grub menu entry
        # sources bootargs.cfg, so active, passive, recovery, reset and
        # registration boots all get fips=1 without relying on user-data
        # (cloud images are provisioned by reset, where
        # install.grub_options.extra_cmdline is never applied).
        IF [ "$FIPS_ENABLED" = "true" ]
            RUN if ! grep -Eq '^[[:space:]]*set baseCmd="[^"]*fips=1' /etc/cos/bootargs.cfg; then \
                    sed -i 's|\(set baseCmd="[^"]*\)"|\1 fips=1"|' /etc/cos/bootargs.cfg; \
                fi && \
                if ! grep -Eq '^[[:space:]]*set baseCmd="[^"]*fips=1' /etc/cos/bootargs.cfg; then \
                    echo "ERROR: could not add fips=1 to /etc/cos/bootargs.cfg (no baseCmd line to extend)" >&2 && \
                    exit 1; \
                fi
        END

        # Block nouveau at the kernel command line on every build.
        #
        # nouveau: modern NVIDIA data-center GPUs (Ada/Hopper/Blackwell)
        # hang in GSP init when initramfs udev auto-loads nouveau before
        # switchroot, stalling systemd-udev-settle indefinitely. Applied
        # unconditionally — the image may be installed onto NVIDIA hardware
        # even when INSTALL_NVIDIA_GPU_DRIVERS=false. rd.driver.blacklist=
        # is the load-bearing flag (dracut honors it before udev fires);
        # modprobe.blacklist= is belt-and-braces for post-switchroot.
        # Harmless when no NVIDIA GPU is present.
        #
        RUN if ! grep -Fq "rd.driver.blacklist=nouveau" /etc/cos/bootargs.cfg; then \
                sed -i 's|\(set baseCmd="[^"]*\)"|\1 rd.driver.blacklist=nouveau modprobe.blacklist=nouveau nouveau.modeset=0"|' /etc/cos/bootargs.cfg; \
            fi

        # Optionally drop the default serial console from the kernel cmdline.
        #
        # /etc/cos/bootargs.cfg lives inside the active/passive image and is
        # sourced by GRUB from the image on every boot, so it has to be changed
        # here at build time — edits made on a running system do not persist.
        # setExtraConsole defaults baseExtraConsole to "console=ttyS0";
        # baseCmd already carries console=tty1. A ttyS0 that is missing,
        # uninitialized, or blocked by hardware flow control stalls boot on
        # synchronous serial writes (AIL-1718). Platforms with no serial
        # console (PAIL) set ENABLE_SERIAL_CONSOLE=false.
        #
        # Fail closed if the expected default is still there after the sed.
        IF [ "$ENABLE_SERIAL_CONSOLE" = "false" ]
            RUN sed -i 's|^\([[:space:]]*set baseExtraConsole=\)"console=ttyS0"[[:space:]]*$|\1""|' /etc/cos/bootargs.cfg && \
                if grep -Eq '^[[:space:]]*set baseExtraConsole="console=ttyS0"[[:space:]]*$' /etc/cos/bootargs.cfg; then \
                    echo "ERROR: ENABLE_SERIAL_CONSOLE=false but console=ttyS0 is still in /etc/cos/bootargs.cfg" >&2; \
                    exit 1; \
                fi
        END
    END

KAIROS_RELEASE:
    COMMAND
    ARG OS_VERSION
    ARG OS_DISTRIBUTION
    ARG ARCH
    ARG IS_MAAS=false
    # Build dynamic KAIROS_IMAGE_LABEL based on OS version, arch, and MAAS flag
    # Format: {OS_VERSION}-standard-{ARCH}-generic{MAAS_SUFFIX}
    # For Ubuntu, OS_VERSION is the major version (e.g., "22"), so we format it as "22.04"
    IF [ "$OS_DISTRIBUTION" = "ubuntu" ]
        IF [ "$OS_VERSION" = "22" ] || [ "$OS_VERSION" = "20" ]
            IF [ "$IS_MAAS" = "true" ]
                LET KAIROS_IMAGE_LABEL="${OS_VERSION}.04-standard-${ARCH}-generic-maas"
            ELSE
                LET KAIROS_IMAGE_LABEL="${OS_VERSION}.04-standard-${ARCH}-generic"
            END
        ELSE
            IF [ "$IS_MAAS" = "true" ]
                LET KAIROS_IMAGE_LABEL="${OS_VERSION}-standard-${ARCH}-generic-maas"
            ELSE
                LET KAIROS_IMAGE_LABEL="${OS_VERSION}-standard-${ARCH}-generic"
            END
        END
    ELSE
        IF [ "$IS_MAAS" = "true" ]
            LET KAIROS_IMAGE_LABEL="${OS_VERSION}-standard-${ARCH}-generic-maas"
        ELSE
            LET KAIROS_IMAGE_LABEL="${OS_VERSION}-standard-${ARCH}-generic"
        END
    END
    RUN if [ -f /etc/kairos-release ]; then \
            sed -i 's/^KAIROS_NAME=.*/KAIROS_NAME="kairos-core-'"$OS_DISTRIBUTION"'-'"$OS_VERSION"'"/' /etc/kairos-release; \
            sed -i '/^KAIROS_IMAGE_LABEL=/d' /etc/kairos-release; \
            echo 'KAIROS_IMAGE_LABEL="'"$KAIROS_IMAGE_LABEL"'"' >> /etc/kairos-release; \
        else \
            echo 'KAIROS_NAME="kairos-core-'"$OS_DISTRIBUTION"'-'"$OS_VERSION"'"' >> /etc/kairos-release; \
            echo 'KAIROS_IMAGE_LABEL="'"$KAIROS_IMAGE_LABEL"'"' >> /etc/kairos-release; \
        fi

# Used to build the installer image. The installer ISO will be created from this.
iso-image:
    FROM --platform=linux/${ARCH} +base-image
    ARG IS_CLOUD_IMAGE=false
    ARG IMAGE_REGISTRY

    # NOTE: intentionally do NOT pass --BUNDLE_K8S_AND_AGENT_PROVIDER here — the
    # ISO always uses the real systemd probe (provider-image concern only).
    DO +CHECK_SYSTEMD_VERSION --ARCH=$ARCH --BASE_IMAGE=$BASE_IMAGE

    IF [ "$IS_UKI" = "false" ]
        COPY --keep-ts --platform=linux/${ARCH} +stylus-image/ /
    ELSE
        COPY --keep-ts --platform=linux/${ARCH} +stylus-image/ /
        RUN find /opt/spectrocloud/bin/. ! -name 'agent-provider-stylus' -type f -exec rm -f {} +
        RUN rm -f /usr/bin/luet
    END
    COPY overlay/files/ /

    IF [ "$IS_CLOUD_IMAGE" = "true" ]
        COPY cloud-images/workaround/grubmenu.cfg /etc/kairos/branding/grubmenu.cfg
        COPY cloud-images/workaround/custom-post-reset.yaml /system/oem/custom-post-reset.yaml
        RUN mkdir -p /opt/spectrocloud/scripts
        COPY cloudconfigs/cloud-content.sh /opt/spectrocloud/scripts/cloud-content.sh
        RUN chmod 755 /opt/spectrocloud/scripts/cloud-content.sh
        COPY cloudconfigs/cloud-extend-persistent.sh /opt/spectrocloud/scripts/cloud-extend-persistent.sh
        RUN chmod 755 /opt/spectrocloud/scripts/cloud-extend-persistent.sh

        # Add local-ui if provided (extract it directly to the image)
        # Note: local-ui is handled directly in the iso-image build, not via content partition
        COPY --if-exists local-ui.tar /opt/spectrocloud/
        RUN if [ -f /opt/spectrocloud/local-ui.tar ]; then \
            tar -xf /opt/spectrocloud/local-ui.tar -C /opt/spectrocloud && \
            rm -f /opt/spectrocloud/local-ui.tar; \
        fi
    END

    IF [ -f /etc/logrotate.d/stylus.conf ]
        RUN chmod 644 /etc/logrotate.d/stylus.conf
    END

    # For MAAS builds, install maas-content.sh script and handle local-ui
    IF [ "$IS_MAAS" = "true" ]
        RUN mkdir -p /opt/spectrocloud/scripts
        COPY cloudconfigs/maas-content.sh /opt/spectrocloud/scripts/maas-content.sh
        RUN chmod 755 /opt/spectrocloud/scripts/maas-content.sh
        
        # Add local-ui if provided (extract it directly to the image)
        COPY --if-exists local-ui.tar /opt/spectrocloud/
        RUN if [ -f /opt/spectrocloud/local-ui.tar ]; then \
            tar -xf /opt/spectrocloud/local-ui.tar -C /opt/spectrocloud && \
            rm -f /opt/spectrocloud/local-ui.tar; \
        fi
    END


    IF [ "$(cat /tmp/supports-systemd-extensions)" = "true" ] && \
       [ "$OS_DISTRIBUTION" = "ubuntu" ] && \
       [ "$ARCH" = "amd64" ] && [ "$IS_UKI" = "true" ]
        COPY scripts/install-kernel-headers.sh /tmp/install-kernel-headers.sh
        RUN chmod 755 /tmp/install-kernel-headers.sh
        RUN /tmp/install-kernel-headers.sh
        RUN rm -rf /tmp/install-kernel-headers.sh /var/lib/apt/lists/* /var/cache/apt/archives/*.deb
    END

    RUN rm -f /etc/ssh/ssh_host_* /etc/ssh/moduli
    RUN touch /etc/machine-id \
        && chmod 444 /etc/machine-id

    DO +DISTRUST_EMUDHRA

    # Only push image if not building for MAAS (MAAS uses local image via --load)
    IF [ "$IS_MAAS" = "false" ]
        SAVE IMAGE palette-installer-image:$IMAGE_TAG
    ELSE
        SAVE IMAGE index.docker.io/library/palette-installer-image:latest
    END

cloud-image:
    ARG IS_CLOUD_IMAGE=true

    FROM --allow-privileged earthly/dind:alpine-3.19-docker-25.0.5-r0
    # Copy the config file first if it exists
    COPY --if-exists +validate-user-data/user-data /config.yaml
    # Copy content partition script
    COPY cloud-images/scripts/add-content-partition.sh /add-content-partition.sh
    RUN chmod +x /add-content-partition.sh && \
        ls -la /add-content-partition.sh && \
        head -n 1 /add-content-partition.sh
    # Copy content files, SPC, and edge-config if they exist
    # Note: content-* directories need to be copied preserving their names
    # Note: local-ui is handled directly in the iso-image build, not via content partition
    COPY --if-exists content-*/ /workdir/
    COPY --if-exists "$CLUSTERCONFIG" /workdir/spc.tgz
    COPY --if-exists "$EDGE_CUSTOM_CONFIG" /workdir/edge_custom_config.yaml
    WORKDIR /workdir

    # Create a default config.yaml if it doesn't exist. This is needed to avoid auroraboot from creating its own default cloud-config.
    RUN if [ ! -f /config.yaml ]; then echo "#cloud-config" > /config.yaml; fi
    WITH DOCKER \
        --pull $AURORABOOT_IMAGE \
        --load index.docker.io/library/palette-installer-image:latest=(+iso-image --IS_CLOUD_IMAGE=true)
        RUN mkdir -p /output && \
            docker run --rm \
                -v /var/run/docker.sock:/var/run/docker.sock \
                -v /config.yaml:/config.yaml:ro \
                -v /output:/aurora \
                --net host \
                --privileged \
                $AURORABOOT_IMAGE \
                --debug \
                --set "disable_http_server=true" \
                --set "container_image=docker://index.docker.io/library/palette-installer-image:latest" \
                --set "disable_netboot=true" \
                --set "disk.raw=true" \
                --set "state_dir=/aurora" \
                --cloud-config /config.yaml && \
            echo "=== Finding raw image created by auroraboot ===" && \
            RAW_IMG=$(find /output -type f \( -name "*.raw" -o -name "*.img" \) | head -n1) && \
            if [ -z "$RAW_IMG" ]; then \
                echo "Error: No raw image found in /output" >&2; \
                ls -laR /output; \
                exit 1; \
            fi && \
            echo "Found raw image: $RAW_IMG" && \
            echo "=== Adding COS_CONTENT partition ===" && \
            apk add --no-cache qemu-img parted multipath-tools dosfstools e2fsprogs util-linux coreutils device-mapper bash rsync gptfdisk && \
            echo "=== Debug: Checking for content files ===" && \
            echo "Current directory: $(pwd)" && \
            echo "Content directories:" && \
            ls -la /workdir/content-* 2>/dev/null || echo "No content-* directories found" && \
            echo "Files in /workdir:" && \
            ls -la /workdir/ 2>/dev/null || echo "Cannot list /workdir" && \
            CLUSTERCONFIG_FILE="" && \
            if [ -f /workdir/spc.tgz ]; then CLUSTERCONFIG_FILE="/workdir/spc.tgz"; echo "Found SPC file: $CLUSTERCONFIG_FILE"; fi && \
            EDGE_CUSTOM_CONFIG_FILE="" && \
            if [ -f /workdir/edge_custom_config.yaml ]; then EDGE_CUSTOM_CONFIG_FILE="/workdir/edge_custom_config.yaml"; echo "Found EDGE_CUSTOM_CONFIG: $EDGE_CUSTOM_CONFIG_FILE"; fi && \
            echo "=== Running add-content-partition.sh ===" && \
            echo "Checking script location..." && \
            ls -la /add-content-partition.sh 2>&1 || echo "Script not found at /add-content-partition.sh" && \
            if [ ! -f /add-content-partition.sh ]; then \
                echo "Error: Script /add-content-partition.sh not found" >&2; \
                echo "Checking for script in common locations:" >&2; \
                find / -name "add-content-partition.sh" 2>/dev/null | head -5 || echo "Script not found anywhere" >&2; \
                exit 1; \
            fi && \
            echo "Script found, checking permissions..." && \
            ls -la /add-content-partition.sh && \
            CLUSTERCONFIG="$CLUSTERCONFIG_FILE" \
            EDGE_CUSTOM_CONFIG="$EDGE_CUSTOM_CONFIG_FILE" \
            bash /add-content-partition.sh "$RAW_IMG" || { \
                echo "Error: Failed to add content partition. Build cannot continue." >&2; \
                echo "Debug info:" >&2; \
                echo "  RAW_IMG: $RAW_IMG" >&2; \
                echo "  Current dir: $(pwd)" >&2; \
                echo "  Script exists: $([ -f /add-content-partition.sh ] && echo 'yes' || echo 'no')" >&2; \
                echo "  Script location: $(ls -la /add-content-partition.sh 2>&1 || echo 'not found')" >&2; \
                exit 1; \
            }
    END
    SAVE ARTIFACT /output/* AS LOCAL ./build/

aws-cloud-image:
    FROM +ubuntu

    RUN apt-get update && apt-get install -y unzip ca-certificates curl
    RUN curl --fail -s "https://awscli.amazonaws.com/awscli-exe-linux-x86_64.zip" -o "awscliv2.zip" && \
        unzip -q awscliv2.zip -d aws_install_temp && \  
        ./aws_install_temp/aws/install && \
        rm -rf awscliv2.zip aws_install_temp

    ARG REGION
    ARG S3_BUCKET
    ARG S3_KEY
    # Get the base image name from the BASE_IMAGE variable

    WORKDIR /workdir
    RUN ls -laR /workdir
    COPY cloud-images/scripts/create-raw-to-ami.sh create-raw-to-ami.sh
    COPY +cloud-image/ /workdir/

    RUN --secret AWS_PROFILE \
    --secret AWS_ACCESS_KEY_ID \
    --secret AWS_SECRET_ACCESS_KEY \
    RAW_FILE_PATH=$(ls /workdir/*.raw) && \
    echo "RAW_FILE_PATH: $RAW_FILE_PATH" && \
    if [ ! -f "$RAW_FILE_PATH" ]; then \
        echo "Error: RAW file '/workdir/$RAW_FILE_PATH' not found." && \
        ls -la /workdir/ && \
        exit 1; \
    else \
        echo "RAW file '$RAW_FILE_PATH' found." && \
        echo "Proceeding with creation of AMI..."; \
    fi && \
    /workdir/create-raw-to-ami.sh $RAW_FILE_PATH

iso-disk-image:
    FROM scratch

    COPY +iso/*.iso /disk/
    SAVE IMAGE --push $IMAGE_REGISTRY/$IMAGE_REPO/$ISO_NAME:$IMAGE_TAG

# Generate just the Kairos raw image from the iso-image
# This target converts the installer image to a raw disk image using auroraboot
kairos-raw-image:
    FROM --platform=linux/amd64 --allow-privileged earthly/dind:alpine-3.19-docker-25.0.5-r0
    
    # Copy user-data if it exists (for embedded userdata in MAAS builds)
    COPY --if-exists +validate-user-data/user-data /workdir/user-data

    # Use Docker-in-Docker to convert iso-image to raw
    WITH DOCKER \
        --pull $AURORABOOT_IMAGE \
        --load index.docker.io/library/palette-installer-image:latest=(+iso-image)
        RUN echo "=== Setting up workdir ===" && \
            mkdir -p /workdir && \
            cd /workdir && \
            echo "=== Verifying Docker image is available ===" && \
            docker images | grep palette-installer-image || echo "Warning: palette-installer-image not found in docker images" && \
            if ! docker inspect index.docker.io/library/palette-installer-image:latest >/dev/null 2>&1; then \
                echo "Error: Image index.docker.io/library/palette-installer-image:latest not found"; \
                echo "Available images:"; \
                docker images || true; \
                exit 1; \
            fi && \
            echo "=== Checking Docker image size ===" && \
            IMAGE_SIZE=$(docker images --format "{{.Size}}" index.docker.io/library/palette-installer-image:latest 2>/dev/null || docker images --format "{{.Size}}" palette-installer-image:latest 2>/dev/null || echo "unknown") && \
            echo "Image size: $IMAGE_SIZE" && \
            if echo "$IMAGE_SIZE" | grep -qE '[0-9]+GB'; then \
                SIZE_GB=$(echo "$IMAGE_SIZE" | sed 's/GB//' | awk '{print int($1)}'); \
                if [ "$SIZE_GB" -gt 10 ]; then \
                    echo "⚠️  WARNING: Image is very large (${IMAGE_SIZE}). This may cause auroraboot extraction issues."; \
                    echo "Consider reducing content bundle size or excluding large files."; \
                fi; \
            fi && \
            echo "=== Running auroraboot (this may take a while for large images) ===" && \
            AURORABOOT_CMD="docker run --privileged -v /var/run/docker.sock:/var/run/docker.sock \
                -v /workdir:/aurora --net host --rm $AURORABOOT_IMAGE \
                --debug \
                --set \"disable_http_server=true\" \
                --set \"disable_netboot=true\" \
                --set \"disk.efi=true\" \
                --set \"container_image=palette-installer-image:latest\" \
                --set \"state_dir=/aurora\"
                --cloud-config /aurora/user-data" && \
            if [ ! -f /workdir/user-data ]; then \
                echo "No user-data file found, creating a dummy cloud-config" && \
                echo "#cloud-config" > /workdir/user-data; \
            fi && \
            eval $AURORABOOT_CMD 2>&1 | tee /workdir/auroraboot.log; \
            AURORABOOT_EXIT=$?; \
            echo "=== Auroraboot finished with exit code: $AURORABOOT_EXIT ===" && \
            echo "=== Auroraboot log size: $(wc -l < /workdir/auroraboot.log 2>/dev/null || echo '0') lines ===" && \
            echo "=== Full auroraboot log ===" && \
            cat /workdir/auroraboot.log 2>/dev/null || echo "Could not read log file" && \
            echo "" && \
            echo "=== Checking for errors/warnings in log ===" && \
            grep -i "error\|fail\|panic\|warn" /workdir/auroraboot.log 2>/dev/null | head -20 || echo "No errors/warnings found" && \
            echo "" && \
            echo "=== Checking temp-rootfs contents ===" && \
            if [ -d /workdir/temp-rootfs ]; then \
                echo "temp-rootfs directory size: $(du -sh /workdir/temp-rootfs 2>/dev/null || echo 'unknown')"; \
                echo "temp-rootfs file count: $(find /workdir/temp-rootfs -type f 2>/dev/null | wc -l || echo '0')"; \
                find /workdir/temp-rootfs -type f 2>/dev/null | head -10 || echo "No files found in temp-rootfs"; \
            fi && \
            echo "" && \
            echo "=== Finding raw image ===" && \
            echo "Searching in /workdir and all subdirectories..." && \
            find /workdir -type f \( -name "*.raw" -o -name "*.img" \) 2>/dev/null | head -20 && \
            RAW_IMG=$(find /workdir -type f \( -name "*.raw" -o -name "*.img" \) | head -n1); \
            if [ -z "$RAW_IMG" ]; then \
                echo "❌ Error: No raw image found in /workdir"; \
                echo "Auroraboot exit code: $AURORABOOT_EXIT"; \
                echo "=== Auroraboot log (checking for errors) ==="; \
                grep -i "error\|fail\|panic" /workdir/auroraboot.log 2>/dev/null || echo "No obvious errors in log"; \
                echo "=== Contents of /workdir ==="; \
                ls -laR /workdir || true; \
                echo "=== Checking auroraboot state directory ==="; \
                if [ -d /workdir/temp-rootfs ]; then \
                    echo "temp-rootfs directory exists, size: $(du -sh /workdir/temp-rootfs 2>/dev/null || echo 'unknown')"; \
                    find /workdir/temp-rootfs -type f | head -10 || true; \
                fi; \
                exit 1; \
            fi && \
            echo "✅ Found raw image: $RAW_IMG" && \
            echo "Raw image size: $(du -h "$RAW_IMG" | cut -f1)" && \
            cp "$RAW_IMG" /kairos.raw && \
            echo "✅ Kairos raw image created: /kairos.raw"
    END
    
    SAVE ARTIFACT /kairos.raw AS LOCAL ./build/

go-deps:
    FROM $SPECTRO_PUB_REPO/third-party/golang:${GOLANG_VERSION}-alpine
    RUN apk add libc-dev binutils-gold clang


BUILD_GOLANG:
    COMMAND
    ARG WORKDIR=/build
    WORKDIR $WORKDIR

    ARG BIN
    ARG SRC
    ARG GOOS
    ARG GOARCH
    ARG VERSION=dev

    ENV GOOS=$GOOS
    ENV GOARCH=$GOARCH
    ENV GO_LDFLAGS=" -X github.com/spectrocloud/stylus/pkg/version.Version=${VERSION} -w -s"

    ENV CC=clang
    RUN go mod download
    RUN go-build-static.sh -a -o ${BIN} ./${SRC}

    SAVE ARTIFACT ${BIN} ${BIN} AS LOCAL build/${BIN}

internal-slink:
    FROM +go-deps

    WORKDIR /build
    COPY internal internal

    ARG BUILD_DIR=/build/internal
    WORKDIR $BUILD_DIR

    DO +BUILD_GOLANG --BIN=slink --SRC=cmd/slink/slink.go --WORKDIR=$BUILD_DIR

    SAVE ARTIFACT slink

rust-deps:
    FROM rust:1.78-bookworm
    RUN apt-get update -qq
    RUN apt-get install --no-install-recommends -qq autoconf autotools-dev libtool-bin clang cmake bsdmainutils

build-efi-size-check:
    FROM +rust-deps

    WORKDIR /build
    COPY --keep-ts efi-size-check efi-size-check

    WORKDIR /build/efi-size-check
    RUN cargo build --target x86_64-unknown-uefi

    SAVE ARTIFACT target/x86_64-unknown-uefi/debug/efi-size-check.efi

iso-efi-size-check:
    FROM +ubuntu

    RUN apt-get update
    RUN apt-get install -y mtools xorriso

    WORKDIR /build

    COPY +build-efi-size-check/efi-size-check.efi /build/efi-size-check.efi
    RUN mkdir -p esp
    RUN dd if=/dev/urandom of=esp/ABC bs=1M count=$EFI_MAX_SIZE
    RUN dd if=/dev/zero of=fat.img bs=1M count=$EFI_IMG_SIZE
    RUN mformat -i fat.img -F ::
    RUN mmd -i fat.img ::/EFI
    RUN mmd -i fat.img ::/EFI/BOOT
    RUN mcopy -i fat.img efi-size-check.efi ::/EFI/BOOT/BOOTX64.EFI
    RUN mcopy -i fat.img esp/ABC ::
    RUN mkdir -p iso
    RUN cp fat.img iso
    RUN xorriso -as mkisofs -e fat.img -no-emul-boot -o efi-size-check.iso iso

    SAVE ARTIFACT efi-size-check.iso AS LOCAL ./build/

ubuntu:
    IF [ "$FIPS_ENABLED" = "true" ]
        ARG UBUNTU_IMAGE=$SPECTRO_PUB_REPO/third-party/ubuntu-fips:22.04
    ELSE
        ARG UBUNTU_IMAGE=$SPECTRO_PUB_REPO/third-party/ubuntu:22.04
    END
    FROM $UBUNTU_IMAGE

OS_RELEASE:
    COMMAND
    ARG OS_ID=${OS_DISTRIBUTION}
    ARG OS_VERSION
    ARG OS_LABEL=latest
    ARG VARIANT=${OS_DISTRIBUTION}
    ARG FLAVOR=${OS_DISTRIBUTION}
    ARG BUG_REPORT_URL=https://github.com/spectrocloud/CanvOS/issues
    ARG HOME_URL=https://github.com/spectrocloud/CanvOS
    ARG OS_REPO=spectrocloud/CanvOS
    ARG OS_NAME=kairos-core-${OS_DISTRIBUTION}
    ARG ARTIFACT=kairos-core-${OS_DISTRIBUTION}-$OS_VERSION
    ARG KAIROS_RELEASE=${OS_VERSION}

download-third-party:
    ARG TARGETPLATFORM
    ARG binary
    FROM --platform=$TARGETPLATFORM ${SPECTRO_THIRD_PARTY_IMAGE}
    ARG TARGETARCH
    SAVE ARTIFACT /binaries/${binary}/latest/$BIN_TYPE/$TARGETARCH/${binary} ${binary}
    SAVE ARTIFACT /binaries/${binary}/latest/$BIN_TYPE/$TARGETARCH/${binary}.version ${binary}.version

third-party:
    FROM $ALPINE_IMG
    ARG binary
    WORKDIR /WORKDIR

    COPY (+download-third-party/${binary} --binary=${binary}) /WORKDIR/${binary}
    COPY (+download-third-party/${binary}.version --binary=${binary}) /WORKDIR/${binary}.version

    DO +UPX --bin=/WORKDIR/${binary}

    SAVE ARTIFACT /WORKDIR/${binary} ${binary}
    SAVE ARTIFACT /WORKDIR/${binary}.version ${binary}.version

UPX:
    COMMAND
    ARG bin
    RUN upx -1 $bin

# makedumpfile for Ubuntu 24.04 kdump images (PE-9067). The archive package supports kernels only
# up to 6.8.4, so Ubuntu's newer source (1.7.9: up to 7.0) is rebuilt on the image's own base, which
# keeps the .deb's dependencies matching. Saves the .deb and the newest kernel version it supports.
makedumpfile-match:
    ARG ARCH
    ARG BASE_IMAGE
    FROM --platform=linux/${ARCH} $BASE_IMAGE
    ARG MAKEDUMPFILE_SRC_VERSION=1:1.7.9-0ubuntu1
    # Pins the .dsc; dpkg-source -x checks the size and checksums of every file it lists.
    ARG MAKEDUMPFILE_DSC_SHA256=6fabf875bf583caf0a918653a6a0a0cbf562eb7a1e1e7966734f2f12a6603639
    RUN apt-get update && \
        DEBIAN_FRONTEND=noninteractive apt-get install --no-install-recommends -y \
            ca-certificates curl build-essential dpkg-dev debhelper \
            libbz2-dev libdw-dev libelf-dev liblzo2-dev zlib1g-dev libzstd-dev
    WORKDIR /build
    # Versioned as a backport (~<release>.1spectro1) so it is never mistaken for an archive
    # package. LTO is off: GCC 13 hits an internal error in lto_main on this package.
    RUN set -e; . /etc/os-release; \
        url="https://launchpad.net/ubuntu/+archive/primary/+sourcefiles/makedumpfile/${MAKEDUMPFILE_SRC_VERSION}"; \
        dsc="makedumpfile_${MAKEDUMPFILE_SRC_VERSION#*:}.dsc"; \
        curl -fsSL --retry 3 -o "$dsc" "${url}/${dsc}"; \
        echo "${MAKEDUMPFILE_DSC_SHA256}  ${dsc}" | sha256sum -c -; \
        for f in $(awk '/^Files:/ { on = 1; next } /^[^ ]/ { on = 0 } on { print $3 }' "$dsc"); do \
            curl -fsSL --retry 3 -o "$f" "${url}/${f}"; \
        done; \
        dpkg-source -x "$dsc" src; cd src; \
        sed -i '1s/(\([^)]*\))/(\1~'"${VERSION_ID}"'.1spectro1)/' debian/changelog; \
        DEB_BUILD_MAINT_OPTIONS="optimize=-lto" dpkg-buildpackage -us -uc -b -j"$(nproc)"; \
        mkdir -p /out; cp ../makedumpfile_*.deb /out/makedumpfile.deb; \
        sed -n 's/^#define LATEST_VERSION.*KERNEL_VERSION(\([0-9]*\), *\([0-9]*\), *\([0-9]*\)).*/\1.\2.\3/p' \
            makedumpfile.h > /out/makedumpfile-supported-kernel; \
        test -s /out/makedumpfile-supported-kernel; cat /out/makedumpfile-supported-kernel
    SAVE ARTIFACT /out/makedumpfile.deb /makedumpfile.deb
    SAVE ARTIFACT /out/makedumpfile-supported-kernel /makedumpfile-supported-kernel

# kdump on Ubuntu (PE-9067), run inside the calling image: kdump-tools with the makedumpfile from
# +makedumpfile-match (the 24.04 archive package supports kernels only up to 6.8.4), the files under
# overlay/kdump/ubuntu, then build-kdump.sh, which builds the capture initrd and fails the build when
# the image kernel is newer than the makedumpfile limit. base-image decides which images get it.
KDUMP_UBUNTU:
    COMMAND
    ARG ARCH
    ARG BASE_IMAGE
    COPY (+makedumpfile-match/makedumpfile.deb --ARCH=$ARCH --BASE_IMAGE=$BASE_IMAGE) /tmp/makedumpfile.deb
    COPY (+makedumpfile-match/makedumpfile-supported-kernel --ARCH=$ARCH --BASE_IMAGE=$BASE_IMAGE) /usr/lib/kdump/makedumpfile-supported-kernel
    RUN apt-get update && \
        DEBIAN_FRONTEND=noninteractive apt-get install --no-install-recommends -y \
            kdump-tools /tmp/makedumpfile.deb && \
        rm -rf /var/lib/apt/lists/* /tmp/makedumpfile.deb
    COPY overlay/kdump/ubuntu/etc /etc
    COPY overlay/kdump/ubuntu/usr /usr
    COPY overlay/kdump/ubuntu/build-kdump.sh /tmp/build-kdump.sh
    RUN chmod 755 /usr/lib/kdump/kdump-merge && \
        bash /tmp/build-kdump.sh && rm -f /tmp/build-kdump.sh
