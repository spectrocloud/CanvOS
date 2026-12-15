#!/usr/bin/env bash
#
# Build the installer ISO and one provider image, then stage them on a remote
# host for HTTP boot and zot distribution.
#
# Steps:
#   1. Build the installer ISO.
#   2. Build one provider image.
#   3. Copy the ISO into the remote Apache web root.
#   4. Copy the provider image tar to the remote host.
#   5. Push the provider image from the remote host into zot with oras.
#
# Site values: put them in ~/.canvos-publish.env or export them.
# See examples/ism/ for a matching .arg and user-data.
set -euo pipefail

ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$ROOT_DIR"

CONFIG_FILE=${CONFIG_FILE:-$HOME/.canvos-publish.env}
if [ -f "$CONFIG_FILE" ]; then
  while IFS= read -r line; do
    case "$line" in
      ''|\#*) continue ;;
      *=*) ;;
      *) continue ;;
    esac
    key=${line%%=*}
    value=${line#*=}
    key=${key#export }
    if [ -z "${!key+x}" ]; then
      export "$key=$value"
    fi
  done < "$CONFIG_FILE"
fi

REMOTE_HOST=${REMOTE_HOST:-}
WEB_ROOT=${WEB_ROOT:-/var/www/html/images}
ZOT_REGISTRY=${ZOT_REGISTRY:-}
ZOT_USER=${ZOT_USER:-admin}
ZOT_REPO=${ZOT_REPO:-ubuntu}
ZOT_PASSWORD=${ZOT_PASSWORD:-}
ZOT_INSECURE=${ZOT_INSECURE:-false}
ARCH=${ARCH:-amd64}
OS_DISTRIBUTION=${OS_DISTRIBUTION:-ubuntu}
OS_VERSION=${OS_VERSION:-24.04}
K8S_DISTRIBUTION=${K8S_DISTRIBUTION:-kubeadm}
K8S_VERSION=${K8S_VERSION:-1.35.3}
CUSTOM_TAG=${CUSTOM_TAG:-autoreg}
ISO_NAME=${ISO_NAME:-palette-edge-installer}
SOURCE_REGISTRY=${SOURCE_REGISTRY:-ttl.sh}
SOURCE_REPO=${SOURCE_REPO:-ubuntu}
ORAS_VERSION=${ORAS_VERSION:-1.4.0}
WORK_DIR=${WORK_DIR:-build}
WEB_URL_BASE=${WEB_URL_BASE:-}

die() { echo "error: $*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage: scripts/build-and-publish-edge-artifacts.sh [-h]

Build the installer ISO and one provider image, copy the ISO to a remote
Apache web root, copy the provider image to the remote host, and push the
provider image into zot from that host.

Configure with environment variables or ~/.canvos-publish.env:

  REMOTE_HOST      SSH host that serves the ISO and can reach zot (required)
  WEB_ROOT         Apache directory on REMOTE_HOST (default /var/www/html/images)
  ZOT_REGISTRY     zot registry host:port (required)
  ZOT_USER         zot user (default admin)
  ZOT_REPO         zot repository (default ubuntu)
  ZOT_PASSWORD     zot password (optional; stored credentials on REMOTE_HOST are used)
  ZOT_INSECURE     true to skip zot TLS verification (default false; required when
                   the certificate does not match the registry host)
  ARCH             build architecture (default amd64)
  OS_DISTRIBUTION  OS distribution (default ubuntu)
  OS_VERSION       OS version (default 24.04)
  K8S_DISTRIBUTION kubeadm, k3s, rke2, nodeadm, or canonical (default kubeadm)
  K8S_VERSION      Kubernetes version (default 1.35.3)
  CUSTOM_TAG       image tag suffix (default autoreg)
  PE_VERSION       stylus version (default: ARG PE_VERSION from Earthfile)
  ISO_NAME         ISO name without .iso (default palette-edge-installer)
  SOURCE_REGISTRY  local image registry prefix (default ttl.sh)
  SOURCE_REPO      local image repository (default ubuntu)
  ORAS_VERSION     oras version to install on REMOTE_HOST (default 1.4.0)
  WORK_DIR         local output directory (default build)
  WEB_URL_BASE     optional base URL to print (for example http://server/images)
EOF
}

case "${1:-}" in
  -h|--help) usage; exit 0 ;;
  "") ;;
  *) die "unknown argument: $1" ;;
esac

[ -n "$REMOTE_HOST" ] || die "REMOTE_HOST is required"
[ -n "$ZOT_REGISTRY" ] || die "ZOT_REGISTRY is required"
command -v earthly >/dev/null || die "earthly is required"
command -v docker >/dev/null || die "docker is required"
command -v ssh >/dev/null || die "ssh is required"
command -v scp >/dev/null || die "scp is required"

if command -v sha256sum >/dev/null 2>&1; then
  sha256() { sha256sum "$@"; }
else
  sha256() { shasum -a 256 "$@"; }
fi

PE_VERSION=${PE_VERSION:-$(sed -n 's/^ARG PE_VERSION=//p' Earthfile | head -n1)}
[ -n "$PE_VERSION" ] || die "PE_VERSION is not set and not found in Earthfile"

IMAGE_TAG="${K8S_DISTRIBUTION}-${K8S_VERSION}-${PE_VERSION}-${CUSTOM_TAG}"
SOURCE_IMAGE="${SOURCE_REGISTRY}/${SOURCE_REPO}:${IMAGE_TAG}"
TARGET_IMAGE="${ZOT_REGISTRY}/${ZOT_REPO}:${IMAGE_TAG}"
ISO_PATH="${WORK_DIR}/${ISO_NAME}.iso"
PROVIDER_TAR="${WORK_DIR}/${ZOT_REPO}-${IMAGE_TAG}.tar"

echo "==> Building installer ISO (${OS_DISTRIBUTION} ${OS_VERSION}, ${ARCH})"
earthly +iso \
  --ARCH="$ARCH" \
  --OS_DISTRIBUTION="$OS_DISTRIBUTION" \
  --OS_VERSION="$OS_VERSION" \
  --K8S_DISTRIBUTION="$K8S_DISTRIBUTION" \
  --CUSTOM_TAG="$CUSTOM_TAG" \
  --ISO_NAME="$ISO_NAME" \
  --FIPS_ENABLED=false \
  --IS_UKI=false
[ -f "$ISO_PATH" ] || die "ISO not found: $ISO_PATH"

echo "==> Building provider image (${K8S_DISTRIBUTION} ${K8S_VERSION})"
build_provider_image() {
  earthly --image +provider-image \
    --ARCH="$ARCH" \
    --OS_DISTRIBUTION="$OS_DISTRIBUTION" \
    --OS_VERSION="$OS_VERSION" \
    --K8S_DISTRIBUTION="$K8S_DISTRIBUTION" \
    --K8S_VERSION="$K8S_VERSION" \
    --CUSTOM_TAG="$CUSTOM_TAG" \
    --PE_VERSION="$PE_VERSION" \
    --IMAGE_REGISTRY="$SOURCE_REGISTRY" \
    --IMAGE_REPO="$SOURCE_REPO" \
    --FIPS_ENABLED=false \
    --IS_UKI=false
}
for attempt in 1 2 3; do
  build_provider_image && break
  if [ "$attempt" -eq 3 ]; then
    die "provider image export failed after 3 attempts"
  fi
  echo "==> Retrying provider image export (${attempt}/3)"
done

docker image inspect "$SOURCE_IMAGE" >/dev/null || die "provider image not loaded: $SOURCE_IMAGE"
docker tag "$SOURCE_IMAGE" "$TARGET_IMAGE"
mkdir -p "$WORK_DIR"

echo "==> Exporting provider image to $PROVIDER_TAR"
docker save -o "$PROVIDER_TAR" "$TARGET_IMAGE"
if ! tar -tf "$PROVIDER_TAR" | grep -qx 'index.json'; then
  command -v skopeo >/dev/null || die "docker save produced a docker-archive; install skopeo or enable the containerd image store"
  echo "==> Converting docker-archive to OCI layout with skopeo"
  rm -f "$PROVIDER_TAR"
  skopeo copy --override-arch "$ARCH" "docker-daemon:$TARGET_IMAGE" "oci-archive:${PROVIDER_TAR}:${IMAGE_TAG}"
fi

(cd "$WORK_DIR" && sha256 "$(basename "$PROVIDER_TAR")" > "$(basename "$PROVIDER_TAR").sha256")
[ -f "${ISO_PATH}.sha256" ] || (cd "$WORK_DIR" && sha256 "$(basename "$ISO_PATH")" > "$(basename "$ISO_PATH").sha256")

echo "==> Checking remote host access"
ssh "$REMOTE_HOST" 'sudo -n true' >/dev/null || die "passwordless sudo is required on $REMOTE_HOST"
if ! ssh "$REMOTE_HOST" 'command -v oras >/dev/null 2>&1'; then
  remote_arch=$(ssh "$REMOTE_HOST" 'uname -m')
  case "$remote_arch" in
    x86_64) oras_arch=amd64 ;;
    aarch64|arm64) oras_arch=arm64 ;;
    *) die "unsupported remote architecture: $remote_arch" ;;
  esac
  echo "==> Installing oras ${ORAS_VERSION} on $REMOTE_HOST"
  ssh "$REMOTE_HOST" "cd /tmp && curl -fsSLO 'https://github.com/oras-project/oras/releases/download/v${ORAS_VERSION}/oras_${ORAS_VERSION}_linux_${oras_arch}.tar.gz' && tar -xzf 'oras_${ORAS_VERSION}_linux_${oras_arch}.tar.gz' oras && sudo install -m 0755 oras /usr/local/bin/oras && rm -f oras 'oras_${ORAS_VERSION}_linux_${oras_arch}.tar.gz'"
fi

echo "==> Copying ISO and provider image to $REMOTE_HOST"
scp "$ISO_PATH" "${ISO_PATH}.sha256" "$REMOTE_HOST:~/"
scp "$PROVIDER_TAR" "${PROVIDER_TAR}.sha256" "$REMOTE_HOST:~/"

echo "==> Installing ISO into $WEB_ROOT"
ssh "$REMOTE_HOST" "bash -s" <<EOF
set -euo pipefail
sudo install -d -m 0755 -o www-data -g www-data "$WEB_ROOT"
sudo mv -f "\$HOME/$(basename "$ISO_PATH")" "$WEB_ROOT/"
sudo mv -f "\$HOME/$(basename "$ISO_PATH").sha256" "$WEB_ROOT/"
sudo chown www-data:www-data "$WEB_ROOT/$(basename "$ISO_PATH")" "$WEB_ROOT/$(basename "$ISO_PATH").sha256"
sudo chmod 0644 "$WEB_ROOT/$(basename "$ISO_PATH")" "$WEB_ROOT/$(basename "$ISO_PATH").sha256"
cd "$WEB_ROOT"
sha256sum -c "$(basename "$ISO_PATH").sha256"
cd "\$HOME"
sha256sum -c "$(basename "$PROVIDER_TAR").sha256"
EOF

login_cmd="oras login '$ZOT_REGISTRY' --username '$ZOT_USER' --password-stdin"
push_cmd="cd \"\$HOME\" && oras cp --from-oci-layout './$(basename "$PROVIDER_TAR"):${IMAGE_TAG}' '$TARGET_IMAGE'"
verify_cmd="oras manifest fetch '$TARGET_IMAGE'"
if [ "$ZOT_INSECURE" = "true" ]; then
  login_cmd+=" --insecure"
  push_cmd+=" --to-insecure"
  verify_cmd+=" --insecure"
fi

if [ -z "${ZOT_PASSWORD:-}" ]; then
  echo "==> Using stored zot credentials on $REMOTE_HOST"
else
  echo "==> Logging in to $ZOT_REGISTRY"
  printf '%s' "$ZOT_PASSWORD" | ssh "$REMOTE_HOST" "$login_cmd"
fi

echo "==> Pushing $TARGET_IMAGE"
if ! ssh "$REMOTE_HOST" "$push_cmd"; then
  echo "hint: set ZOT_INSECURE=true when the registry certificate does not match $ZOT_REGISTRY" >&2
  if [ -t 0 ]; then
    read -rs -p "zot password for ${ZOT_USER} (stored credentials failed): " ZOT_PASSWORD
    echo
    printf '%s' "$ZOT_PASSWORD" | ssh "$REMOTE_HOST" "$login_cmd"
    ssh "$REMOTE_HOST" "$push_cmd" || die "push failed after login"
  else
    die "push failed; set ZOT_PASSWORD or log in on $REMOTE_HOST"
  fi
fi

echo "==> Verifying $TARGET_IMAGE"
ssh "$REMOTE_HOST" "$verify_cmd" | head -c 400
echo

echo
echo "ISO:      $WEB_ROOT/$(basename "$ISO_PATH")"
if [ -n "$WEB_URL_BASE" ]; then
  echo "ISO URL:  ${WEB_URL_BASE%/}/$(basename "$ISO_PATH")"
fi
echo "Provider: $TARGET_IMAGE"
