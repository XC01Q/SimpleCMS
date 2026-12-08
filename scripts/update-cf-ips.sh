#!/usr/bin/env bash
set -euo pipefail

OUT_FILE="${1:-deploy/cloudflare-ips.caddy}"
TMP_FILE="$(mktemp)"
trap 'rm -f "$TMP_FILE"' EXIT

if ! command -v curl >/dev/null 2>&1; then
  echo "Error: curl is required." >&2
  exit 1
fi

V4_LIST="$(curl -fsSL --max-time 10 https://www.cloudflare.com/ips-v4 | tr -d '\r' | grep -E '^[0-9.]+/[0-9]+$' || true)"
V6_LIST="$(curl -fsSL --max-time 10 https://www.cloudflare.com/ips-v6 | tr -d '\r' | grep -E '^[0-9a-fA-F:]+/[0-9]+$' || true)"

if [ -z "$V4_LIST" ] || [ -z "$V6_LIST" ]; then
  echo "Error: failed to fetch valid Cloudflare IPv4/IPv6 CIDR lists." >&2
  exit 1
fi

CIDRS="$(printf '%s\n%s\n' "$V4_LIST" "$V6_LIST" | paste -sd' ' -)"

mkdir -p "$(dirname "$OUT_FILE")"
{
  printf '# Official Cloudflare IPv4 and IPv6 edge ranges\n'
  printf '# Updated UTC: %s\n' "$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
  printf '(cloudflare_ips) {\n'
  printf '\tremote_ip %s\n' "$CIDRS"
  printf '}\n'
} > "$TMP_FILE"

mv "$TMP_FILE" "$OUT_FILE"
echo "Updated $OUT_FILE"

if command -v docker >/dev/null 2>&1 && docker ps --format '{{.Names}}' 2>/dev/null | grep -qx 'simplecms-caddy'; then
  docker exec simplecms-caddy caddy reload --config /etc/caddy/Caddyfile
  echo "Reloaded simplecms-caddy"
fi
