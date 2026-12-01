#!/bin/sh
# Build Ringo for macOS arm64 with the native local wrapper (native-lite-server +
# pinned Android arm64 runtime) bundled in Ringo.app.
#
# Usage:
#   scripts/bundle-native.sh [--stage-only] [path/to/Ringo.app]
#
# With --stage-only, stages native-runtime/ into resources/darwin-arm64/ so
# `go tool mygo build -platform darwin/arm64,...` bundles and signs it into the
# arm64 .app and .dmg automatically (used by release CI).
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
NATIVE_LITE_DIR=${NATIVE_LITE_DIR:-"$ROOT/../native-lite"}
NATIVE_BUILD_DIR=${NATIVE_BUILD_DIR:-"$NATIVE_LITE_DIR/macos/inkcitrus/build"}
NATIVE_RUNTIME_SRC=${NATIVE_RUNTIME_SRC:-"$NATIVE_LITE_DIR/macos/inkcitrus/native/macos/android-arm64"}
SIGN_IDENTITY=${SIGN_IDENTITY:--}
STAGE_ONLY=0
APP=""

for arg in "$@"; do
	case "$arg" in
	--stage-only) STAGE_ONLY=1 ;;
	*) APP=$arg ;;
	esac
done
APP=${APP:-"$ROOT/build/darwin-arm64/Ringo.app"}

STAGE=$(mktemp -d)
trap 'rm -rf "$STAGE"' EXIT

if [ ! -x "$NATIVE_BUILD_DIR/core-loader" ]; then
	if [ -x "$NATIVE_LITE_DIR/macos/scripts/build-macos-arm64.sh" ]; then
		echo "building native-lite macOS arm64 core-loader..."
		NATIVE_BUILD_DIR="$STAGE/build"
		"$NATIVE_LITE_DIR/macos/scripts/build-macos-arm64.sh" "$NATIVE_BUILD_DIR"
	else
		echo "native-lite macOS core-loader not found: $NATIVE_BUILD_DIR/core-loader" >&2
		exit 1
	fi
fi

if [ "$NATIVE_RUNTIME_SRC" != "download" ] && [ ! -d "$NATIVE_RUNTIME_SRC" ]; then
	NATIVE_RUNTIME_SRC=download
fi

echo "packaging native-lite macOS arm64 runtime (source: $NATIVE_RUNTIME_SRC)..."
"$NATIVE_LITE_DIR/macos/scripts/package-macos-arm64.sh" \
	"$NATIVE_BUILD_DIR" \
	"$NATIVE_RUNTIME_SRC" \
	"$STAGE/pkg"

PKG="$STAGE/pkg/native-lite-macos-arm64"
if [ ! -x "$PKG/native-lite-server" ]; then
	echo "packaged native-lite-server missing in $PKG" >&2
	exit 1
fi

if git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 && [ -n "$(git -C "$ROOT" ls-files '*.so')" ]; then
	echo "error: .so files must never be tracked in ringo git repository" >&2
	exit 1
fi

if [ "$STAGE_ONLY" -eq 1 ]; then
	RES_DARWIN="$ROOT/resources/darwin-arm64"
	rm -rf "$RES_DARWIN"
	mkdir -p "$RES_DARWIN/native-runtime"
	cp -R "$PKG/." "$RES_DARWIN/native-runtime/"
	chmod 755 "$RES_DARWIN/native-runtime/native-lite-server"
	echo "staged macOS native wrapper in $RES_DARWIN"
	exit 0
fi

cd "$ROOT"
go tool mygo build -platform darwin/arm64 -skip-dmg

RES="$APP/Contents/Resources"
if [ ! -d "$RES" ]; then
	echo "app bundle resources not found: $RES" >&2
	exit 1
fi
rm -rf "$RES/vz-runtime" "$RES/bin/amdl-vz" "$RES/bin/wrapper-manager" "$RES/native-runtime"
mkdir -p "$RES/native-runtime"
cp -R "$PKG/." "$RES/native-runtime/"
chmod 755 "$RES/native-runtime/native-lite-server"

codesign --force --sign "$SIGN_IDENTITY" "$RES/native-runtime/native-lite-server"
codesign --force --sign "$SIGN_IDENTITY" "$APP"
codesign --verify --deep --strict --verbose=2 "$APP"

echo "bundled native wrapper in $APP"
