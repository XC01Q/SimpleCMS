#!/bin/sh
set -eu

ORIGIN_IP=""
DOMAIN=""
LEAKS=0

for arg in "$@"; do
  case "$arg" in
    --ip=*) ORIGIN_IP="${arg#*=}" ;;
    --domain=*) DOMAIN="${arg#*=}" ;;
    -h|--help)
      cat <<'EOF'
Usage: ./scripts/check-origin.sh --ip=203.0.113.10 [--domain=example.com]
Checks direct origin ports (80, 443, 8080), spoofed CF-* / X-Origin-Auth headers, and DNS leaks.
Run from a remote machine outside your origin firewall for accurate verification.
EOF
      exit 0
      ;;
  esac
done

if [ -z "$ORIGIN_IP" ]; then
  echo "Error: --ip=<ORIGIN_IP> is required (example: --ip=203.0.113.10)" >&2
  exit 2
fi

if ! command -v curl >/dev/null 2>&1; then
  echo "Error: curl is required." >&2
  exit 2
fi

probe_url() {
  _probe_label="$1"
  _probe_url="$2"
  shift 2
  _probe_code="$(curl -sk --connect-timeout 3 --max-time 5 -o /dev/null -w '%{http_code}' "$@" "$_probe_url" || echo "000")"
  if [ "$_probe_code" = "200" ] || [ "$_probe_code" = "301" ] || [ "$_probe_code" = "302" ]; then
    echo "[LEAK] $_probe_label -> HTTP $_probe_code ($_probe_url)"
    LEAKS=$((LEAKS + 1))
  else
    echo "[OK]   $_probe_label -> blocked/closed (HTTP $_probe_code)"
  fi
}

echo "=== SimpleCMS Origin Exposure Audit ($ORIGIN_IP) ==="
probe_url "Direct HTTP :8080" "http://${ORIGIN_IP}:8080/"
probe_url "Direct Health :8080" "http://${ORIGIN_IP}:8080/api/health"
probe_url "Direct HTTP :80" "http://${ORIGIN_IP}:80/"
probe_url "Direct HTTPS :443" "https://${ORIGIN_IP}:443/"

HOST_HDR="${DOMAIN:-example.com}"
probe_url "Spoofed CF-Ray + X-Origin-Auth on :443" "https://${ORIGIN_IP}:443/" \
  -H "Host: ${HOST_HDR}" \
  -H "CF-Ray: 89abcdef-FRA" \
  -H "CF-Connecting-IP: 203.0.113.99" \
  -H "X-Origin-Auth: spoofed-token"

probe_url "Spoofed CF-Ray on :8080" "http://${ORIGIN_IP}:8080/" \
  -H "Host: ${HOST_HDR}" \
  -H "CF-Ray: 89abcdef-FRA" \
  -H "CF-Connecting-IP: 203.0.113.99"

if [ -n "$DOMAIN" ] && command -v dig >/dev/null 2>&1; then
  for rtype in A AAAA MX TXT; do
    vals="$(dig +short "$rtype" "$DOMAIN" | tr '\n' ' ')"
    if printf '%s' "$vals" | grep -Fq "$ORIGIN_IP"; then
      echo "[LEAK] DNS $rtype for $DOMAIN contains origin IP ($vals)"
      LEAKS=$((LEAKS + 1))
    else
      echo "[OK]   DNS $rtype for $DOMAIN: ${vals:-<none>}"
    fi
  done
fi

if [ "$LEAKS" -gt 0 ]; then
  echo "RESULT: FAILED ($LEAKS leak(s) detected)"
  exit 1
fi

echo "RESULT: OK (no direct origin leaks detected)"
