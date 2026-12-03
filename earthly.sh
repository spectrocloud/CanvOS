#!/bin/bash
# Uncomment the line below to enable debug mode
# set -x

function build_with_proxy() {
    export HTTP_PROXY=$HTTP_PROXY
    export HTTPS_PROXY=$HTTPS_PROXY
    gitconfig=$(envsubst <.gitconfig.template | base64 | tr -d '\n')
    # cleanup any previous earthly-buildkitd
    if [ "$(docker container inspect -f '{{.State.Running}}' earthly-buildkitd)" = "true" ]; then
        docker stop earthly-buildkitd
    fi
    
    # Check if Docker config file exists
    DOCKER_CONFIG_MOUNT=""
    if [ -f "$HOME/.docker/config.json" ]; then
        DOCKER_CONFIG_MOUNT="-v$HOME/.docker/config.json:/root/.docker/config.json"
    fi
    
    # start earthly buildkitd
    docker run -d --privileged \
        --name earthly-buildkitd \
        ${DOCKER_CONFIG_MOUNT:+"$DOCKER_CONFIG_MOUNT"} \
        -v /var/run/docker.sock:/var/run/docker.sock \
        --rm -t \
        -e GLOBAL_CONFIG="$global_config" \
        -e BUILDKIT_TCP_TRANSPORT_ENABLED=true \
        -e http_proxy="$HTTP_PROXY" \
        -e https_proxy="$HTTPS_PROXY" \
        -e HTTPS_PROXY="$HTTPS_PROXY" \
        -e HTTP_PROXY="$HTTP_PROXY" \
        -e NO_PROXY="$NO_PROXY" \
        -e no_proxy="$NO_PROXY" \
        -e EARTH_GIT_CONFIG="$gitconfig" \
        -v "$(pwd)/certs:/usr/local/share/ca-certificates:ro" \
        -v earthbuild-tmp:/tmp/earthbuild:rw \
        -p 8372:8372 \
        "$EARTHBUILD_BUILDKITD_IMAGE"
    # Update the CA certificates in the container
    docker exec -it earthly-buildkitd update-ca-certificates

    # Run Earthly in Docker to create artifacts  Variables are passed from the .arg file
    docker run --privileged \
        ${DOCKER_CONFIG_MOUNT:+"$DOCKER_CONFIG_MOUNT"} \
        -v /var/run/docker.sock:/var/run/docker.sock \
        --rm --env EARTHLY_BUILD_ARGS -t \
        -e GLOBAL_CONFIG="$global_config" \
        -e EARTH_BUILDKIT_HOST=tcp://0.0.0.0:8372 \
        -e BUILDKIT_TLS_ENABLED=false \
        -e http_proxy="$HTTP_PROXY" \
        -e https_proxy="$HTTPS_PROXY" \
        -e HTTPS_PROXY="$HTTPS_PROXY" \
        -e HTTP_PROXY="$HTTP_PROXY" \
        -e NO_PROXY="$NO_PROXY" \
        -e no_proxy="$NO_PROXY" \
        "${DOCKER_SECRET_ENV[@]}" \
        -v "$(pwd)":/workspace \
        -v "$(pwd)/certs:/usr/local/share/ca-certificates:ro" \
        --entrypoint /workspace/earthly-entrypoint.sh \
        "$EARTHBUILD_IMAGE" --allow-privileged "${EARTHLY_SECRET_ARGS[@]}" "$@"
}

function build_without_proxy() {
    # Check if Docker config file exists
    DOCKER_CONFIG_MOUNT=""
    if [ -f "$HOME/.docker/config.json" ]; then
        DOCKER_CONFIG_MOUNT="-v$HOME/.docker/config.json:/root/.docker/config.json"
    fi
    
    # Run Earthly in Docker to create artifacts  Variables are passed from the .arg file
    docker run --privileged ${DOCKER_CONFIG_MOUNT:+"$DOCKER_CONFIG_MOUNT"} -v /var/run/docker.sock:/var/run/docker.sock --rm --env EARTHLY_BUILD_ARGS -t -e GLOBAL_CONFIG="$global_config" "${DOCKER_SECRET_ENV[@]}" -v "$(pwd)":/workspace "$EARTHBUILD_IMAGE" --allow-privileged "${EARTHLY_SECRET_ARGS[@]}" "$@"
}

function print_os_pack() {
    # Print the output for use in Palette Profile.
    echo -e '##########################################################################################################'
    echo -e '\nPASTE THE CONTENT BELOW INTO YOUR CLUSTER PROFILE IN PALETTE REPLACING ALL THE CONTENTS IN THE PROFILE\n'
    echo -e '##########################################################################################################'
    echo -e '\n'
    echo -e 'pack:'
    echo -e '  content:'
    echo -e '    images:'
    echo -e '      - image: "{{.spectro.pack.edge-native-byoi.options.system.uri}}"'
    echo -e '  # Below config is default value, please uncomment if you want to modify default values'
    echo -e '  #drain:'
    echo -e '    #cordon: true'
    echo -e '    #timeout: 60 # The length of time to wait before giving up, zero means infinite'
    echo -e '    #gracePeriod: 60 # Period of time in seconds given to each pod to terminate gracefully. If negative, the default value specified in the pod will be used'
    echo -e '    #ignoreDaemonSets: true'
    echo -e '    #deleteLocalData: true # Continue even if there are pods using emptyDir (local data that will be deleted when the node is drained)'
    echo -e '    #force: true # Continue even if there are pods that do not declare a controller'
    echo -e '    #disableEviction: false # Force drain to use delete, even if eviction is supported. This will bypass checking PodDisruptionBudgets, use with caution'
    echo -e '    #skipWaitForDeleteTimeout: 60 # If pod DeletionTimestamp older than N seconds, skip waiting for the pod. Seconds must be greater than 0 to skip.'
    echo -e 'options:'
    echo -e '  system.uri: "{{ .spectro.pack.edge-native-byoi.options.system.registry }}/{{ .spectro.pack.edge-native-byoi.options.system.repo }}:{{ .spectro.pack.edge-native-byoi.options.system.k8sDistribution }}-{{ .spectro.system.kubernetes.version }}-{{ .spectro.pack.edge-native-byoi.options.system.peVersion }}-{{ .spectro.pack.edge-native-byoi.options.system.customTag }}"'
    echo -e '\n'
    echo -e "  system.registry: $IMAGE_REGISTRY"
    echo -e "  system.repo: $IMAGE_REPO"
    echo -e "  system.k8sDistribution: $K8S_DISTRIBUTION"
    echo -e "  system.osName: $OS_DISTRIBUTION"
    echo -e "  system.peVersion: $PE_VERSION"
    echo -e "  system.customTag: $CUSTOM_TAG"
    echo -e "  system.osVersion: $OS_VERSION"
}

global_config="{disable_analytics: true}"
PE_VERSION=$(git describe --abbrev=0 --tags)
SPECTRO_PUB_REPO=us-docker.pkg.dev/palette-images

# Build engine. EarthBuild is the community-maintained fork of Earthly; upstream
# Earthly is no longer maintained (Earthly Cloud and Satellites shut down on
# 2025-07-16). The fork keeps Earthfile syntax and the CLI flags this wrapper
# uses, so the command surface (`./earthly.sh +target`) is unchanged.
#
# The client and daemon images default to Docker Hub. Air-gapped or
# registry-restricted installs should mirror them and override these variables
# (see the "Building with private registry" section of the README).
EARTHBUILD_VERSION="${EARTHBUILD_VERSION:-v0.8.20}"
EARTHBUILD_IMAGE="${EARTHBUILD_IMAGE:-earthbuild/earthbuild:${EARTHBUILD_VERSION}}"
EARTHBUILD_BUILDKITD_IMAGE="${EARTHBUILD_BUILDKITD_IMAGE:-earthbuild/buildkitd:${EARTHBUILD_VERSION}}"
source .arg

# ---------------------------------------------------------------------------
# Secret handling
#
# Some build inputs (currently only the Ubuntu Pro token) must NEVER appear in
# `docker history`, Earthly build-arg metadata, the build cache, shell history,
# or any process argv. We collect them here, prompt for any that aren't
# pre-exported, and forward them into the build via:
#   - `docker run -e NAME` (no =value)         -> passthrough into the earthly
#                                                 container's env
#   - `earthly --secret NAME` (no =value)      -> Earthly reads the value from
#                                                 its env and hands it to
#                                                 BuildKit as a secret, which
#                                                 the Earthfile consumes via
#                                                 `RUN --secret NAME ...`
# Both forms keep the value off the command line.
# ---------------------------------------------------------------------------
EARTHLY_SECRET_ARGS=()
DOCKER_SECRET_ENV=()

if [ "${UBUNTU_PRO_ATTACH:-false}" = "true" ]; then
    # Catch the legacy pattern (token sitting in `.arg`) early - that's the
    # exact thing we're trying to avoid.
    if [ -f .arg ] && grep -qE '^[[:space:]]*UBUNTU_PRO_KEY[[:space:]]*=' .arg; then
        echo >&2 "WARNING: UBUNTU_PRO_KEY is set in .arg. Remove it - tokens placed there"
        echo >&2 "         leak via the build cache and process listings. Provide it via"
        echo >&2 "         the UBUNTU_PRO_KEY env var or the interactive prompt instead."
    fi

    if [ -z "${UBUNTU_PRO_KEY:-}" ]; then
        # Prompt without echoing. Prefer /dev/tty so the prompt works even when
        # stdin has been redirected (common in CI wrappers).
        if [ -r /dev/tty ] && [ -w /dev/tty ]; then
            printf "Enter Ubuntu Pro token (input hidden): " >/dev/tty
            stty -echo </dev/tty
            IFS= read -r UBUNTU_PRO_KEY </dev/tty
            stty echo </dev/tty
            printf "\n" >/dev/tty
        elif [ -t 0 ]; then
            read -rs -p "Enter Ubuntu Pro token (input hidden): " UBUNTU_PRO_KEY
            echo
        else
            echo >&2 "Error: UBUNTU_PRO_ATTACH=true but UBUNTU_PRO_KEY is not set and"
            echo >&2 "       no terminal is available to prompt for it. Export"
            echo >&2 "       UBUNTU_PRO_KEY before invoking earthly.sh, e.g.:"
            echo >&2 "         read -rs UBUNTU_PRO_KEY && export UBUNTU_PRO_KEY"
            echo >&2 "         ./earthly.sh +iso"
            exit 1
        fi
    fi

    if [ -z "${UBUNTU_PRO_KEY:-}" ]; then
        echo >&2 "Error: Empty Ubuntu Pro token. Aborting."
        exit 1
    fi

    export UBUNTU_PRO_KEY
    DOCKER_SECRET_ENV=(-e UBUNTU_PRO_KEY)
    EARTHLY_SECRET_ARGS=(--secret UBUNTU_PRO_KEY)
fi

# When +build-signed-extensions is being built with --push, forward the
# caller's docker registry credentials as a secret so palette-sysext's
# nested `docker push` inside WITH DOCKER can authenticate. Same secret
# forwarding pattern as UBUNTU_PRO_KEY: value flows via -e + --secret,
# never onto any command line or into the build cache.
if [[ "$*" == *"+build-signed-extensions"* ]] && [ -r "$HOME/.docker/config.json" ]; then
    DOCKER_AUTH_CONFIG="$(cat "$HOME/.docker/config.json")"
    export DOCKER_AUTH_CONFIG
    DOCKER_SECRET_ENV+=(-e DOCKER_AUTH_CONFIG)
    EARTHLY_SECRET_ARGS+=(--secret DOCKER_AUTH_CONFIG)
fi

# Workaround to support deprecated field PROXY_CERT_PATH
if [ -n "$PROXY_CERT_PATH" ]; then
    echo "PROXY_CERT_PATH is deprecated. Please place your certificates in the certs directory."
    echo "Copying the certificates from $PROXY_CERT_PATH to certs/"
    cp $PROXY_CERT_PATH certs/
fi

# Custom Docker build arguments: rewrite the user Dockerfile's `ARG` defaults
# from CUSTOM_ARG_* entries in .arg before Earthly runs. The Earthfile only
# forwards a fixed --build-arg list and `FROM DOCKERFILE` cannot forward args
# dynamically, so this wrapper bridges the gap (fail-closed; upstream Earthfile
# untouched; original Dockerfile restored on exit). See scripts/custom-build-args.sh
# for the full mechanism, guards, and the "Passing custom Docker build
# arguments" section of the README.
# shellcheck source=scripts/custom-build-args.sh
source "$(dirname "$0")/scripts/custom-build-args.sh"
inject_custom_build_args "${1:-}"

ALPINE_IMG=$SPECTRO_PUB_REPO/edge/canvos/alpine:3.20
### Verify Dependencies
# Check if Docker is installed
if command -v docker >/dev/null 2>&1; then
    echo "version: $(docker -v)"
else
    echo "Docker not found.  Please use the guide for your platform located https://docs.docker.com/engine/install/ to install Docker."
fi
# Check if the current user has permission to run privileged containers
if ! docker run --rm --privileged "$ALPINE_IMG" sh -c 'echo "Privileged container test"' &>/dev/null; then
    echo "Privileged containers are not allowed for the current user."
    exit 1
fi

# Special handling for MAAS image build: build kairos-raw-image first, then run build-kairos-maas.sh locally
if [[ "$1" == "+maas-image" ]]; then
    # Check that OS_DISTRIBUTION is set to ubuntu (MAAS only supports Ubuntu)
    if [ -z "$OS_DISTRIBUTION" ]; then
        echo "Error: OS_DISTRIBUTION is not set. Please set OS_DISTRIBUTION=ubuntu in .arg file or via environment variable." >&2
        exit 1
    fi
    if [ "$OS_DISTRIBUTION" != "ubuntu" ]; then
        echo "Error: MAAS image build only supports Ubuntu. Current OS_DISTRIBUTION: $OS_DISTRIBUTION" >&2
        echo "Please set OS_DISTRIBUTION=ubuntu in .arg file or via environment variable." >&2
        exit 1
    fi
    echo "=== Building MAAS image: Step 1 - Generating Kairos raw image ==="
    # Build the kairos-raw-image target first with IS_MAAS=true flag
    if [ -z "$HTTP_PROXY" ] && [ -z "$HTTPS_PROXY" ] && [ -z "$(find certs -type f ! -name '.*' -print -quit)" ]; then
        build_without_proxy "+kairos-raw-image" --IS_MAAS=true
        BUILD_EXIT=$?
    else
        build_with_proxy "+kairos-raw-image" --IS_MAAS=true
        BUILD_EXIT=$?
    fi
    
    if [ $BUILD_EXIT -ne 0 ]; then
        echo "Error: Failed to build kairos-raw-image"
        exit 1
    fi
    
    # Verify the raw image was created
    KAIROS_RAW_IMAGE="build/kairos.raw"
    if [ ! -f "$KAIROS_RAW_IMAGE" ]; then
        echo "Error: Kairos raw image not found at $KAIROS_RAW_IMAGE"
        exit 1
    fi
    
    echo "=== Building MAAS image: Step 2 - Creating composite image with build-kairos-maas.sh ==="
    # Verify build-kairos-maas.sh exists
    BUILD_SCRIPT="cloudconfigs/build-kairos-maas.sh"
    if [ ! -f "$BUILD_SCRIPT" ]; then
        echo "Error: build-kairos-maas.sh not found at $BUILD_SCRIPT"
        exit 1
    fi
    
    # Verify curtin-hooks exists
    CURTIN_HOOKS="cloudconfigs/curtin-hooks"
    if [ ! -f "$CURTIN_HOOKS" ]; then
        echo "Error: curtin-hooks not found at $CURTIN_HOOKS"
        exit 1
    fi
    
    # Run the original build-kairos-maas.sh script locally
    # The script expects curtin-hooks to be in ORIG_DIR (the directory where the script is invoked from)
    # Copy curtin-hooks to the repo root (current directory) so the script can find it
    cp "$CURTIN_HOOKS" ./curtin-hooks
    
    # Check for files to add to content partition
    # The build script looks for:
    # - Content files in ./content-* or ./content directory (.zst or .tar files)
    # - SPC file as ./spc.tgz or from CLUSTERCONFIG env var
    # Note: local-ui.tar is handled directly in iso-image build, not in content partition
    HAS_FILES=false
    
    # Check for content-* directories first (e.g., content-3a456a58)
    CONTENT_DIR=""
    for dir in content-*; do
        if [ -d "$dir" ] && [ -n "$(find "$dir" -type f \( -name "*.zst" -o -name "*.tar" \) 2>/dev/null | head -1)" ]; then
            CONTENT_DIR="$dir"
            CONTENT_FILES_COUNT=$(find "$dir" -type f \( -name "*.zst" -o -name "*.tar" \) 2>/dev/null | wc -l)
            echo "Content files found in $dir: $CONTENT_FILES_COUNT file(s) (.zst or .tar)"
            HAS_FILES=true
            break
        fi
    done
    
    # Fallback to plain content directory if no content-* found
    if [ -z "$CONTENT_DIR" ] && [ -d "content" ] && [ -n "$(find content -type f \( -name "*.zst" -o -name "*.tar" \) 2>/dev/null | head -1)" ]; then
        CONTENT_FILES_COUNT=$(find content -type f \( -name "*.zst" -o -name "*.tar" \) 2>/dev/null | wc -l)
        echo "Content files found in content: $CONTENT_FILES_COUNT file(s) (.zst or .tar)"
        HAS_FILES=true
    fi
    
    # Check for SPC file
    if [ -f "spc.tgz" ]; then
        echo "SPC file found (spc.tgz), will be added to content partition"
        HAS_FILES=true
    elif [ -n "${CLUSTERCONFIG:-}" ]; then
        # CLUSTERCONFIG can be a relative or absolute path
        if [ -f "${CLUSTERCONFIG}" ]; then
            echo "SPC file found (from CLUSTERCONFIG): ${CLUSTERCONFIG}, will be added to content partition"
            HAS_FILES=true
        else
            echo "Warning: CLUSTERCONFIG is set to '${CLUSTERCONFIG}' but file not found"
        fi
    fi
    
    # Check for user-data file (edge registration config)
    # Note: user-data is handled directly in setup-recovery.sh, not via content partition
    # This ensures embedded userdata from CanvOS build is properly executed on first boot
    if [ -f "user-data" ] || [ -n "${USER_DATA:-}" ]; then
        echo "user-data file found (will be handled by setup-recovery.sh script)"
    fi
    
    # Check for EDGE_CUSTOM_CONFIG file (content signing key)
    EDGE_CUSTOM_CONFIG_FILE=""
    if [ -n "${EDGE_CUSTOM_CONFIG:-}" ]; then
        if [ -f "${EDGE_CUSTOM_CONFIG}" ]; then
            EDGE_CUSTOM_CONFIG_FILE="${EDGE_CUSTOM_CONFIG}"
            echo "EDGE_CUSTOM_CONFIG file found: ${EDGE_CUSTOM_CONFIG}, will be added to content partition"
            HAS_FILES=true
        else
            echo "Warning: EDGE_CUSTOM_CONFIG is set to '${EDGE_CUSTOM_CONFIG}' but file not found"
        fi
    fi
    
    if [ "$HAS_FILES" = "true" ]; then
        echo "Files will be added to content partition"
    else
        echo "No content files, SPC, or EDGE_CUSTOM_CONFIG found, content partition will be skipped"
    fi
    
    # Get custom MAAS image name from .arg file (sourced earlier) or use default
    MAAS_IMAGE_NAME="${MAAS_IMAGE_NAME:-kairos-ubuntu-maas}"
    # Ensure the name doesn't already have .raw or .raw.gz extension
    MAAS_IMAGE_NAME="${MAAS_IMAGE_NAME%.raw.gz}"
    MAAS_IMAGE_NAME="${MAAS_IMAGE_NAME%.raw}"
    
    # Run the build script from the repo root
    # The script will look for curtin-hooks in ORIG_DIR (which will be the repo root)
    # The script will also look for content files in ./content directory
    # Pass the custom image name as the second parameter
    # Export CLUSTERCONFIG and EDGE_CUSTOM_CONFIG to ensure they're available to the build script
    # Note: USER_DATA is not exported as it's handled directly in setup-recovery.sh from the OEM partition
    export CLUSTERCONFIG
    if [ -n "$EDGE_CUSTOM_CONFIG_FILE" ]; then
        # EDGE_CUSTOM_CONFIG_FILE may be relative or absolute, make it absolute
        if [ "${EDGE_CUSTOM_CONFIG_FILE#/}" = "$EDGE_CUSTOM_CONFIG_FILE" ]; then
            # Relative path
            export EDGE_CUSTOM_CONFIG="$(readlink -f "$EDGE_CUSTOM_CONFIG_FILE")"
        else
            # Absolute path
            export EDGE_CUSTOM_CONFIG="$EDGE_CUSTOM_CONFIG_FILE"
        fi
    fi
    bash "$BUILD_SCRIPT" "$KAIROS_RAW_IMAGE" "$MAAS_IMAGE_NAME"
    BUILD_EXIT=$?
    
    if [ $BUILD_EXIT -ne 0 ]; then
        echo "Error: build-kairos-maas.sh failed with exit code $BUILD_EXIT"
        exit 1
    fi
    
    # Verify the composite image was created (script outputs compressed .raw.gz to ORIG_DIR, which is repo root)
    COMPOSITE_IMAGE="${MAAS_IMAGE_NAME}.raw.gz"
    if [ ! -f "$COMPOSITE_IMAGE" ]; then
        echo "Error: Composite image not found at $COMPOSITE_IMAGE"
        exit 1
    fi
    
    # Move the compressed composite image to build directory for consistency
    mkdir -p build
    mv "$COMPOSITE_IMAGE" "build/$COMPOSITE_IMAGE"
    
    # Generate SHA256 checksum file for the final image
    echo "=== Generating SHA256 checksum ==="
    FINAL_IMAGE_PATH="build/$COMPOSITE_IMAGE"
    sha256sum "$FINAL_IMAGE_PATH" > "${FINAL_IMAGE_PATH}.sha256"
    echo "✅ SHA256 checksum created: ${FINAL_IMAGE_PATH}.sha256"
    
    # Clean up temporary curtin-hooks file from repo root
    rm -f ./curtin-hooks
    
    # Show final image size and checksum
    FINAL_SIZE=$(du -h "$FINAL_IMAGE_PATH" | cut -f1)
    CHECKSUM=$(cat "${FINAL_IMAGE_PATH}.sha256" | cut -d' ' -f1)
    echo "✅ MAAS composite image created and compressed successfully: $FINAL_IMAGE_PATH"
    echo "   Final size: $FINAL_SIZE"
    echo "   SHA256: $CHECKSUM"
    echo "   MAAS will automatically decompress this image during upload."
    exit 0
fi

# ---------------------------------------------------------------------------
# AMD GPU driver prebuild (dkms mode only).
#
# amdgpu-dkms's ./configure fails inside Earthly's buildkit RUN sandbox
# (see docs/amd-gpu-airgapped.md). We pre-compile the module in a plain
# `docker run --privileged` container here on the build host -- the exact
# environment we verified works end-to-end -- and pass the resulting tarball
# to Earthly for a simple COPY + tar-extract + depmod inside the base image.
# ---------------------------------------------------------------------------

# Read a --FOO=bar override out of $@ without consuming it. Prints the value
# or empty; the arg is still passed through to earthly untouched.
peek_arg() {
    local key="$1"
    local a
    for a in "$@"; do
        case "$a" in
            --${key}=*) printf '%s' "${a#--${key}=}"; return ;;
        esac
    done
}

INSTALL_AMD_GPU_DRIVERS_EFFECTIVE="$(peek_arg INSTALL_AMD_GPU_DRIVERS "$@")"
INSTALL_AMD_GPU_DRIVERS_EFFECTIVE="${INSTALL_AMD_GPU_DRIVERS_EFFECTIVE:-${INSTALL_AMD_GPU_DRIVERS:-false}}"
AMDGPU_DRIVER_SOURCE_EFFECTIVE="$(peek_arg AMDGPU_DRIVER_SOURCE "$@")"
AMDGPU_DRIVER_SOURCE_EFFECTIVE="${AMDGPU_DRIVER_SOURCE_EFFECTIVE:-${AMDGPU_DRIVER_SOURCE:-dkms}}"

# ---------------------------------------------------------------------------
# GPU kernel-module signing for Secure Boot (AMD + NVIDIA driver pre-install).
#
# GPU_MODULE_SIGNING=required (default) makes the build FAIL unless MOK_PRIV and
# MOK_DER (the signing key and its certificate, content not paths; the pipeline
# reads them from Vault) are set and are a matching pair. Every module is then
# signed and verified, and the build fails if any is unsigned.
#   AMD    : signed on this host by scripts/prebuild-amdgpu-artifact.sh; the key
#            never enters Earthly. The image build only verifies the modules
#            against the pinned certificate hash passed below.
#   NVIDIA : modules are built inside the image, so the key reaches that single
#            RUN as an Earthly secret (never a build arg, never in .arg or the
#            layer), the same way UBUNTU_PRO_KEY travels.
# Set GPU_MODULE_SIGNING=off (in .arg or --GPU_MODULE_SIGNING=off) to build
# GPU images that are NOT Secure Boot ready.
# ---------------------------------------------------------------------------
INSTALL_NVIDIA_GPU_DRIVERS_EFFECTIVE="$(peek_arg INSTALL_NVIDIA_GPU_DRIVERS "$@")"
INSTALL_NVIDIA_GPU_DRIVERS_EFFECTIVE="${INSTALL_NVIDIA_GPU_DRIVERS_EFFECTIVE:-${INSTALL_NVIDIA_GPU_DRIVERS:-false}}"
GPU_MODULE_SIGNING_EFFECTIVE="$(peek_arg GPU_MODULE_SIGNING "$@")"
GPU_MODULE_SIGNING_EFFECTIVE="${GPU_MODULE_SIGNING_EFFECTIVE:-${GPU_MODULE_SIGNING:-required}}"
export GPU_MODULE_SIGNING="$GPU_MODULE_SIGNING_EFFECTIVE"

if [ "$INSTALL_NVIDIA_GPU_DRIVERS_EFFECTIVE" = "true" ] || [ "$INSTALL_AMD_GPU_DRIVERS_EFFECTIVE" = "true" ]; then
    if [ -f .arg ] && grep -qE '^[[:space:]]*(MOK_PRIV|MOK_DER)[[:space:]]*=' .arg; then
        echo >&2 "ERROR: MOK_PRIV / MOK_DER must not be set in .arg (build args leak into the cache and 'docker history')."
        echo >&2 "       Export them as environment variables instead."
        exit 1
    fi
    case "$GPU_MODULE_SIGNING_EFFECTIVE" in
        required)
            if ! bash scripts/sign-kernel-modules.sh check-key; then
                echo >&2 "ERROR: GPU_MODULE_SIGNING=required but no usable signing key. Export MOK_PRIV and MOK_DER"
                echo >&2 "       (PEM or base64 content, from Vault), or pass --GPU_MODULE_SIGNING=off for an image that"
                echo >&2 "       will not load these drivers under Secure Boot."
                exit 1
            fi
            GPU_MODULE_SIGN_CERT_SHA256_EFFECTIVE="$(bash scripts/sign-kernel-modules.sh fingerprint)"
            set -- "$@" "--GPU_MODULE_SIGNING=required" "--GPU_MODULE_SIGN_CERT_SHA256=${GPU_MODULE_SIGN_CERT_SHA256_EFFECTIVE}"
            if [ "$INSTALL_NVIDIA_GPU_DRIVERS_EFFECTIVE" = "true" ]; then
                export MOK_PRIV MOK_DER
                DOCKER_SECRET_ENV+=(-e MOK_PRIV -e MOK_DER)
                EARTHLY_SECRET_ARGS+=(--secret MOK_PRIV --secret MOK_DER)
            fi
            echo "GPU module signing: required (certificate SHA-256 ${GPU_MODULE_SIGN_CERT_SHA256_EFFECTIVE})"
            ;;
        off)
            set -- "$@" "--GPU_MODULE_SIGNING=off"
            echo "WARNING: GPU_MODULE_SIGNING=off -- GPU kernel modules will be UNSIGNED and will not load under Secure Boot." >&2
            ;;
        *)
            echo >&2 "ERROR: GPU_MODULE_SIGNING must be 'required' or 'off' (got: '$GPU_MODULE_SIGNING_EFFECTIVE')."
            exit 1
            ;;
    esac
fi

if [ "$INSTALL_AMD_GPU_DRIVERS_EFFECTIVE" = "true" ] && [ "$AMDGPU_DRIVER_SOURCE_EFFECTIVE" = "dkms" ]; then
    # Derive the same BASE_IMAGE the Earthfile derives, so we compile against
    # the same rootfs Earthly is about to build on. Only Ubuntu is supported
    # for AMD driver pre-install; the AMD mutual-exclusion + Ubuntu-only checks
    # elsewhere handle other OS_DISTRIBUTIONs.
    AMDGPU_BASE_IMAGE="$(peek_arg BASE_IMAGE "$@")"
    AMDGPU_BASE_IMAGE="${AMDGPU_BASE_IMAGE:-${BASE_IMAGE:-}}"
    if [ -z "$AMDGPU_BASE_IMAGE" ]; then
        _os_dist="$(peek_arg OS_DISTRIBUTION "$@")"; _os_dist="${_os_dist:-${OS_DISTRIBUTION:-ubuntu}}"
        _os_ver="$(peek_arg OS_VERSION "$@")";       _os_ver="${_os_ver:-${OS_VERSION:-24.04}}"
        _arch="$(peek_arg ARCH "$@")";               _arch="${_arch:-${ARCH:-amd64}}"
        # Base tags key off KAIROS_INIT_VERSION (kairos-init), NOT KAIROS_VERSION
        # (see the Earthfile BASE_IMAGE_TAG branches and base-images.yaml). Older
        # branches only carry KAIROS_VERSION, so fall back to it. When neither is
        # set, read the Earthfile ARG defaults so the prebuild cannot drift from
        # the image Earthly actually pulls.
        _kairos_ver="$(peek_arg KAIROS_INIT_VERSION "$@")"; _kairos_ver="${_kairos_ver:-${KAIROS_INIT_VERSION:-}}"
        if [ -z "$_kairos_ver" ]; then
            _kairos_ver="$(peek_arg KAIROS_VERSION "$@")"; _kairos_ver="${_kairos_ver:-${KAIROS_VERSION:-}}"
        fi
        if [ -z "$_kairos_ver" ]; then
            _kairos_ver="$(sed -n 's/^ARG KAIROS_INIT_VERSION=//p' Earthfile 2>/dev/null | head -1)"
        fi
        if [ -z "$_kairos_ver" ]; then
            _kairos_ver="$(sed -n 's/^ARG KAIROS_VERSION=//p' Earthfile 2>/dev/null | head -1)"
        fi
        [ -n "$_kairos_ver" ] || { echo "could not determine kairos base tag: set KAIROS_INIT_VERSION in .arg or on the command line." >&2; exit 1; }
        _kairos_url="$(peek_arg KAIROS_BASE_IMAGE_URL "$@")"; _kairos_url="${_kairos_url:-${KAIROS_BASE_IMAGE_URL:-$SPECTRO_PUB_REPO/edge}}"
        _is_uki="$(peek_arg IS_UKI "$@")";           _is_uki="${_is_uki:-${IS_UKI:-false}}"

        if [ "$_os_dist" != "ubuntu" ]; then
            echo "AMD GPU driver pre-install requires OS_DISTRIBUTION=ubuntu (got: $_os_dist)." >&2
            exit 1
        fi
        # Same tag formula as the Earthfile's BASE_IMAGE_TAG branches.
        # BASE_IMAGE_SUFFIX is part of the tag (for example -r1 on the rebuilt
        # kairos base images). Dropping it here makes the prebuild compile
        # against a different kernel than the provider image uses, which the
        # install script then rejects as an artifact/kernel mismatch.
        _suffix="$(peek_arg BASE_IMAGE_SUFFIX "$@")"; _suffix="${_suffix:-${BASE_IMAGE_SUFFIX:-}}"
        if [ -z "$_suffix" ]; then
            _suffix="$(sed -n 's/^ARG BASE_IMAGE_SUFFIX=//p' Earthfile 2>/dev/null | head -1)"
        fi
        if [ "$_os_ver" = "20" ]; then
            # 20.04 has no -r1 rebuild and keeps the unsuffixed tag.
            _tag="kairos-${_os_dist}:${_os_ver}.04-core-${_arch}-generic-${_kairos_ver}"
        elif [ "$_os_ver" = "22" ]; then
            _tag="kairos-${_os_dist}:${_os_ver}.04-core-${_arch}-generic-${_kairos_ver}${_suffix}"
        elif [ "$_is_uki" = "true" ]; then
            _tag="kairos-${_os_dist}:${_os_ver}-core-${_arch}-generic-${_kairos_ver}-uki${_suffix}"
        else
            _tag="kairos-${_os_dist}:${_os_ver}-core-${_arch}-generic-${_kairos_ver}${_suffix}"
        fi
        AMDGPU_BASE_IMAGE="${_kairos_url}/${_tag}"
    fi

    AMDGPU_DRIVER_RELEASE_EFFECTIVE="$(peek_arg AMDGPU_DRIVER_RELEASE "$@")"
    AMDGPU_DRIVER_RELEASE_EFFECTIVE="${AMDGPU_DRIVER_RELEASE_EFFECTIVE:-${AMDGPU_DRIVER_RELEASE:-31.40}}"

    echo "=== Pre-building AMD amdgpu driver (dkms mode) ==="
    echo "    BASE_IMAGE:            $AMDGPU_BASE_IMAGE"
    echo "    AMDGPU_DRIVER_RELEASE: $AMDGPU_DRIVER_RELEASE_EFFECTIVE"
    prebuild_out="$(
        BASE_IMAGE="$AMDGPU_BASE_IMAGE" \
        AMDGPU_DRIVER_RELEASE="$AMDGPU_DRIVER_RELEASE_EFFECTIVE" \
        AMDGPU_ARTIFACT_DIR="$(pwd)/build" \
        bash scripts/prebuild-amdgpu-artifact.sh
    )" || { echo "AMD driver pre-build failed. See lines above." >&2; exit 1; }

    # Last line of prebuild output is: AMDGPU_ARTIFACT_PATH=<abs-path>
    AMDGPU_ARTIFACT_PATH="$(printf '%s\n' "$prebuild_out" | tail -1 | sed -n 's/^AMDGPU_ARTIFACT_PATH=//p')"
    [ -s "$AMDGPU_ARTIFACT_PATH" ] || { echo "Prebuild did not emit AMDGPU_ARTIFACT_PATH; aborting." >&2; exit 1; }
    echo "    Artifact: $AMDGPU_ARTIFACT_PATH"

    # Earthly's COPY reads from the repo build-context (the directory containing
    # the Earthfile), not from the host filesystem, so we must pass a path
    # relative to the repo root -- not the absolute host path.
    repo_root="$(pwd)"
    case "$AMDGPU_ARTIFACT_PATH" in
        "$repo_root"/*) AMDGPU_ARTIFACT_REL="${AMDGPU_ARTIFACT_PATH#$repo_root/}" ;;
        *) echo "Prebuild artifact '$AMDGPU_ARTIFACT_PATH' is outside repo root '$repo_root'; \
COPY into Earthly would fail. Move the artifact under the repo tree." >&2 ; exit 1 ;;
    esac

    # Thread the (repo-relative) artifact path through to Earthly. Its Earthfile
    # ARG (added in the companion commit) picks this up and consumes the tarball.
    set -- "$@" "--AMDGPU_ARTIFACT_PATH=$AMDGPU_ARTIFACT_REL"
fi

# Normal build flow for other targets
if [ -z "$HTTP_PROXY" ] && [ -z "$HTTPS_PROXY" ] && [ -z "$(find certs -type f ! -name '.*' -print -quit)" ]; then
    build_without_proxy "$@"
else
    build_with_proxy "$@"
fi

# Verify the command was successful
if [ $? -ne 0 ]; then
    echo "An error occurred while running the command."
    exit 1
fi
# Cleanup builder helper images.
docker rmi "$EARTHBUILD_IMAGE" 2>/dev/null || true
if [ "$(docker container inspect -f '{{.State.Running}}' earthly-buildkitd)" = "true" ]; then
    docker stop earthly-buildkitd
fi
docker rmi "$EARTHBUILD_BUILDKITD_IMAGE" 2>/dev/null || true
docker rmi "$ALPINE_IMG"

if [[ "$1" == "+uki-genkey" ]]; then
    ./keys.sh secure-boot/
fi

# if $1 is in one of the following values, print the output for use in Palette Profile.
targets=("+build-provider-images" "+build-provider-images-fips" "+build-all-images")
for arg in "${targets[@]}"; do
    if [[ "$1" == "$arg" ]]; then
        print_os_pack
    fi
done
