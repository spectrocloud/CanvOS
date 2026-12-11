# iSM build example

These files build the Ubuntu 24.04 installer ISO and provider image with Dell iDRAC Service Module (iSM) 5.4.2.0.

Set `OS_VERSION=24.04` in `.arg` to enable iSM. iSM 5.4.2.0 has no Ubuntu 22.04 package. The build downloads the Dell tarball, checks its SHA-256, runs the Dell installer in silent mode, and enables the `dcismeng` service. The installer ISO and the provider image both include iSM.

The vendor installer checks for Dell hardware. The build sets `IGNORE_GENERATION=1` to skip that check. The service starts at boot on a PowerEdge host.

`scripts/build-and-publish-edge-artifacts.sh` builds both artifacts, installs the ISO into the Apache web root on the remote host, and pushes the provider image into zot from that host.

```bash
cp examples/ism/.arg .arg
cp examples/ism/user-data user-data
# replace REPLACE_WITH_EDGE_HOST_TOKEN in user-data
export REMOTE_HOST=sc-gw
export ZOT_REGISTRY=10.117.0.3:30003
export ZOT_INSECURE=true
./scripts/build-and-publish-edge-artifacts.sh
```

The script uses the zot credentials stored on the remote host. It prompts for `ZOT_PASSWORD` only when the push fails. Run the script with `--help` for all values.
