#!/bin/sh
# Turns the built binary into an ad-hoc signed macOS app bundle.
# Usage, from the project root: sh packaging/build.sh <binary> <outdir>
set -eu

binary=$1
outdir=$2
template=$(dirname "$0")/Info.plist.in

# Two steps, so that a failing brandinfo stops the script.
names=$(go run ./cmd/brandinfo)
eval "$names"

app=$outdir/$NAME.app
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$binary" "$app/Contents/MacOS/$ID"

sed -e "s|@NAME@|$NAME|g" \
	-e "s|@ID@|$ID|g" \
	-e "s|@BUNDLE_ID@|$BUNDLE_ID|g" \
	-e "s|@VERSION@|$VERSION|g" \
	"$template" >"$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist"

want=$(plutil -extract LSMinimumSystemVersion raw "$app/Contents/Info.plist")
have=$(otool -l "$binary" | awk '/LC_BUILD_VERSION/ {f=1} f && /minos/ {print $2; exit}')
if [ "$have" != "$want" ]; then
	echo "The binary needs macOS $have, but Info.plist says $want" >&2
	exit 1
fi

codesign --force --sign - --identifier "$BUNDLE_ID" "$app"
codesign --verify --strict "$app"

printf '%s\n' "$app"
