#!/bin/sh
# Run via make dmg. Both distribution channels use the same disk image.
set -eu

app=build/AfterF12.app
plist=$app/Contents/Info.plist
version=$(plutil -extract CFBundleShortVersionString raw "$plist")
bundle_id=$(plutil -extract CFBundleIdentifier raw "$plist")
executable=$(plutil -extract CFBundleExecutable raw "$plist")
minimum=$(plutil -extract LSMinimumSystemVersion raw "$plist")
arch=$(lipo -archs "$app/Contents/MacOS/$executable")

# Keep the cask's platform requirements honest as the app evolves.
if [ "$arch" != arm64 ] || [ "$minimum" != 13.0 ]; then
    echo "Expected an arm64 app for macOS 13.0; got $arch for $minimum" >&2
    exit 1
fi
printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || {
    echo "Expected a numeric major.minor.patch version" >&2
    exit 1
}

tmp=$(mktemp -d build/.dmg.XXXXXXXX)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
mkdir "$tmp/root"
ditto "$app" "$tmp/root/AfterF12.app"
codesign --verify --strict "$tmp/root/AfterF12.app"
ln -s /Applications "$tmp/root/Applications"

image=AfterF12-$version-arm64.dmg
hdiutil create -quiet -volname AfterF12 -fs HFS+ -format UDZO \
    -srcfolder "$tmp/root" "$tmp/$image"
hdiutil verify -quiet "$tmp/$image"

# Hash the finished image, not the app or a previous build of this version.
(cd "$tmp" && shasum -a 256 "$image" > "$image.sha256")
digest=$(cut -d ' ' -f 1 "$tmp/$image.sha256")
sed -e "s/@VERSION@/$version/g" -e "s/@SHA256@/$digest/g" \
    -e "s/@BUNDLE_ID@/$bundle_id/g" packaging/afterf12.rb.in > "$tmp/afterf12.rb"

out=build/dist/$version
mkdir -p "$out/Casks"
mv "$tmp/$image" "$tmp/$image.sha256" "$out/"
mv "$tmp/afterf12.rb" "$out/Casks/"
echo "$out/$image"
echo "$out/$image.sha256"
echo "$out/Casks/afterf12.rb"
echo "Local preview only. This target does not notarize or publish the app."
