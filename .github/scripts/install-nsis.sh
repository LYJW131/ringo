#!/usr/bin/env bash
# Installs NSIS (makensis) on Ubuntu runners while isolating apt from flaky
# third-party PPAs and automatically falling back to Ubuntu archive mirrors if
# the default Azure mirror fails.
set -euo pipefail

export DEBIAN_FRONTEND=noninteractive

apt_opts=(
  -o Acquire::Retries=3
  -o Acquire::http::Timeout=20
  -o Acquire::https::Timeout=20
  -o Acquire::ForceIPv4=true
)

src_dir=$(mktemp -d)
trap 'rm -rf "$src_dir"' EXIT

for attempt in 1 2 3; do
  fallback_uri=""
  update_timeout=45
  install_timeout=90
  if [ "$attempt" -eq 2 ]; then
    fallback_uri="http://archive.ubuntu.com/ubuntu/"
    update_timeout=60
    install_timeout=120
  elif [ "$attempt" -eq 3 ]; then
    fallback_uri="http://us.archive.ubuntu.com/ubuntu/"
    update_timeout=90
    install_timeout=150
  fi

  src_args=()
  if [ -f /etc/apt/sources.list.d/ubuntu.sources ]; then
    rm -f "$src_dir"/*
    cp /etc/apt/sources.list.d/ubuntu.sources "$src_dir/ubuntu.sources"
    if [ -n "$fallback_uri" ]; then
      sed -i "/security\.ubuntu\.com/!s|^URIs:.*|URIs: ${fallback_uri}|" "$src_dir/ubuntu.sources"
    fi
    src_args=(-o Dir::Etc::sourcelist=/dev/null -o Dir::Etc::sourceparts="$src_dir")
  elif [ -f /etc/apt/sources.list ]; then
    rm -f "$src_dir"/*
    cp /etc/apt/sources.list "$src_dir/sources.list"
    if [ -n "$fallback_uri" ]; then
      sed -i "/security\.ubuntu\.com/!s|https\?://[^ ]*/ubuntu/\?|${fallback_uri}|g" "$src_dir/sources.list"
    fi
    src_args=(-o Dir::Etc::sourcelist="$src_dir/sources.list" -o Dir::Etc::sourceparts="-")
  fi

  if timeout --kill-after=10 "$update_timeout" sudo -E apt-get "${apt_opts[@]}" "${src_args[@]}" update -q &&
    timeout --kill-after=10 "$install_timeout" sudo -E apt-get "${apt_opts[@]}" "${src_args[@]}" install -y -q --no-install-recommends --fix-missing nsis; then
    makensis -VERSION
    exit 0
  fi

  echo "nsis install attempt ${attempt} failed" >&2
  sleep 3
done

echo "::error::Failed to install NSIS after three attempts" >&2
exit 1
