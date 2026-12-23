#!/usr/bin/env bash
# Start the dispatcher from this repo against a target checkout.
# PROFILE is optional. Settings live in the profile, the target `.fedor/`
# overlay, or skill defaults. The target repo is not modified.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PROFILE="${PROFILE:-}"
REPO="${REPO:-${FEDOR_REPO_ROOT:-}}"
CMD="${1:-status}"

if [[ -z "$REPO" ]]; then
  echo "Set REPO or FEDOR_REPO_ROOT to the target checkout." >&2
  echo "Example: REPO=/path/to/app PROFILE=example $0 install" >&2
  exit 1
fi

export FEDOR_REPO_ROOT="$REPO"
if [[ -n "$PROFILE" ]]; then
  PROFILE_DIR="$ROOT/templates/examples/$PROFILE"
  if [[ ! -d "$PROFILE_DIR" ]]; then
    echo "No profile directory: $PROFILE_DIR" >&2
    exit 1
  fi
  export FEDOR_CONFIG_DIR="$PROFILE_DIR"
fi

case "$CMD" in
  install)
    exec node "$ROOT/packages/dispatch/cli.js" daemon install
    ;;
  uninstall)
    exec node "$ROOT/packages/dispatch/cli.js" daemon uninstall
    ;;
  status)
    exec node "$ROOT/packages/dispatch/cli.js" status
    ;;
  daemon-status)
    exec node "$ROOT/packages/dispatch/cli.js" daemon status
    ;;
  foreground|run)
    exec node "$ROOT/packages/dispatch/cli.js" daemon run
    ;;
  *)
    echo "Usage: [PROFILE=example] REPO=/path/to/checkout $0 install|uninstall|status|daemon-status|foreground" >&2
    exit 1
    ;;
esac
