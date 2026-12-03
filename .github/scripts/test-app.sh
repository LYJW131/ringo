#!/usr/bin/env bash
# Runs internal/app tests across parallel worker processes with optional
# cross-runner sharding. Each worker process has its own TestMain, temp dir,
# and mainThread loop, so serial UI tests run concurrently without sharing
# package-level state. Compatible with macOS Bash 3.2 and Linux Bash 5+.
set -euo pipefail

if [ "${1:-}" = "--worker" ]; then
  bin="$APP_TEST_BIN"
  batch="$2"
  log="${batch}.log"
  [ -s "$batch" ] || exit 0
  pat="^($(paste -sd '|' "$batch"))$"
  if ! (cd internal/app && "$bin" -test.timeout=5m -test.run "$pat") >"$log" 2>&1; then
    {
      echo "=== FAILED BATCH: $(basename "$batch") ==="
      cat "$log"
    } >&2
    exit 1
  fi
  exit 0
fi

shard_index="${1:-1}"
shard_total="${2:-1}"

if ! [[ "$shard_index" =~ ^[0-9]+$ ]] || ! [[ "$shard_total" =~ ^[0-9]+$ ]] ||
  [ "$shard_total" -lt 1 ] || [ "$shard_index" -lt 1 ] || [ "$shard_index" -gt "$shard_total" ]; then
  echo "usage: $0 [shard_index shard_total]" >&2
  exit 2
fi

procs="${RINGO_TEST_PROCS:-}"
if [ -z "$procs" ]; then
  if command -v nproc >/dev/null 2>&1; then
    procs=$(nproc)
  elif command -v sysctl >/dev/null 2>&1; then
    procs=$(sysctl -n hw.ncpu 2>/dev/null || echo 4)
  else
    procs=4
  fi
fi
[ "$procs" -lt 1 ] && procs=1

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

start_sec=$(date +%s)
go test -c -o "$tmp/app.test" ./internal/app

all_list="$tmp/all.txt"
"$tmp/app.test" -test.list '^(Test|Example)' | grep -E '^(Test|Example)' | LC_ALL=C sort >"$all_list"

shard_list="$tmp/shard.txt"
awk -v idx="$shard_index" -v total="$shard_total" '((NR - 1) % total) == (idx - 1)' "$all_list" >"$shard_list"

total_count=$(wc -l <"$all_list" | tr -d ' ')
shard_count=$(wc -l <"$shard_list" | tr -d ' ')
if [ "$shard_count" -eq 0 ]; then
  echo "ringo/internal/app shard ${shard_index}/${shard_total}: 0/${total_count} tests"
  exit 0
fi

batches=$((procs * 3))
if [ "$batches" -gt "$shard_count" ]; then
  batches="$shard_count"
fi

awk -v n="$batches" -v dir="$tmp" '{
  b = (NR - 1) % n
  print $0 >> (dir "/batch-" sprintf("%03d", b))
}' "$shard_list"

echo "ringo/internal/app shard ${shard_index}/${shard_total}: running ${shard_count}/${total_count} tests across ${batches} batches (${procs} workers)"

batch_files="$tmp/batches.txt"
find "$tmp" -maxdepth 1 -name 'batch-*' ! -name '*.log' | LC_ALL=C sort >"$batch_files"

script_path="$0"
case "$script_path" in
  /*) ;;
  *) script_path="$(pwd)/$script_path" ;;
esac

APP_TEST_BIN="$tmp/app.test" xargs -P "$procs" -n 1 bash "$script_path" --worker <"$batch_files"

elapsed=$(( $(date +%s) - start_sec ))
echo "ok  	ringo/internal/app (shard ${shard_index}/${shard_total}, ${shard_count}/${total_count} tests)	${elapsed}s"
