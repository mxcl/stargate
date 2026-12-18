#!/bin/bash
# Assemble a local build. Never replace a running sync helper as a side effect.
set -euo pipefail
cd "$(dirname "$0")/.."
repo_dir=$PWD
swift build -c release --disable-automatic-resolution
build_dir=$(swift build -c release --show-bin-path)
stage=$(mktemp -d "$PWD/.build/stage.XXXXXX")
trap 'rm -rf "$stage"' EXIT
app="$stage/Stargate.app"
menu="$app/Contents/Library/LoginItems/Portal Menu Helper.app"
mkdir -p "$app/Contents/MacOS" "$menu/Contents/MacOS" "$menu/Contents/Resources"
Terminal/scripts/bundle.sh "$app/Contents" "$build_dir"
(cd Transport && CGO_ENABLED=0 go build -trimpath -o "$app/Contents/Helpers/stargate-link" .)
cp "$build_dir/PortalApp" "$app/Contents/MacOS/"
cp -R "$build_dir/stargate_PortalApp.bundle" "$build_dir/textual_Textual.bundle" "$build_dir/swiftui-math_SwiftUIMath.bundle" "$app/Contents/Resources/"
cp "$build_dir/portald" "$app/Contents/Resources/portald"
cp "$build_dir/portal" "$app/Contents/Resources/portal"
# Old peer configurations can still request the old paths; exec the newly named binaries.
for alias in git-sync gitinuumd; do
  cat > "$app/Contents/Resources/$alias" <<'SH'
#!/bin/sh
exec "$(dirname "$0")/portald" "$@"
SH
  chmod 755 "$app/Contents/Resources/$alias"
done
cat > "$app/Contents/Resources/gitinuum" <<'SH'
#!/bin/sh
exec "$(dirname "$0")/portal" "$@"
SH
chmod 755 "$app/Contents/Resources/gitinuum"
cp "$app/Contents/Resources/session-icon.png" "$menu/Contents/Resources/"
install -m 755 "$repo_dir/app/install-portal.command" "$app/Contents/Resources/install-portal.command"
cp "$build_dir/PortalMenuBar" "$menu/Contents/MacOS/PortalMenuBar"
cp "$repo_dir/app/Info.plist" "$app/Contents/Info.plist"
cp "$repo_dir/app/MenuInfo.plist" "$menu/Contents/Info.plist"
test "$(/usr/bin/plutil -extract CFBundleIdentifier raw "$app/Contents/Info.plist")" = "dev.mxcl.stargate"
test "$(/usr/bin/plutil -extract CFBundleIdentifier raw "$menu/Contents/Info.plist")" = "dev.mxcl.stargate.menu-helper"
if /usr/bin/plutil -extract LSUIElement raw "$app/Contents/Info.plist" >/dev/null 2>&1; then
  echo "The foreground app must not be an LSUIElement." >&2
  exit 1
fi
test "$(/usr/bin/plutil -extract LSUIElement raw "$menu/Contents/Info.plist")" = "true"
xcrun actool "$repo_dir/app/AppIcon.icon" \
  --compile "$app/Contents/Resources" \
  --platform macosx \
  --target-device mac \
  --minimum-deployment-target 26.0 \
  --app-icon AppIcon \
  --include-all-app-icons \
  --enable-on-demand-resources NO \
  --output-partial-info-plist "$stage/IconInfo.plist" >/dev/null
test -f "$app/Contents/Resources/Assets.car"
test -f "$app/Contents/Resources/AppIcon.icns"
for icon in AppIcon.icns Assets.car; do
  ln "$app/Contents/Resources/$icon" "$menu/Contents/Resources/$icon"
done


identity=${STARGATE_SIGNING_IDENTITY:--}
timestamp=--timestamp=none
if [[ "$identity" == "Developer ID Application: "* ]]; then timestamp=--timestamp; fi
sign() { codesign --force --sign "$identity" --options runtime "$timestamp" "$@"; }
for binary in "$app/Contents/Helpers/"* "$app/Contents/Resources/"{portal,portald}; do
  sign "$binary"
done
if [[ -n "${STARGATE_PUSH_PROFILE:-}" ]]; then
  security cms -D -i "$STARGATE_PUSH_PROFILE" > "$stage/push-profile.plist"
  python3 scripts/prepare-push-signing.py "$stage/push-profile.plist" \
    "$stage/push-entitlements.plist" "$menu/Contents/Info.plist"
  cp "$STARGATE_PUSH_PROFILE" "$menu/Contents/embedded.provisionprofile"
  sign --entitlements "$stage/push-entitlements.plist" "$menu"
else
  sign "$menu"
fi
sign "$app"
codesign --verify --strict --deep "$app"
rm -rf .build/Stargate.app
mv "$app" .build/
echo "$PWD/.build/Stargate.app"
