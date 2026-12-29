#!/bin/bash
# Run after the TanStack Start client build. The finished app embeds all assets.
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ $# -gt 1 || (${1:-} != "" && $1 != "--app") ]]; then
  echo "Usage: scripts/package.sh [--app]" >&2
  exit 2
fi
if [[ "$(go env GOHOSTOS)" != darwin ]]; then
  echo "Packaging requires macOS." >&2
  exit 1
fi

export GOOS=darwin CGO_ENABLED=0 GOAMD64=v1
mkdir -p build
stage=$(mktemp -d "$PWD/build/.omnimail.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
template="$stage/template"
resources="$template/Contents/Resources"
executable="Contents/MacOS/OmniMail"
icons="$stage/AppIcon.iconset"
mkdir -p "$resources" "$template/Contents/MacOS" "$icons"

for size in 16 32 128 256 512; do
  sips -z "$size" "$size" assets/app-icon.png --out "$icons/icon_${size}x${size}.png" >/dev/null
  sips -z "$((size*2))" "$((size*2))" assets/app-icon.png --out "$icons/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$icons" -o "$resources/AppIcon.icns"

version=$(node -p 'require("./package.json").version || "0.1.0"')
cat > "$template/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleExecutable</key><string>OmniMail</string>
  <key>CFBundleIdentifier</key><string>com.herlanai.omnimail</string>
  <key>CFBundleName</key><string>OmniMail</string>
  <key>CFBundleDisplayName</key><string>OmniMail</string>
  <key>CFBundleVersion</key><string>23</string>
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
plutil -lint "$template/Contents/Info.plist"

# Build both slices once and collect licenses for both dependency graphs.
for arch in arm64 amd64; do
  GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$stage/$arch" .
  GOARCH="$arch" node scripts/licenses.mjs "$resources/licenses"
done
lipo -create "$stage/arm64" "$stage/amd64" -output "$stage/universal"

verify_bundle() {
  local bundle=$1 target=$2 binary="$1/$executable"
  local slices
  slices=$(lipo -archs "$binary")
  case "$target:$slices" in
    arm64:arm64|amd64:x86_64|universal:"x86_64 arm64"|universal:"arm64 x86_64") ;;
    *) echo "Unexpected architectures in $target bundle: $slices" >&2; return 1 ;;
  esac
  codesign --verify --deep --strict --all-architectures --verbose=2 "$bundle"
}

make_bundle() {
  local bundle=$1 target=$2
  cp -R "$template" "$bundle"
  cp "$stage/$target" "$bundle/$executable"
  codesign --force --sign - --timestamp=none "$bundle"
  verify_bundle "$bundle" "$target"
}

# Keep the developer app and CLI runnable on either Mac, without Rosetta.
app="$stage/OmniMail.app"
make_bundle "$app" universal
"$app/$executable" --help >/dev/null

# Publish only after verification. Preserve the app even if DMG creation fails.
if [[ -e build/OmniMail.app ]]; then
  mv build/OmniMail.app "$stage/previous.app"
fi
mv "$app" build/OmniMail.app
echo "$PWD/build/OmniMail.app"
if [[ ! -e build/omnimail && ! -L build/omnimail ]]; then
  ln -s OmniMail.app/Contents/MacOS/OmniMail build/omnimail
fi
if [[ ${1:-} == "--app" ]]; then
  exit 0
fi

dmgtool=build/package-env/bin/dmgbuild
if [[ ! -x "$dmgtool" ]]; then
  python3 -m venv build/package-env
  build/package-env/bin/python -m pip install --disable-pip-version-check -r scripts/dmg-requirements.txt
fi
node scripts/installer.mjs "$stage"
targets=(arm64 amd64 universal)
for target in "${targets[@]}"; do
  bundle="$PWD/build/OmniMail.app"
  if [[ "$target" != universal ]]; then
    mkdir "$stage/$target-bundle"
    bundle="$stage/$target-bundle/OmniMail.app"
    make_bundle "$bundle" "$target"
  fi
  image="$stage/OmniMail-darwin-$target.dmg"
  "$dmgtool" -s scripts/dmg.py -D "app=$bundle" -D "art=$stage/installer.png" OmniMail "$image"
  hdiutil verify "$image"
  # Check the actual copy packaged by Finder, including every signed slice.
  (
    mount="$stage/mounted-$target"
    hdiutil attach -readonly -nobrowse -noverify -mountpoint "$mount" "$image"
    trap 'hdiutil detach "$mount"' EXIT
    test -f "$mount/.background.tiff"
    test -f "$mount/.DS_Store"
    test "$(readlink "$mount/Applications")" = /Applications
    verify_bundle "$mount/OmniMail.app" "$target"
    cmp "$bundle/$executable" "$mount/OmniMail.app/$executable"
  )
done

# Never mix new and stale disk images if one target fails validation.
for target in "${targets[@]}"; do
  image="OmniMail-darwin-$target.dmg"
  mv -f "$stage/$image" "build/$image"
  echo "$PWD/build/$image"
done
