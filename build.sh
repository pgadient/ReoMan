#!/bin/sh
# Builds reoman for all platforms into ./dist (on Mac or Linux)
# Every build gets the next version (0.1.0, 0.1.1, ...); the last one is kept in VERSION.
# dist/release/ holds the same programs under the names for a GitHub release.
set -e
cd "$(dirname "$0")"
VER=0.1.0
if [ -f VERSION ]; then
	VER=$(awk -F. '{ printf "%d.%d.%d", $1, $2, $3 + 1 }' VERSION)
fi
echo "ReoMan $VER"
export CGO_ENABLED=0
go run scripts/licenses.go
go vet ./...
go test ./...
rm -rf dist/release
mkdir -p dist/release
build() {
	echo "-> dist/$4"
	# Windows: a GUI program (no console window for the tray icon and the service)
	gui=""; [ "$1" = windows ] && gui=-H=windowsgui
	GOOS=$1 GOARCH=$2 GOARM=$3 go build -trimpath -ldflags "-s -w $gui -X main.version=$VER" -o "dist/$4" .
	cp "dist/$4" "dist/release/ReoMan-$VER-$5"
}
build windows amd64 "" reoman-windows-amd64.exe win-x64.exe
build windows arm64 "" reoman-windows-arm64.exe win-arm64.exe
build darwin  amd64 "" reoman-mac-intel         macos-x64
build darwin  arm64 "" reoman-mac-apple         macos-arm64
build linux   amd64 "" reoman-linux-amd64       linux-x86_64
build linux   arm64 "" reoman-linux-arm64       linux-aarch64
build linux   arm   7  reoman-linux-armv7       linux-armv7
# Mac: a folder "ReoMan" with ReoMan.app (program, icon, Info.plist), install.command
# and README-macos.txt as .tar.gz
macpkg() {
	echo "-> dist/release/ReoMan-$VER-$2.tar.gz"
	tmp=$(mktemp -d)
	app="$tmp/ReoMan/ReoMan.app/Contents"
	mkdir -p "$app/MacOS" "$app/Resources"
	cp "dist/$1" "$app/MacOS/reoman"
	cp packaging/macos/reoman.icns "$app/Resources/"
	sed "s/@VERSION@/$VER/g" packaging/macos/Info.plist > "$app/Info.plist"
	cp packaging/macos/install.command packaging/macos/README-macos.txt "$tmp/ReoMan/"
	chmod 755 "$app/MacOS/reoman" "$tmp/ReoMan/install.command"
	tar -czf "dist/release/ReoMan-$VER-$2.tar.gz" -C "$tmp" ReoMan
	rm -rf "$tmp" "dist/release/ReoMan-$VER-$2"
}
macpkg reoman-mac-apple macos-arm64
macpkg reoman-mac-intel macos-x64
echo "$VER" > VERSION
echo "Fertig: ReoMan $VER in dist/"
