#!/usr/bin/env bash
set -uo pipefail

INTERVAL="${INTERVAL:-300}"
ROLE="${ROLE:-Unspecified}"
COLLECTOR_URL="${COLLECTOR_URL:?COLLECTOR_URL is required}"
DOGTAG_API_TOKEN="${DOGTAG_API_TOKEN:-${API_TOKEN:?DOGTAG_API_TOKEN is required}}"

# Derive a permanent ID from the lowest sorted physical NIC MAC address
HW_ID="$(for d in /sys/class/net/*/device; do
  [ -f "${d%/device}/address" ] && cat "${d%/device}/address" 2>/dev/null
done | tr -d ':' | tr '[:upper:]' '[:lower:]' | sort | head -n 1)"

NODE_ID="${NODE_ID:-${HW_ID:-$(hostname -s)}}"

echo "Starting dogtag-reporter for '$NODE_ID' (every ${INTERVAL}s) -> $COLLECTOR_URL"

while true; do
  HOST="$(hostname -s)"
  IPS="$(ip -4 -o addr show scope global | awk '$2 !~ /^(docker|br-|veth)/ {print $4}' | cut -d/ -f1 | paste -sd ', ' -)"
  UPTIME="$(uptime -p)"
  KERNEL="$(uname -r)"

  # Read host OS from mounted /host/os-release
  OS_NAME=""
  if [ -f /host/os-release ]; then
    OS_NAME="$(awk -F= '/^PRETTY_NAME=/{gsub(/"/, "", $2); print $2; exit}' /host/os-release)"
  fi

  # Query Docker containers via the mounted socket (sorted by name)
  CONTAINERS="[]"
  if [ -S /var/run/docker.sock ]; then
    CONTAINERS="$(curl -fsS --unix-socket /var/run/docker.sock "http://localhost/containers/json?all=true" 2>/dev/null \
      | jq -c '[.[] | {name: (.Names[0] | ltrimstr("/")), state: .State, status: .Status}] | sort_by(.name)' 2>/dev/null || echo '[]')"
  fi

  if jq -n \
    --arg id "$NODE_ID" \
    --arg hostname "$HOST" \
    --arg role "$ROLE" \
    --arg ips "$IPS" \
    --arg os "$OS_NAME" \
    --arg uptime "$UPTIME" \
    --arg kernel "$KERNEL" \
    --argjson containers "$CONTAINERS" \
    '{id: $id, hostname: $hostname, role: $role, ips: $ips, os: $os, uptime: $uptime, kernel: $kernel, containers: $containers}' \
    | curl -fsS --max-time 10 -X POST "$COLLECTOR_URL" \
        -H "Content-Type: application/json" \
        -H "Authorization: Bearer $DOGTAG_API_TOKEN" \
        --data-binary @-; then
    echo "$(date '+%Y-%m-%d %H:%M:%S') - Reported OK ($HOST / $IPS)"
  else
    echo "$(date '+%Y-%m-%d %H:%M:%S') - Report failed, retrying in ${INTERVAL}s" >&2
  fi

  sleep "$INTERVAL"
done