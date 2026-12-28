#!/bin/bash
# Run after the TanStack Start client build. The finished app embeds all assets.
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ $# -gt 1 || (${1:-} != "" && $1 != "--app") ]]; then
  echo "Usage: scripts/package.sh [--app]" >&2
  exit 2
fi
if [[ "$(go env GOHOSTOS)" != darwin || "$(go env GOHOSTARCH)" != arm64 ]]; then
  echo "Packaging requires an Apple Silicon Mac." >&2
  exit 1
fi

export GOOS=darwin GOARCH=arm64 CGO_ENABLED=0
mkdir -p build
stage=$(mktemp -d "$PWD/build/.omnimail.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
app="$stage/OmniMail.app"
resources="$app/Contents/Resources"
binary="$app/Contents/MacOS/OmniMail"
icons="$stage/AppIcon.iconset"
mkdir -p "$resources" "$app/Contents/MacOS" "$icons"

for size in 16 32 128 256 512; do
  sips -z "$size" "$size" assets/app-icon.png --out "$icons/icon_${size}x${size}.png" >/dev/null
  sips -z "$((size*2))" "$((size*2))" assets/app-icon.png --out "$icons/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$icons" -o "$resources/AppIcon.icns"

version=$(node -p 'require("./package.json").version || "0.1.0"')
cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleExecutable</key><string>OmniMail</string>
  <key>CFBundleIdentifier</key><string>com.herlanai.omnimail</string>
  <key>CFBundleName</key><string>OmniMail</string>
  <key>CFBundleDisplayName</key><string>OmniMail</string>
  <key>CFBundleVersion</key><string>14</string>
  <key>CFBundleDevelopmentRegion</key><string>en</string>
  <key>CFBundleLocalizations</key><array><string>en</string><string>zh-Hans</string></array>
  <key>CFBundleShortVersionString</key><string>$version</string>
  <key>CFBundleIconFile</key><string>AppIcon.icns</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>LSApplicationCategoryType</key><string>public.app-category.productivity</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
plutil -lint "$app/Contents/Info.plist"

go build -trimpath -ldflags="-s -w" -o "$binary" .
lipo -verify_arch arm64 "$binary"
node scripts/licenses.mjs "$resources/licenses"
codesign --force --sign - --timestamp=none "$app"
codesign --verify --strict --verbose=2 "$app"

# Publish only after verification. Preserve the app even if DMG creation fails.
if [[ -e build/OmniMail.app ]]; then
  mv build/OmniMail.app "$stage/previous.app"
fi
mv "$app" build/OmniMail.app
echo "$PWD/build/OmniMail.app"
if [[ ! -e build/omnimail && ! -L build/omnimail ]]; then
  ln -s OmniMail.app/Contents/MacOS/OmniMail build/omnimail
fi
build/OmniMail.app/Contents/MacOS/OmniMail --help >/dev/null
if [[ ${1:-} == "--app" ]]; then
  exit 0
fi

dmgtool=build/package-env/bin/dmgbuild
if [[ ! -x "$dmgtool" ]]; then
  python3 -m venv build/package-env
  build/package-env/bin/python -m pip install --disable-pip-version-check -r scripts/dmg-requirements.txt
fi
node scripts/installer.mjs "$stage"
image=OmniMail-darwin-arm64.dmg
"$dmgtool" -s scripts/dmg.py -D "art=$stage/installer.png" OmniMail "$stage/$image"
hdiutil verify "$stage/$image"
# Signing the source .app is insufficient if Finder metadata was added in the image.
(
  mount="$stage/mounted"
  hdiutil attach -readonly -nobrowse -noverify -mountpoint "$mount" "$stage/$image"
  trap 'hdiutil detach "$mount"' EXIT
  test -f "$mount/.background.tiff"
  test -f "$mount/.DS_Store"
  test "$(readlink "$mount/Applications")" = /Applications
  codesign --verify --deep --strict --verbose=2 "$mount/OmniMail.app"
)
mv -f "$stage/$image" "build/$image"
echo "$PWD/build/$image"
