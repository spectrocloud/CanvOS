#!/bin/bash
#
# PE-10109: build (and keep current) the AIDE baseline that protects the audit
# tools.
#
# Why this exists
# ---------------
# The OpenSCAP STIG remediation (fix.sh) builds the AIDE database at rule 2,
# before auditd is installed at rule 133, so the database never contains
# auditctl/auditd/ausearch/aureport/autrace/augenrules.  It also writes the
# rules as /usr/sbin/<tool> and then rewrites them to /sbin/<tool> (a symlink,
# which AIDE does not follow).  The result is an integrity check that cannot see
# a replaced audit tool.
#
# A database built inside the image build is not usable as-is on an installed
# Kairos node either: the running root is a squashfs/erofs image, so inodes and
# ctimes (both in the default "Full" rule) differ from the build container, and
# /usr/local is the COS_PERSISTENT volume mounted over the image, so anything
# baked under /usr/local is hidden at runtime.  The database therefore has to be
# (re)built on the node, into persistent storage, once per image.
#
# Modes
# -----
#   --build   (re)write the config and build the database now.  Used as the last
#             step of the image build and by an operator (does not write the
#             stamp, so a fresh install still rebuilds at first boot).
#   --boot    no-op when the persistent database already matches the running
#             image, otherwise rebuild and write the stamp.  Run by
#             aide-baseline.service.
#   --force   like --build, but also writes the stamp.
#
# The stamp is derived from the image's own release files plus "is the database
# older than the image?"; it deliberately does not hash the audit tools, so a
# tampered tool cannot trigger a silent re-baseline of itself.
set -uo pipefail

# Debian's AIDE config fragments (e.g. 31_aide_apt) treat a *non-empty* DEBUG as
# "print debug output". Earthly exports DEBUG=false into every RUN step, which
# makes 31_aide_apt emit "1: deb, 2: ..." lines that AIDE rejects. Clear it (and
# the related AIDE debug switch) before any aide invocation.
unset DEBUG AIDE_DEBUG

CONF="${AIDE_CONF:-/etc/aide/aide.conf}"
DBDIR="${AIDE_DBDIR:-/usr/local/lib/aide}"
DB="$DBDIR/aide.db"
DBNEW="$DBDIR/aide.db.new"
STAMP="$DBDIR/.baseline-id"
LOCK="/run/aide-baseline.lock"
LOG_DIR="/var/log/aide"
LOG="$LOG_DIR/baseline.log"
TOOLS="auditctl auditd ausearch aureport autrace augenrules"
ATTRS="p+i+n+u+g+s+b+acl+xattrs+sha512"
# Kairos mounts COS_PERSISTENT at /usr/local and persists machine-owned state
# from it. These paths are not part of the immutable image, can be very large
# (container/Kubernetes data, provider images, /opt) and change constantly;
# hashing them makes first-boot and daily scans expensive and noisy without
# helping V-233142, which is about the audit tools in the image.
EXCLUDES="/usr/local
/opt
/home
/root
/var/lib/containerd
/var/lib/kubelet
/var/lib/rancher
/var/lib/etcd
/var/lib/longhorn
/var/lib/cni
/var/lib/calico
/var/lib/osd
/var/lib/rook
/var/lib/k0s
/var/lib/kairos
/var/lib/extensions
/var/lib/confexts
/var/lib/tailscale
/var/lib/wicked"

log() {
    local msg
    msg="$(date -u '+%Y-%m-%dT%H:%M:%SZ') $*"
    echo "$msg" >&2
    if mkdir -p "$LOG_DIR" 2>/dev/null; then
        echo "$msg" >>"$LOG" 2>/dev/null || true
    fi
}

die() {
    log "ERROR: $*"
    exit 1
}

image_id() {
    {
        cat /etc/kairos-release 2>/dev/null || true
        cat /etc/os-release 2>/dev/null || true
        # Written by +iso-image (PE version/tag) and by the base image Dockerfile.
        # /etc/kairos-release content can be identical across PE releases and
        # AuroraBoot normalizes image mtimes, so this is the reliable upgrade
        # signal when the after-upgrade hook did not run.
        cat /usr/lib/aide/build-id 2>/dev/null || true
    } | sha256sum | awk '{print $1}'
}

config_is_current() {
    [ -f "$CONF" ] || return 1

    # Exactly the three database settings, with the persistent values.
    [ "$(grep -cE '^[[:space:]]*database(_in|_out|_new)?[[:space:]]*=' "$CONF")" -eq 3 ] || return 1
    grep -qxF "database_in=file:$DB" "$CONF" || return 1
    grep -qxF "database_out=file:$DBNEW" "$CONF" || return 1
    grep -qxF "database_new=file:$DBNEW" "$CONF" || return 1

    [ "$(grep -cE '^[[:space:]]*@@define[[:space:]]+DBDIR[[:space:]]' "$CONF")" -eq 1 ] || return 1
    grep -qxF "@@define DBDIR $DBDIR" "$CONF" || return 1
    local p
    for p in $EXCLUDES; do
        [ "$(grep -cxF "!$p\$" "$CONF")" -eq 1 ] || return 1
    done

    local t
    for t in $TOOLS; do
        [ "$(grep -cxF "/usr/sbin/$t $ATTRS" "$CONF")" -eq 1 ] || return 1
        # Exactly one rule line for the tool, and it must be the /usr/sbin one.
        [ "$(grep -cE "^[[:space:]]*(/usr)?/sbin/$t([[:space:]]|\$)" "$CONF")" -eq 1 ] || return 1
    done

    grep -qxF '/var/log/aide/baseline\.log$ f VarFile' "$CONF" || return 1
    [ "$(grep -cE '^[[:space:]]*Checksums[[:space:]]*=' "$CONF")" -eq 1 ] || return 1
    grep -qxF 'Checksums = sha256+sha512' "$CONF" || return 1
    return 0
}

ensure_config() {
    [ -f "$CONF" ] || die "$CONF not found"
    if config_is_current; then
        log "$CONF is already configured for the persistent database"
        return 0
    fi

    # Drop every previous database path (including the deprecated bare
    # "database=" line the generated fix.sh appends) and any pre-existing
    # DBDIR definition, then add the persistent ones.  Literal paths (rather
    # than @@{DBDIR}) are required because Debian's aideinit and cron.daily
    # parse these lines with cut(1) and do not expand macros.
    sed -i -E \
        -e '/^[[:space:]]*database(_in|_out|_new)?[[:space:]]*=/d' \
        -e '/^[[:space:]]*@@define[[:space:]]+DBDIR[[:space:]]/d' \
        "$CONF"

    local p
    for p in $EXCLUDES; do
        sed -i -E "\#^[[:space:]]*!$p\$#d" "$CONF"
    done

    local t
    for t in $TOOLS; do
        # Remove both the /usr/sbin form this script writes and the broken
        # /sbin form produced by the 22.04 fix.sh sed block.
        sed -i -E "\#^[[:space:]]*(/usr)?/sbin/$t([[:space:]]|\$)#d" "$CONF"
    done

    # Ubuntu's default enables eight checksums, six of which are not
    # FIPS-approved (rmd160/haval/gost/crc32/tiger/whirlpool) and dominate the
    # scan time. Keep the FIPS-approved SHA-2 hashes only; the audit-tool rules
    # below still pin sha512, and this also satisfies the STIG
    # aide_use_fips_hashes requirement.
    if grep -qE '^[[:space:]]*Checksums[[:space:]]*=' "$CONF"; then
        sed -i -E 's/^[[:space:]]*Checksums[[:space:]]*=.*/Checksums = sha256+sha512/' "$CONF"
    else
        echo 'Checksums = sha256+sha512' >>"$CONF"
    fi

    {
        echo ""
        echo "# PE-10109: baseline lives on COS_PERSISTENT (/usr/local), see aide-baseline.sh"
        echo "@@define DBDIR $DBDIR"
        echo "database_in=file:$DB"
        echo "database_out=file:$DBNEW"
        echo "database_new=file:$DBNEW"
        for p in $EXCLUDES; do
            echo "!$p\$"
        done
        # The rebuild log lives under /var/log and is not security-relevant.
        echo '/var/log/aide/baseline\.log$ f VarFile'
        for t in $TOOLS; do
            echo "/usr/sbin/$t $ATTRS"
        done
    } >>"$CONF"

    log "Configured $CONF: database_in=$DB, database_out=$DBNEW, rules for $TOOLS"
}

build_db() {
    install -d -m 0700 -o root -g root "$DBDIR" || die "cannot create $DBDIR"
    rm -f "$DBNEW"

    local cfgout
    if ! cfgout="$(aide --config="$CONF" --config-check 2>&1)"; then
        log "$cfgout"
        log "Config tail:"
        tail -n 25 "$CONF" >&2
        die "aide rejected $CONF"
    fi

    log "Building AIDE database at $DBNEW (this can take a few minutes)"
    if ! aide --config="$CONF" --init; then
        rm -f "$DBNEW"
        die "aide --init failed"
    fi
    [ -s "$DBNEW" ] || die "aide --init produced no database"

    install -m 0600 -o root -g root "$DBNEW" "$DB" || die "cannot install $DB"
    rm -f "$DBNEW"

    # Self-test: the failure this ticket is about is exactly "the audit tools
    # are not in the database".  A limited check is cheap and fails loudly.
    local out
    if ! out="$(aide --config="$CONF" --check --limit '^/usr/sbin/au' 2>&1)"; then
        log "$out"
        die "audit tools are not stable in the fresh AIDE database"
    fi
    log "AIDE database built; limited audit-tool check reports no differences"
}

write_stamp() {
    image_id >"$STAMP.tmp" || die "cannot write $STAMP.tmp"
    chmod 0600 "$STAMP.tmp"
    mv -f "$STAMP.tmp" "$STAMP" || die "cannot install $STAMP"
    log "Recorded baseline stamp $(cat "$STAMP")"
}

needs_rebuild() {
    [ -s "$DB" ] || { log "No database at $DB"; return 0; }
    [ -f "$STAMP" ] || { log "No baseline stamp at $STAMP"; return 0; }

    local current
    current="$(image_id)"
    if [ "$(cat "$STAMP" 2>/dev/null)" != "$current" ]; then
        log "Image identity changed since the baseline was built"
        return 0
    fi
    # Release mtime is the image build time on an immutable image.  A database
    # older than that belongs to a previous image (upgrade with an unchanged
    # /etc/kairos-release).
    if [ /etc/kairos-release -nt "$DB" ]; then
        log "$DB is older than /etc/kairos-release (upgrade)"
        return 0
    fi
    return 1
}

case "${1:---boot}" in
    --build)
        ensure_config
        build_db
        ;;
    --force)
        ensure_config
        build_db
        write_stamp
        ;;
    --boot)
        # Live/recovery media are not the installed appliance; the image-baked
        # database (if visible) is left alone so install/recovery boots stay
        # fast.  Operators can still run --force there.
        if [ -e /run/cos/live_mode ] || [ -e /run/cos/recovery_mode ]; then
            log "Live/recovery mode; not rebuilding the AIDE baseline"
            exit 0
        fi

        exec 9>"$LOCK" || exit 0
        flock -n 9 || { log "Another baseline run holds $LOCK"; exit 0; }

        # Cheap when already correct: on our images this does not touch the
        # file, so the inode/ctime recorded in the first-boot database stays
        # valid across reboots.
        ensure_config

        if ! needs_rebuild; then
            log "AIDE baseline is current for this image"
            exit 0
        fi

        build_db
        write_stamp
        ;;
    *)
        echo "Usage: $0 [--build|--boot|--force]" >&2
        exit 2
        ;;
esac
