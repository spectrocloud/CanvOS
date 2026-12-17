#!/bin/sh
# uncomment the line below to enable debug mode
set -ex
update-ca-certificates

# CanvOS wrapper entrypoint for the EarthBuild client image.
#
# EarthBuild renamed the CLI to `earth` and moved its per-installation state
# from ~/.earthly to ~/.earth. This script mirrors the image's own
# /usr/bin/earth-entrypoint.sh, with two CanvOS additions: it refreshes the CA
# bundle after the certs volume is mounted, and it keeps the /etc/{ca,cert,key}.pem
# links that the buildkitd configuration expects.
EARTH_DEBUG=${EARTH_DEBUG:-${EARTHLY_DEBUG:-false}}
if [ "$EARTH_DEBUG" = "true" ]; then
    set -x
    export EARTH_DEBUG
fi

# The published image is built with the installation name "earth". Resolve it
# the same way the CLI does, and keep honouring the pre-rename location for one
# deprecation cycle so an existing ~/.earthly or /etc/.earthly mount still works.
earth_installation_name="${EARTH_IMAGE_INSTALLATION_NAME:-earth}"
earth_config="/etc/.${earth_installation_name}/config.yml"
earth_config_deprecated="/etc/.earthly/config.yml"
if [ ! -f "$earth_config" ] && [ -f "$earth_config_deprecated" ]; then
    earth_config="$earth_config_deprecated"
fi

if [ ! -f "$earth_config" ]; then
    # Missing config, generate it and use the env vars
    # Do not do both, since that would write to the mounted config
    mkdir -p "$(dirname "$earth_config")" && touch "$earth_config"

    # Apply global configuration
    if [ -n "$GLOBAL_CONFIG" ]; then
        earth --config "$earth_config" config global "$GLOBAL_CONFIG"
    fi

    # Apply git configuration
    if [ -n "$GIT_CONFIG" ]; then
        earth --config "$earth_config" config git "$GIT_CONFIG"
    fi
fi

# If no host specified, start an internal buildkit. If it is specified, rely on external setup
if [ -z "$NO_BUILDKIT" ]; then
    if [ -z "$BUILDKIT_HOST" ]; then
        if ! captest --text | grep sys_admin >/dev/null; then
            echo 1>&2 "Container appears to be running unprivileged. Currently, privileged mode is required when buildkit runs inside the container."
            echo 1>&2 "To run this image without buildkit, set the environment variable NO_BUILDKIT=1"
            exit 1
        fi

        if [ -f "/sys/fs/cgroup/cgroup.controllers" ]; then
            echo >&2 "detected cgroups v2; earthly-entrypoint.sh running under pid=$$ with controllers \"$(cat /sys/fs/cgroup/cgroup.controllers)\" in group $(cat /proc/self/cgroup)"
            test "$(cat /sys/fs/cgroup/cgroup.type)" = "domain" || (echo >&2 "WARNING: invalid root cgroup type: $(cat /sys/fs/cgroup/cgroup.type)")
        fi

        # generate certificates
        earth --config "$earth_config" --buildkit-host=tcp://127.0.0.1:8372 bootstrap --certs-hostname="$(hostname)" --no-buildkit --force-certificate-generation

        earth_certs_dir="${HOME:-/root}/.${earth_installation_name}/certs"
        if [ ! -d "$earth_certs_dir" ] && [ -d "${HOME:-/root}/.earthly/certs" ]; then
            earth_certs_dir="${HOME:-/root}/.earthly/certs"
        fi
        if [ ! -d "$earth_certs_dir" ]; then
            echo >&2 "earthly-entrypoint.sh: expected generated certificates in $earth_certs_dir, but that directory does not exist"
            exit 1
        fi

        # buildkitd's generated config loads TLS material from this directory.
        if [ ! -d /etc/earth-certs ] && [ ! -L /etc/earth-certs ]; then
            ln -s "$earth_certs_dir" /etc/earth-certs
        fi

        if [ ! -f /etc/ca.pem ]; then
            ln -s "$earth_certs_dir/ca_cert.pem" /etc/ca.pem
        fi
        if [ ! -f /etc/cert.pem ]; then
            ln -s "$earth_certs_dir/buildkit_cert.pem" /etc/cert.pem
        fi
        if [ ! -f /etc/key.pem ]; then
            ln -s "$earth_certs_dir/buildkit_key.pem" /etc/key.pem
        fi

        export BUILDKIT_TCP_TRANSPORT_ENABLED=true
        export BUILDKIT_TLS_ENABLED=true

        /usr/bin/entrypoint.sh \
            buildkitd \
            --config=/etc/buildkitd.toml \
            >/var/log/buildkitd.log 2>&1 \
            &

        if [ "$BUILDKIT_DEBUG" = "true" ]; then
            tail -f /var/log/buildkitd.log &
        fi

        EARTH_BUILDKIT_HOST="tcp://$(hostname):8372" # hostname is not recognized as local for this reason
        export EARTH_BUILDKIT_HOST
    else
        export EARTH_BUILDKIT_HOST="$BUILDKIT_HOST"
    fi
    ! "$EARTH_DEBUG" || echo 1>&2 "Using $EARTH_BUILDKIT_HOST as buildkit daemon"
fi

if [ -n "$SRC_DIR" ]; then
    echo 1>&2 'Please note that SRC_DIR is deprecated. This script will no longer automatically switch to it in the future.'
    echo 1>&2 'Please change the container'"'"'s working directory instead (e.g. via docker run -w)'
    cd "$SRC_DIR"
fi

if [ -n "$EARTH_EXEC_CMD" ]; then
    export earth_config
    export earthly_config="$earth_config"
    exec "$EARTH_EXEC_CMD"
    exit 1 # this should never be reached
fi

# Run earth with given args.
# Exec so we don't have to trap and manage signal propagation
exec earth --config "$earth_config" "$@"
