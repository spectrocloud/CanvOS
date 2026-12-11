# iSM build example

These files build the Ubuntu 24.04 installer ISO and provider image with Dell
iDRAC Service Module (iSM) 5.4.2.0.

1. Copy the files to the repository root:
   ```shell
   cp examples/ism/.arg .arg
   cp examples/ism/user-data user-data
   ```
2. Replace `REPLACE_WITH_EDGE_HOST_TOKEN` in `user-data`.
3. Build and publish both artifacts:
   ```shell
   ./scripts/build-and-publish-edge-artifacts.sh
   ```

The script reads site values from `~/.canvos-publish.env`. Set at least
`REMOTE_HOST` and `ZOT_REGISTRY`. Run the script with `--help` for all values.
