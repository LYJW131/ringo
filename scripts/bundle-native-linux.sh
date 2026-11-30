#!/usr/bin/env bash
# Build Ringo for linux/amd64 with the native local wrapper (wrapper-manager +
# native-lite-server + host libs + locked Android x86_64 .so runtime fetched
# from AMDL-Web/wrapper) bundled into the .deb and .tar.gz packages.
#
# Usage:
#   scripts/bundle-native-linux.sh [--keep-resources]
#
# Environment overrides:
#   WRAPPER_MANAGER_DIR   path to wrapper/manager (default: ../wrapper/manager)
#   NATIVE_LITE_DIR       path to native-lite (default: ../native-lite)
#   NATIVE_BUILD_DIR      path to built native-lite runtime (default: $NATIVE_LITE_DIR/runtime/linux-amd64)
#   NATIVE_DIST_DIR       optional pre-packaged native-lite-linux-amd64 directory
#   NATIVE_RUNTIME_SRC    Android x86_64 lib64 dir or "download" (default: download)
#   SKIP_MYGO_BUILD       set to 1 to only stage resources/linux-amd64/
set -euo pipefail

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
MANAGER_DIR="${WRAPPER_MANAGER_DIR:-$ROOT/../wrapper/manager}"
NATIVE_LITE_DIR="${NATIVE_LITE_DIR:-$ROOT/../native-lite}"
NATIVE_BUILD_DIR="${NATIVE_BUILD_DIR:-$NATIVE_LITE_DIR/runtime/linux-amd64}"
NATIVE_DIST_DIR="${NATIVE_DIST_DIR:-}"
NATIVE_RUNTIME_SRC="${NATIVE_RUNTIME_SRC:-download}"
KEEP_RESOURCES=0

for arg in "$@"; do
  case "$arg" in
    --keep-resources) KEEP_RESOURCES=1 ;;
    *) echo "unknown argument: $arg" >&2; exit 2 ;;
  esac
done

[ -d "$MANAGER_DIR" ] || { echo "wrapper/manager not found: $MANAGER_DIR" >&2; exit 1; }

STAGE="$(mktemp -d)"
RES_DIR="$ROOT/resources/linux-amd64"
cleanup() {
  rm -rf "$STAGE"
  if [ "$KEEP_RESOURCES" -ne 1 ]; then
    rm -rf "$RES_DIR"
  fi
}
trap cleanup EXIT

echo "[ringo-linux] building wrapper-manager (linux/amd64)..."
(cd "$MANAGER_DIR" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$STAGE/wrapper-manager" .)

PKG=""
if [ -n "$NATIVE_DIST_DIR" ]; then
  PKG="$NATIVE_DIST_DIR"
else
  if [ ! -x "$NATIVE_BUILD_DIR/native-lite-server" ]; then
    if [ "$(uname -s)" = "Linux" ] && [ "$(uname -m)" = "x86_64" ] && [ -x "$NATIVE_LITE_DIR/linux/scripts/build-linux-amd64.sh" ]; then
      echo "[ringo-linux] building native-lite linux-amd64..."
      "$NATIVE_LITE_DIR/linux/scripts/build-linux-amd64.sh" "$STAGE/native-work" "$STAGE/native-build"
      NATIVE_BUILD_DIR="$STAGE/native-build"
    else
      echo "native-lite linux build output not found at $NATIVE_BUILD_DIR/native-lite-server (set NATIVE_DIST_DIR or build on Linux x86_64)" >&2
      exit 1
    fi
  fi
  echo "[ringo-linux] packaging native-lite linux-amd64 (android runtime: $NATIVE_RUNTIME_SRC)..."
  "$NATIVE_LITE_DIR/linux/scripts/package-linux-amd64.sh" \
    "$NATIVE_BUILD_DIR" \
    "$NATIVE_RUNTIME_SRC" \
    "$STAGE/pkg"
  PKG="$STAGE/pkg/native-lite-linux-amd64"
fi

for required in \
  "$PKG/native-lite-server" \
  "$PKG/libdrm_client.so" \
  "$PKG/libhybris-core.so" \
  "$PKG/hybris-linker/q.so" \
  "$PKG/rootfs/system/lib64/libCoreFP.so"; do
  [ -f "$required" ] || { echo "missing packaged native file: $required" >&2; exit 1; }
done

rm -rf "$RES_DIR"
mkdir -p "$RES_DIR/bin" "$RES_DIR/native-runtime"
install -m 755 "$STAGE/wrapper-manager" "$RES_DIR/bin/wrapper-manager"
cp -a "$PKG/." "$RES_DIR/native-runtime/"
chmod 755 "$RES_DIR/native-runtime/native-lite-server"

# Ensure no proprietary .so is tracked in git.
if git -C "$ROOT" rev-parse --git-dir >/dev/null 2>&1 && [ -n "$(git -C "$ROOT" ls-files '*.so')" ]; then
  echo "error: .so files must never be tracked in ringo git repository" >&2
  exit 1
fi

if [ "${SKIP_MYGO_BUILD:-0}" = "1" ]; then
  echo "[ringo-linux] staged native bundle in $RES_DIR"
  exit 0
fi

cd "$ROOT"
echo "[ringo-linux] building Ringo packages (.deb + .tar.gz) via go tool mygo build..."
go tool mygo build -platform linux/amd64
echo "[ringo-linux] complete: build/linux-amd64/"
ls -la "$ROOT/build/linux-amd64"
