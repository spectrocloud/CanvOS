# iSM build example

These files build the Ubuntu 24.04 installer ISO and provider image with Dell
iDRAC Service Module (iSM) 5.4.2.0.

```bash
cp examples/ism/.arg .arg
cp examples/ism/user-data user-data
# replace REPLACE_WITH_EDGE_HOST_TOKEN in user-data
export REMOTE_HOST=sc-gw
export ZOT_REGISTRY=10.117.0.3:30003
export ZOT_INSECURE=true
./scripts/build-and-publish-edge-artifacts.sh
```

The script uses the zot credentials stored on the remote host. It prompts for
`ZOT_PASSWORD` only when the push fails. Run the script with `--help` for all
values.
