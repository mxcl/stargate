# Stargate

Stargate is a macOS project browser with Git history, diffs, staging, peer sync,
backups and a terminal for each checkout. [Rex](https://www.superlogical.com/rex)
keeps shells running when you close a pane or quit Stargate.

The peer sync engine exchanges Git objects and snapshots of refs. Each checkout
keeps its own branches, index and working tree. Read [the sync contract](DESIGN.md)
before enabling sync or configuring retention and cleanup.

## Build on macOS

Use an Apple silicon Mac with macOS 26, Xcode 26 or newer, Rust with Cargo,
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

SSH tabs run OpenSSH in a local Rex session. Configure known hosts and
noninteractive login first. Remote completions need portal-completions at
/Applications/Stargate.app/Contents/Helpers/portal-completions on an app host
or ~/.local/lib/stargate/portal-completions on a headless host. A dropped SSH
connection can end the remote shell. Output produced while detached may be
missing. Open agent terminals on the Mac running the job.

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
