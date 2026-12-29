#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NDK_IMAGE="${BBNDK_IMAGE:-docker.io/accupara/bbndk:latest}"
DEVICE="${1:-${BB10_DEVICE:-192.168.0.100}}"
if [ "$#" -ge 2 ]; then
  echo "ERROR: Pass device password via BB10_PASSWORD env var or interactive prompt, not CLI argument." >&2
  exit 1
fi
PASSWORD="${BB10_PASSWORD:-}"
BAR="$ROOT/build/MessengerX-dev.bar"

if [ ! -f "$BAR" ]; then
  echo "Missing $BAR — run ./build.sh first." >&2
  exit 1
fi
if [ -z "$PASSWORD" ]; then
  read -r -s -p "Device password ($DEVICE): " PASSWORD
  echo
fi

BB10_PASSWORD="$PASSWORD" BB10_DEVICE="$DEVICE" podman run --rm --net=host --userns=keep-id \
  -e BB10_PASSWORD -e BB10_DEVICE -v "$ROOT:/src" -w /src "$NDK_IMAGE" \
  bash -c 'blackberry-deploy -installApp -launchApp -device "$BB10_DEVICE" -password "$BB10_PASSWORD" -package build/MessengerX-dev.bar'
