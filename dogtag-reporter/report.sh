#!/usr/bin/env bash
set -uo pipefail

INTERVAL="${INTERVAL:-300}"
NODE_ID="${NODE_ID:-$(hostname -s)}"
ROLE="${ROLE:-Unspecified}"
DOGTAG_COLLECTOR_URL="${DOGTAG_COLLECTOR_URL:?DOGTAG_COLLECTOR_URL is required}"
DOGTAG_API_TOKEN="${DOGTAG_API_TOKEN:?DOGTAG_API_TOKEN is required}"

echo "Starting dogtag-reporter for '$NODE_ID' (every ${INTERVAL}s) -> $DOGTAG_COLLECTOR_URL"

while true; do
  IPS="$(ip -4 -o addr show scope global | awk '$2 !~ /^(docker|br-|veth)/ {print $4}' | cut -d/ -f1 | paste -sd ', ' -)"
  UPTIME="$(uptime -p)"
  KERNEL="$(uname -r)"

  if jq -n \
    --arg id "$NODE_ID" \
    --arg role "$ROLE" \
    --arg ips "$IPS" \
    --arg uptime "$UPTIME" \
    --arg kernel "$KERNEL" \
    '{id: $id, role: $role, ips: $ips, uptime: $uptime, kernel: $kernel}' \
    | curl -fsS --max-time 10 -X POST "$DOGTAG_COLLECTOR_URL" \
        -H "Content-Type: application/json" \
        -H "Authorization: Bearer $DOGTAG_API_TOKEN" \
        --data-binary @-; then
    echo "$(date '+%Y-%m-%d %H:%M:%S') - Reported OK ($IPS)"
  else
    echo "$(date '+%Y-%m-%d %H:%M:%S') - Report failed, retrying in ${INTERVAL}s" >&2
  fi

  sleep "$INTERVAL"
done