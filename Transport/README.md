# Direct Stargate connections

One client opens connections to the other hosts. Each replication stream carries
Git updates in both directions. Only receivers need a listener. Neither Rex nor
an SSH tunnel participates. This setting leaves Git remotes and manual Git
commands alone.

Build with `go build -trimpath -o stargate-link .` in this directory. For Linux
arm64 set `CGO_ENABLED=0 GOOS=linux GOARCH=arm64` when building. The macOS app
includes the client in Contents/Helpers. For standalone use, put it next to
portald. Run `go test -race ./...` on the build machine.

## Enrollment

1. Install the helper under the user who runs portald. Run `stargate-link init`
   once on each device. Keep ~/.config/stargate private. Exchange only node.crt
   over an authenticated channel, saving it under the peer's name. Never copy
   node.key. Certificates expire after two years. Before expiry generate a new
   pair in a fresh directory with `stargate-link --dir DIR init`, stop the
   affected connections and replace both the pair and its pins on peers.
2. Use `tailscale status --json` to obtain each device's IPv4 address, stable
   ID and numeric UserID. Use the actual Tailscale devices under the same owner,
   without tags. Allow the client to reach the receiver's port in tailnet policy.
   On macOS the Tailscale app must be in /Applications. Linux uses the local
   tailscaled Unix socket.
3. Create ~/.config/stargate/transport.json on each machine. Use its own
   Tailscale address and the same port throughout. An example receiver follows.

```json
{
  "Address": "100.64.0.2:7298",
  "Owner": 123456,
  "Peers": {
    "laptop": {"IP":"100.64.0.1","ID":"REPLACE_ME","Certificate":"laptop.crt"}
  },
  "Daemon": "/Applications/Stargate.app/Contents/Resources/portald",
  "Root": "/Users/example/src",
  "Backup": false
}
```

On the client omit Daemon, Root and Backup. List each receiver in Peers under
its exact Stargate alias. Set Backup on a receiver only to enable relaying to
its existing local backup service. Root must match the configured path exactly,
including trailing slashes. Keep the existing portald account and state path.
State is an optional server-side override for isolated deployments.

4. Run `stargate-link serve` as a supervised per-user service with restart on
   failure (launchd on macOS, systemd --user on Linux). Ensure Git is on PATH.
   Restart after editing enrollment. Test with
   `stargate-link connect ALIAS inspect --root ROOT`. A backup receiver accepts
   one live replication session at a time.
5. Stop the local menu helper before editing config-v2.json. Back it up, then
   set `"transport":"tailscale"` on each enrolled hosts entry. Restart and
   check acknowledgment logs for each connection, including backups. Never run
   two connections against the same state file. To roll back, stop the helper,
   set `"transport":"ssh"` and restart. Older entries without transport use SSH.

Both endpoints verify the actual TCP peer address with Tailscale WhoIs and
require the enrolled owner, stable ID, IP and pinned TLS certificate. The
listener binds only its configured Tailscale IPv4 address. Enroll only trusted
devices. Every enrolled client can request project operations under the
configured root, including writes and restores, plus backup operations if
enabled. Requests select allowlisted portald operations and arguments, with no
remote shell. Link protocol stargate/1 carries stdin, stdout, stderr, EOF and
exit status separately. The existing portald version checks and state ownership
still apply. Authentication failures never trigger an automatic SSH retry.
