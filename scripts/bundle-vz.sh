#!/bin/sh
# Build Ringo for this Mac with the local wrapper's amdl-vz runner and guest
# runtime in the app bundle. The VM pieces come from the sibling wrapper
# repository; the app is still ad-hoc signed, as mygo build signs it.
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
VZ_DIR=${WRAPPER_VZ_DIR:-"$ROOT/../wrapper/vz"}
APP=${1:-"$ROOT/build/darwin-arm64/Ringo.app"}
DIST="$VZ_DIR/dist"
SIGN_IDENTITY=${SIGN_IDENTITY:--}

if [ ! -d "$VZ_DIR" ]; then
	echo "wrapper vz repository not found: $VZ_DIR" >&2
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

cd "$ROOT"
go tool mygo build -platform darwin/arm64 -skip-dmg

RES="$APP/Contents/Resources"
if [ ! -d "$RES" ]; then
	echo "app bundle resources not found: $RES" >&2
	exit 1
fi
mkdir -p "$RES/bin" "$RES/vz-runtime"
install -m 755 "$DIST/amdl-vz" "$RES/bin/amdl-vz"
install -m 644 "$DIST/Image" "$RES/vz-runtime/Image"
install -m 644 "$DIST/amdl-vz-initramfs.cpio.gz" "$RES/vz-runtime/amdl-vz-initramfs.cpio.gz"

codesign --force --sign "$SIGN_IDENTITY" --entitlements "$VZ_DIR/entitlements.plist" "$RES/bin/amdl-vz"
codesign --force --sign "$SIGN_IDENTITY" "$APP"
codesign --verify --deep --strict --verbose=2 "$APP"

echo "bundled amdl-vz in $APP"
