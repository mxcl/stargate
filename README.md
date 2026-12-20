# Stargate

Stargate is a macOS project browser with Git history, diffs, staging, peer sync,
backups and a terminal for each checkout. [Rex](https://www.superlogical.com/rex)
keeps shells running when you close a pane or quit Stargate.

![Stargate](docs/portal-hub-screenshot.png)

The peer sync engine exchanges Git objects and snapshots of refs. Each checkout
keeps its own branches, index and working tree. Read [the sync contract](DESIGN.md)
before enabling sync or configuring retention and cleanup.

GitHub catch-up fetches use HTTPS. Configure a Git HTTPS credential helper
for private repositories. Stargate preserves existing Git remotes, including
those created by earlier releases. Manual Git commands use your own settings.

The menu helper imports the former Portal GitHub session from Keychain once.
macOS may ask permission to read the old item. Peer sync runs independently
of this prompt. The GitHub connection controls relay events and notifications.
The relay never supplies Git passwords. Without APNs registration, the menu
helper listens for live events even while the project window is closed.

## Build on macOS

Use an Apple silicon Mac with macOS 26, Xcode 26 or newer, Rust with Cargo, Go 1.25 or newer,
and Python 3. Install Rex in /Applications and open it once. The terminal checks
for Rex 1.0.1, API 31, build fd6318a2. Its streaming protocol is version-specific.

```sh
git clone https://github.com/mxcl/stargate.git
cd stargate
scripts/install.sh
.build/Stargate.app/Contents/MacOS/PortalApp --check-rex
open .build/Stargate.app
```

The script builds an ad hoc signed app under .build. It leaves /Applications
and running helpers alone. Set STARGATE_SIGNING_IDENTITY for a signed build.
Push notifications also require a matching STARGATE_PUSH_PROFILE and the
[relay](Relay/README.md). The app and login item use dev.mxcl.stargate and
dev.mxcl.stargate.menu-helper. Sign in to GitHub again under the new identity.

**Upgrading from the combined app** — quit the old app and stop its login item
before running this build. They use the same sync configuration and engine
socket. Legacy terminal sessions stay with the old daemon. Stargate starts
a separate terminal catalog in ~/Library/Application Support/Stargate.

## Notarize a local release

With the project Developer ID identity and IrnBru configured, review the
Stargate-specific script once with `bru bless "$PWD/scripts/build-notarize-app.sh"`.
Run `scripts/notarize.sh` to rebuild, submit to Apple, staple the ticket and
verify Gatekeeper acceptance. The result stays in .build until installed.

After installation, run `scripts/test-installed-sync.sh` to exercise the
installed portald in both directions using disposable repositories. Check the
menu helper separately for live connections to configured peers.

## Terminals

[Terminal](Terminal) contains the Swift package, renderer, Rust stream and
completion helpers, resources and tests shared with Portal. No additional
checkout or Portal installation is needed. Each project shell has an exact
Rex block binding. Closing a used tab detaches it. Exiting a session closes
that block. Shell integration changes prompt and input handling, so use
Stargate for those shells. Command history and output are stored locally.

### Remote project shells

Install the matching Rex server on each peer. In Rex, add a direct Tailscale
endpoint with a label matching the Stargate peer alias (case insensitive).
Use the Rex node's HTTPS name ending in .ts.net or its owner-only Tailscale
IPv4 listener, for example `http://100.64.0.10:7297`. Check with
`rex hosts check`. No remote Portal helper is required.

New tabs run on the remote Rex daemon. Stargate checks the API build, host
identity and Tailscale authentication, and saves the endpoint with each tab.
If the endpoint or machine changes, open a new tab. Git replication, backups
and project observation require [direct Tailscale enrollment](Transport/README.md).
The remote shell uses its own editor commands. Agent panes open on the job's Mac.

Stargate uses Rex for remote file suggestions and the project observer for
Git status. Remote command recall is stored locally per host. Remote PATH
scanning and shell-based Fig generators are unavailable. Output and exit
status can be lost if a command finishes during a cold disconnect.

## Test

```sh
GIT_CONFIG_GLOBAL=/dev/null swift test --no-parallel
swift test --package-path Terminal
cargo test --locked --manifest-path Terminal/TerminalHelpers/Cargo.toml
REX_PORTAL_INTEGRATION=1 REX_PORTAL_TEST_APP="$PWD/.build/Stargate.app" \
  swift test --package-path Terminal
```

The last command creates temporary Rex sessions. It checks live streaming,
reconnection, shell identity, history, shared Vim rendering and agent attachment.


To test direct remote terminals, supply comma-separated `peer:directory:kernel`
entries for hosts already registered in Rex. The test uses disposable sessions,
interrupts its own stream helper and verifies shell reuse across reattachment.

```sh
REX_REMOTE_HOSTS="build:/tmp:Linux,mac:/tmp:Darwin" \
REX_REMOTE_HELPER="$PWD/.build/Stargate.app/Contents/Helpers/portal-rex-stream" \
  swift test --package-path Terminal --filter remoteRex
```

### Live GitHub fetch test

Choose a repository with a main branch. The test creates a temporary checkout,
uses an SSH-formatted origin, fetches through Stargate's HTTPS path and checks
the resulting tracking ref against the GitHub API. The local commit and origin
must stay unchanged. For private repositories, the CLI and Git each need access.

```sh
export STARGATE_TEST_GITHUB_REPO=mxcl/stargate
export STARGATE_TEST_GITHUB_MAIN=$(gh api "repos/$STARGATE_TEST_GITHUB_REPO/commits/main" --jq .sha)
swift test --filter liveGitHubHTTPSFetch
```
