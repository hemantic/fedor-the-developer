#!/usr/bin/env bash
# Start the dispatcher from this repo against a target checkout.
# Profile defaults to Zetique. The profile lives here; the target repo is not modified.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PROFILE="${PROFILE:-zetique}"
REPO="${REPO:-${FEDOR_REPO_ROOT:-}}"
CMD="${1:-status}"

# Machine-wide overview: no REPO / profile required.
if [[ "$CMD" == "fleet" || "$CMD" == "dashboard" ]]; then
  shift || true
  exec node "$ROOT/packages/dispatch/cli.js" "$CMD" "$@"
fi

if [[ -z "$REPO" ]]; then
  echo "Set REPO or FEDOR_REPO_ROOT to the target checkout." >&2
  echo "Example: REPO=/path/to/zetique-crm $0 install" >&2
  exit 1
fi

PROFILE_DIR="$ROOT/templates/examples/$PROFILE"
if [[ ! -d "$PROFILE_DIR" ]]; then
  echo "No profile directory: $PROFILE_DIR" >&2
  exit 1
fi

export FEDOR_REPO_ROOT="$REPO"
export FEDOR_CONFIG_DIR="$PROFILE_DIR"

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
    echo "Usage: PROFILE=zetique REPO=/path/to/checkout $0 install|uninstall|status|daemon-status|foreground" >&2
    echo "       $0 fleet [label-or-path] [--json] [--queue]" >&2
    echo "       $0 dashboard [--port N] [--host ADDR]" >&2
    exit 1
    ;;
esac
