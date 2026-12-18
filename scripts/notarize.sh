#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
export STARGATE_SIGNING_IDENTITY="${STARGATE_SIGNING_IDENTITY:-Developer ID Application: Max Howell (ZU76A67LGU)}"
scripts/install.sh
app="$PWD/.build/Stargate.app"
/opt/bru/bin/bru run "$PWD/scripts/build-notarize-app.sh" "$app"
codesign --verify --strict --deep "$app"
spctl --assess --type execute --verbose=2 "$app"
