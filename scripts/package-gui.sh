#!/usr/bin/env bash
# Packages the desktop application, athq-gui, for the platform this runs on,
# into dist/:
#
#   macOS    athq-gui_<version>_darwin_universal.zip   athq.app, amd64 and arm64
#   Windows  athq-gui_<version>_windows_<arch>.zip      athq-gui.exe
#   Linux    athq-gui_<version>_linux_<arch>.tar.xz     with a Makefile to install it
#
# Usage: scripts/package-gui.sh [VERSION]
#
# VERSION defaults to 0.0.0; a leading v is dropped. The build needs cgo and
# the platform's OpenGL headers, see the README.
set -euo pipefail

version="${1:-0.0.0}"
version="${version#v}"
# The bundles want a plain x.y.z; a pre-release suffix stays in the file names.
app_version="${version%%-*}"
build="${GITHUB_RUN_NUMBER:-1}"
commit="$(git rev-parse --short HEAD)"
date="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
goos="$(go env GOOS)"
goarch="$(go env GOARCH)"

root="$(cd "$(dirname "$0")/.." && pwd)"
src="$root/cmd/athq-gui"
dist="$root/dist"
mkdir -p "$dist"

# The fyne tool is pinned in go.mod. Build it before GOFLAGS carries the
# application's linker flags.
fyne="$(GOFLAGS='' go tool -n fyne)"

# fyne adds -D_FORTIFY_SOURCE=3 to the C flags except on Ubuntu amd64, but
# Ubuntu's gcc defines it already, and runtime/cgo, built with -Werror, then
# fails as it is redefined (on Ubuntu arm64). fyne puts its flags after these,
# so drop the built-in definition and define the same value fyne does, which
# is no redefinition.
if [[ "$goos" == linux ]]; then
	export CGO_CFLAGS="${CGO_CFLAGS:+$CGO_CFLAGS }-U_FORTIFY_SOURCE -D_FORTIFY_SOURCE=3"
fi

# fyne reads the linker flags from GOFLAGS, which is split on spaces.
export GOFLAGS="-ldflags=-X=main.version=$version -ldflags=-X=main.commit=$commit -ldflags=-X=main.date=$date"

# fyne package bumps the build number in FyneApp.toml; leave it as it was.
cp "$src/FyneApp.toml" "$dist/.FyneApp.toml"
trap 'mv "$dist/.FyneApp.toml" "$src/FyneApp.toml"' EXIT

cd "$src"
"$fyne" package --target "$goos" --release --app-version "$app_version" --app-build "$build"

case "$goos" in
darwin)
	# Without a Developer ID the bundle is not signed or notarized, but an
	# arm64 Mac runs nothing without at least an ad hoc signature.
	codesign --force --deep --sign - athq.app
	out="$dist/athq-gui_${version}_darwin_universal.zip"
	rm -f "$out"
	ditto -c -k --keepParent athq.app "$out"
	rm -rf athq.app
	;;
windows)
	# The bundle is named after the application; keep the executable's name
	# apart from the command line tool's athq.exe.
	mv -f athq.exe athq-gui.exe
	out="$dist/athq-gui_${version}_windows_${goarch}.zip"
	rm -f "$out"
	if command -v 7z >/dev/null; then
		7z a -tzip "$out" athq-gui.exe >/dev/null
	else
		powershell -NoProfile -Command "Compress-Archive -Force -Path athq-gui.exe -DestinationPath '$out'"
	fi
	rm -f athq-gui.exe
	;;
linux)
	out="$dist/athq-gui_${version}_linux_${goarch}.tar.xz"
	mv -f athq.tar.xz "$out"
	;;
*)
	echo "package-gui.sh: $goos is not packaged" >&2
	exit 1
	;;
esac
echo "$out"
