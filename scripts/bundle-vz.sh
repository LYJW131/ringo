#!/bin/sh
# Build Ringo for this Mac with the local wrapper's amdl-vz runner and guest
# runtime in the app bundle. The VM pieces come from the sibling wrapper
# repository; the app is still ad-hoc signed, as mygo build signs it.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
VZ_DIR=${WRAPPER_VZ_DIR:-"$ROOT/../wrapper/vz"}
SIGNIN_DIR=${SIGNIN_WINDOW_DIR:-"$ROOT/../amcore-go/wrapperhost/signinwindow"}
APP=${1:-"$ROOT/build/darwin-arm64/Ringo.app"}
DIST="$VZ_DIR/dist"
SIGNIN_APP="$SIGNIN_DIR/dist/Apple Music Sign-In.app"
SIGN_IDENTITY=${SIGN_IDENTITY:--}

if [ ! -d "$VZ_DIR" ]; then
	echo "wrapper vz repository not found: $VZ_DIR" >&2
	exit 1
fi
if [ ! -d "$SIGNIN_DIR" ]; then
	echo "sign-in window source not found: $SIGNIN_DIR" >&2
	exit 1
fi

host_stale=0
if [ ! -x "$DIST/amdl-vz" ]; then
	host_stale=1
else
	for src in "$VZ_DIR"/cmd/amdl-vz/*.go "$VZ_DIR/go.mod" "$VZ_DIR/go.sum"; do
		if [ "$src" -nt "$DIST/amdl-vz" ]; then
			host_stale=1
			break
		fi
	done
fi
if [ "$host_stale" = 1 ]; then
	make -C "$VZ_DIR" host
fi
if [ ! -f "$DIST/Image" ] || [ ! -f "$DIST/amdl-vz-initramfs.cpio.gz" ] || [ "$VZ_DIR/build-guest.sh" -nt "$DIST/Image" ] || [ "$VZ_DIR/build-guest.sh" -nt "$DIST/amdl-vz-initramfs.cpio.gz" ]; then
	make -C "$VZ_DIR" guest
fi

signin_stale=0
if [ ! -x "$SIGNIN_APP/Contents/MacOS/wrapper-signin" ]; then
	signin_stale=1
else
	for src in "$SIGNIN_DIR/SignInWindow.swift" "$SIGNIN_DIR/Info.plist" "$SIGNIN_DIR/build.sh"; do
		if [ "$src" -nt "$SIGNIN_APP/Contents/MacOS/wrapper-signin" ]; then
			signin_stale=1
			break
		fi
	done
fi
if [ "$signin_stale" = 1 ]; then
	"$SIGNIN_DIR/build.sh"
fi

cd "$ROOT"
go tool mygo build -platform darwin/arm64 -skip-dmg

RES="$APP/Contents/Resources"
if [ ! -d "$RES" ]; then
	echo "app bundle resources not found: $RES" >&2
	exit 1
fi
mkdir -p "$RES/bin" "$RES/vz-runtime" "$RES/bin/Apple Music Sign-In.app"
install -m 755 "$DIST/amdl-vz" "$RES/bin/amdl-vz"
install -m 644 "$DIST/Image" "$RES/vz-runtime/Image"
install -m 644 "$DIST/amdl-vz-initramfs.cpio.gz" "$RES/vz-runtime/amdl-vz-initramfs.cpio.gz"
(cd "$SIGNIN_APP" && COPYFILE_DISABLE=1 tar -cf - .) | (cd "$RES/bin/Apple Music Sign-In.app" && tar -xf -)

codesign --force --sign "$SIGN_IDENTITY" --entitlements "$VZ_DIR/entitlements.plist" "$RES/bin/amdl-vz"
codesign --force --sign "$SIGN_IDENTITY" "$RES/bin/Apple Music Sign-In.app"
codesign --force --sign "$SIGN_IDENTITY" "$APP"
codesign --verify --deep --strict --verbose=2 "$APP"

echo "bundled amdl-vz and Apple Music Sign-In in $APP"
