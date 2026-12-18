#!/bin/bash
# Exercise both directions in isolated repositories without touching configured peers.
set -euo pipefail
app=${1:-/Applications/Stargate.app}
daemon="$app/Contents/Resources/portald"
root=$(mktemp -d "${TMPDIR:-/tmp}/stargate-sync.XXXXXXXX")
trap 'rm -rf "$root"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null
git init -q -b main "$root/seed"
git -C "$root/seed" -c user.name=Test -c user.email=test@example.invalid commit -qm seed --allow-empty
project_id=$(uuidgen | tr A-Z a-z)
for side in alpha beta; do
  repo="$root/$side/demo"
  git clone -q --no-local "$root/seed" "$repo"
  echo "$project_id" > "$repo/.git/portal-project-id"
  echo "$side" > "$repo/file"
  git -C "$repo" add file
  git -C "$repo" -c user.name=Test -c user.email=test@example.invalid commit -qm "$side"
  git -C "$repo" rev-parse HEAD > "$root/$side.head"
  cp "$repo/.git/config" "$root/$side.config"
  echo dirty >> "$repo/file"
done
sync_peer() {
  "$daemon" sync-once --source-root "$root/$1" --destination-root "$root/$2" \
    --machine "$1" --state "$root/$1.state"
  repo="$root/$2/demo"
  test "$(git -C "$repo" rev-parse "refs/remotes/$1/main")" = "$(cat "$root/$1.head")"
  test "$(git -C "$repo" show "refs/remotes/$1/main:file")" = "$1"
  test "$(git -C "$repo" rev-parse HEAD)" = "$(cat "$root/$2.head")"
  cmp "$root/$2.config" "$repo/.git/config"
  test "$(git -C "$repo" status --porcelain)" = ' M file'
  test "$(tail -1 "$repo/file")" = dirty
}
sync_peer alpha beta
sync_peer beta alpha
echo "Peer objects and remote refs verified both ways. Local branches and edits preserved."
