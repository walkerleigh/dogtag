#!/usr/bin/env bash
set -euo pipefail

OPTIONS="/data/options.json"
export ROLE="$(jq -r '.role // "Home Assistant"' "$OPTIONS")"
export COLLECTOR_URL="$(jq -r '.collector_url // ""' "$OPTIONS")"
export DOGTAG_API_TOKEN="$(jq -r '.dogtag_api_token // ""' "$OPTIONS")"
export INTERVAL="$(jq -r '.interval // 300' "$OPTIONS")"

CUSTOM_ID="$(jq -r '.node_id // ""' "$OPTIONS")"
if [ -n "$CUSTOM_ID" ]; then
  export NODE_ID="$CUSTOM_ID"
fi

exec /usr/local/bin/report.sh