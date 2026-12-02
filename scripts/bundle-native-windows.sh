#!/usr/bin/env bash
# Build Ringo for Windows x64 with the native local wrapper (native-lite-server.exe
# + host DLLs + fetched & slimmed Android x86_64 .so libs) staged into
# resources/windows-amd64/ for `go tool mygo build` and the NSIS installer.
#
# Apple's proprietary Android .so files are fetched at build/release time from
# AMDL-Web/wrapper (or copied from WRAPPER_ROOTFS_DIR when offline) and are never
# committed to the Ringo repository.
set -euo pipefail

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
NATIVE_LITE_DIR="${NATIVE_LITE_DIR:-$ROOT/../native-lite}"
NATIVE_DIST_DIR="${NATIVE_DIST_DIR:-}"
NATIVE_RUNTIME_DIR="${NATIVE_RUNTIME_DIR:-}"
UCRT_BIN="${UCRT_BIN:-/ucrt64/bin}"
WRAPPER_ROOTFS_DIR="${WRAPPER_ROOTFS_DIR:-}"
RES_WIN="$ROOT/resources/windows-amd64"
STAGE_ONLY=0
SKIP_BUILD=0

for arg in "$@"; do
  case "$arg" in
    --stage-only) STAGE_ONLY=1 ;;
    --skip-build) SKIP_BUILD=1 ;;
    *) echo "unknown option: $arg" >&2; exit 2 ;;
  esac
done

[ -d "$NATIVE_LITE_DIR/windows" ] || { echo "native-lite/windows not found: $NATIVE_LITE_DIR/windows" >&2; exit 1; }

if [ -n "$NATIVE_DIST_DIR" ]; then
  RT_SRC="$NATIVE_DIST_DIR"
elif [ -n "$NATIVE_RUNTIME_DIR" ]; then
  RT_SRC="$NATIVE_RUNTIME_DIR"
elif [ -f "$NATIVE_LITE_DIR/windows/dist/windows-amd64/native-lite-server.exe" ]; then
  RT_SRC="$NATIVE_LITE_DIR/windows/dist/windows-amd64"
elif [ -f "$NATIVE_LITE_DIR/windows/runtime/windows-amd64/native-lite-server.exe" ]; then
  RT_SRC="$NATIVE_LITE_DIR/windows/runtime/windows-amd64"
else
  echo "missing Windows native-lite binaries; set NATIVE_DIST_DIR or NATIVE_RUNTIME_DIR" >&2
  exit 1
fi

for req in \
  "$RT_SRC/native-lite-server.exe" \
  "$RT_SRC/libdrm_client.dll" \
  "$RT_SRC/libhybris-core.dll" \
  "$RT_SRC/hybris-linker/q.so"; do
  [ -f "$req" ] || { echo "missing native-lite output: $req" >&2; exit 2; }
done

cleanup() {
  if [ "$STAGE_ONLY" -eq 0 ] && [ "${KEEP_NATIVE_RESOURCES:-0}" != "1" ]; then
    rm -rf "$RES_WIN"
  fi
}
trap cleanup EXIT

rm -rf "$RES_WIN"
mkdir -p "$RES_WIN/native-runtime/hybris-linker" "$RES_WIN/native-runtime/notices" "$RES_WIN/native-runtime/rootfs/system/lib64"

echo "[ringo-win] staging native-lite runtime..."
cp -f "$RT_SRC/native-lite-server.exe" "$RES_WIN/native-runtime/native-lite-server.exe"
cp -f "$RT_SRC/libdrm_client.dll" "$RT_SRC/libhybris-core.dll" "$RES_WIN/native-runtime/"
cp -f "$RT_SRC/hybris-linker/q.so" "$RES_WIN/native-runtime/hybris-linker/q.so"

for dll in libstdc++-6.dll libgcc_s_seh-1.dll libwinpthread-1.dll; do
  if [ -f "$RT_SRC/$dll" ]; then
    cp -f "$RT_SRC/$dll" "$RES_WIN/native-runtime/$dll"
  elif [ -f "$UCRT_BIN/$dll" ]; then
    cp -f "$UCRT_BIN/$dll" "$RES_WIN/native-runtime/$dll"
  else
    echo "missing MinGW runtime DLL: $dll (checked $RT_SRC and $UCRT_BIN)" >&2
    exit 2
  fi
done

if [ -d "$RT_SRC/notices" ] && [ "$(ls -A "$RT_SRC/notices" 2>/dev/null)" ]; then
  cp -f "$RT_SRC/notices/"* "$RES_WIN/native-runtime/notices/"
else
  SHARED_TP="$NATIVE_LITE_DIR/third_party"
  copy_notice() {
    local src="$1"
    local dst_name="$2"
    [ -f "$src" ] || { echo "missing required license/notice: $src" >&2; exit 2; }
    cp -f "$src" "$RES_WIN/native-runtime/notices/$dst_name"
  }

  copy_notice "$NATIVE_LITE_DIR/LICENSE" "LICENSE"
  copy_notice "$SHARED_TP/THIRD_PARTY.md" "THIRD_PARTY.md"
  copy_notice "$SHARED_TP/LICENSE.Adam" "LICENSE.Adam"
  copy_notice "$SHARED_TP/LICENSE.cJSON" "LICENSE.cJSON"
  copy_notice "$SHARED_TP/LICENSE.cpp-httplib" "LICENSE.cpp-httplib"
  copy_notice "$SHARED_TP/dobby/LICENSE" "LICENSE.Dobby"
  for lic in \
    LICENSE.Apache2 \
    LICENSE.BSD-2 \
    LICENSE.BSD-3 \
    LICENSE.BSD-4 \
    LICENSE.GPL3 \
    LICENSE.ISC \
    LICENSE.LGPLv21 \
    LICENSE.MIT; do
    copy_notice "$SHARED_TP/libhybris-win/$lic" "$lic"
  done
  if [ -f "$SHARED_TP/dobby/VERSION.native-lite" ]; then
    cp -f "$SHARED_TP/dobby/VERSION.native-lite" "$RES_WIN/native-runtime/notices/Dobby.VERSION.native-lite"
  fi

  FULL_COMMIT="$(git -C "$NATIVE_LITE_DIR" rev-parse HEAD 2>/dev/null || echo unknown)"
  WRAPPER_PIN="$(awk -F'"' '/^DEFAULT_WRAPPER_REF = "/ { print $2; exit }' "$NATIVE_LITE_DIR/windows/scripts/fetch-wrapper-lib64.py" 2>/dev/null || true)"
  cat > "$RES_WIN/native-runtime/notices/PINS.txt" <<PINS
Source repository: https://github.com/AMDL-Web/native-lite @ ${FULL_COMMIT}
LGPL-2.1 compliance: libhybris-core.dll and hybris-linker/q.so are built as
separate dynamically linked libraries from third_party/libhybris-win/ and may
be rebuilt and replaced independently. Complete corresponding source code is
available at the repository and commit above.

MinGW-w64 / GCC runtime DLLs (libstdc++-6.dll, libgcc_s_seh-1.dll,
libwinpthread-1.dll): redistributed from MSYS2 UCRT64 under GPL-3.0 with the
GCC Runtime Library Exception 3.1 (libstdc++/libgcc) and MIT/BSD (winpthreads).

Android x86_64 runtime pins: https://github.com/AMDL-Web/wrapper @ ${WRAPPER_PIN:-unknown}
See windows/scripts/fetch-wrapper-lib64.py for the exact SHA-256 lock list.
The Android Apple libraries are proprietary runtime dependencies and are not
covered by the open-source AGPL-3.0/MIT/Apache-2.0/LGPL-2.1 notices.
PINS
fi

echo "[ringo-win] fetching & slimming Android x86_64 runtime from AMDL-Web/wrapper..."
FETCH_ARGS=("$RES_WIN/native-runtime/rootfs/system/lib64")
if [ -n "$WRAPPER_ROOTFS_DIR" ]; then
  FETCH_ARGS+=(--from-dir "$WRAPPER_ROOTFS_DIR")
elif [ -d "$ROOT/../wrapper/rootfs/system/lib64" ]; then
  FETCH_ARGS+=(--from-dir "$ROOT/../wrapper/rootfs/system/lib64")
fi
python3 "$NATIVE_LITE_DIR/windows/scripts/fetch-wrapper-lib64.py" "${FETCH_ARGS[@]}"

if [ "$STAGE_ONLY" -eq 1 ] || [ "$SKIP_BUILD" -eq 1 ]; then
  echo "[ringo-win] staged resources in $RES_WIN"
  exit 0
fi

echo "[ringo-win] building Ringo Windows x64 + NSIS installer..."
cd "$ROOT"
# shellcheck disable=SC2086
go tool mygo build -platform windows/amd64 ${MYGO_BUILD_FLAGS:-}
echo "[ringo-win] bundled native wrapper in $ROOT/build/windows-amd64"
