#!/bin/sh
# Build Ringo for this Mac with the native local wrapper (wrapper-manager +
# native-lite-server + pinned Android arm64 runtime) bundled in Ringo.app.
# Replaces the Virtualization.framework Linux VM with the native runtime.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
MANAGER_DIR=${WRAPPER_MANAGER_DIR:-"$ROOT/../wrapper/manager"}
NATIVE_LITE_DIR=${NATIVE_LITE_DIR:-"$ROOT/../native-lite"}
NATIVE_BUILD_DIR=${NATIVE_BUILD_DIR:-"$NATIVE_LITE_DIR/macos/inkcitrus/build"}
NATIVE_RUNTIME_SRC=${NATIVE_RUNTIME_SRC:-"$NATIVE_LITE_DIR/macos/inkcitrus/native/macos/android-arm64"}
APP=${1:-"$ROOT/build/darwin-arm64/Ringo.app"}
SIGN_IDENTITY=${SIGN_IDENTITY:--}

if [ ! -d "$MANAGER_DIR" ]; then
	echo "wrapper/manager repository not found: $MANAGER_DIR" >&2
	exit 1
fi
if [ ! -x "$NATIVE_BUILD_DIR/core-loader" ]; then
	echo "native-lite macOS core-loader not found: $NATIVE_BUILD_DIR/core-loader" >&2
	exit 1
fi

STAGE=$(mktemp -d)
trap 'rm -rf "$STAGE"' EXIT

echo "building wrapper-manager (darwin/arm64)..."
(cd "$MANAGER_DIR" && CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o "$STAGE/wrapper-manager" .)

echo "packaging native-lite macOS arm64 runtime..."
"$NATIVE_LITE_DIR/macos/scripts/package-macos-arm64.sh" \
	"$NATIVE_BUILD_DIR" \
	"$NATIVE_RUNTIME_SRC" \
	"$STAGE/pkg"

PKG="$STAGE/pkg/native-lite-macos-arm64"
if [ ! -x "$PKG/native-lite-server" ]; then
	echo "packaged native-lite-server missing in $PKG" >&2
	exit 1
fi

cd "$ROOT"
go tool mygo build -platform darwin/arm64 -skip-dmg

RES="$APP/Contents/Resources"
if [ ! -d "$RES" ]; then
	echo "app bundle resources not found: $RES" >&2
	exit 1
fi
rm -rf "$RES/vz-runtime" "$RES/bin/amdl-vz" "$RES/native-runtime"
mkdir -p "$RES/bin" "$RES/native-runtime"
install -m 755 "$STAGE/wrapper-manager" "$RES/bin/wrapper-manager"
cp -R "$PKG/." "$RES/native-runtime/"
chmod 755 "$RES/native-runtime/native-lite-server"

codesign --force --sign "$SIGN_IDENTITY" "$RES/bin/wrapper-manager"
codesign --force --sign "$SIGN_IDENTITY" "$RES/native-runtime/native-lite-server"
codesign --force --sign "$SIGN_IDENTITY" "$APP"
codesign --verify --deep --strict --verbose=2 "$APP"

echo "bundled native wrapper in $APP"
