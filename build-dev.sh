#!/bin/sh
# Builds the plugin for a HolyArrs in developer mode into build/fidelity/.
# Copy the two files in that folder to <config folder>/plugins/_dev/fidelity/.
#
# Developer mode drops "icon_file" and never turns it into the icon (only the release tools do
# that), so this puts the icon in the manifest itself as a data URL. The manifest in the repo is
# left alone: it is the one that gets published.
set -eu
cd "$(dirname "$0")"
arch="${GOARCH:-amd64}"
out=build/fidelity
rm -rf "$out" && mkdir -p "$out"
GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -o "$out/plugin" .
python3 - "$out" <<'PY'
import base64, json, sys
m = json.load(open("holyarrs-plugin.json"))
icon = m.pop("icon_file")
m["icon"] = "data:image/svg+xml;base64," + base64.b64encode(open(icon, "rb").read()).decode()
json.dump(m, open(sys.argv[1] + "/holyarrs-plugin.json", "w"), indent=2, ensure_ascii=False)
PY
echo "built $out for linux/$arch:"
ls -l "$out"
