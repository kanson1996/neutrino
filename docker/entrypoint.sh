#!/bin/sh
# First start initializes /data/config/hub.json from environment variables;
# later starts reuse it. The hub runs as PID 1 so SIGTERM reaches it directly.
set -eu
umask 077

LISTEN="${NEUTRINO_LISTEN:-0.0.0.0:8787}"
PUBLIC_URL="${NEUTRINO_PUBLIC_URL:-}"
ADMIN_PASSWORD="${NEUTRINO_ADMIN_PASSWORD:-}"
CONFIG_DIR="${NEUTRINO_CONFIG_DIR:-/data/config}"
DATA_DIR="${NEUTRINO_DATA_DIR:-/data}"
CONFIG_FILE="$CONFIG_DIR/hub.json"

mkdir -p "$CONFIG_DIR" "$DATA_DIR"

if [ ! -f "$CONFIG_FILE" ]; then
  if [ -z "$ADMIN_PASSWORD" ]; then
    echo "neutrino: NEUTRINO_ADMIN_PASSWORD is required on the first start (at least 8 characters)." >&2
    exit 1
  fi
  if [ "${#ADMIN_PASSWORD}" -lt 8 ]; then
    echo "neutrino: NEUTRINO_ADMIN_PASSWORD must be at least 8 characters." >&2
    exit 1
  fi
  if [ -z "$PUBLIC_URL" ]; then
    # Auto-deriving from 0.0.0.0 would produce 127.0.0.1, which phones cannot
    # reach. Keep the serve step alive but make the misconfiguration obvious.
    PUBLIC_URL="http://127.0.0.1:8787"
    echo "neutrino: NEUTRINO_PUBLIC_URL is not set; falling back to $PUBLIC_URL." >&2
    echo "neutrino: set it to the URL browsers and nodes use to reach this hub." >&2
  fi
  echo "neutrino: initializing hub config at $CONFIG_FILE"
  # `hub init` prints the admin password on stdout; never let that reach the
  # container logs. Errors still go to stderr.
  neu hub init --config "$CONFIG_FILE" --listen "$LISTEN" --public-url "$PUBLIC_URL" \
    --data-dir "$DATA_DIR" --password "$ADMIN_PASSWORD" >/dev/null
  echo "neutrino: hub initialized; the admin password came from NEUTRINO_ADMIN_PASSWORD."
else
  echo "neutrino: using existing config at $CONFIG_FILE"
fi

exec neu hub serve --config "$CONFIG_FILE"
