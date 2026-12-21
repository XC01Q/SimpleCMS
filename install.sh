#!/usr/bin/env bash
set -euo pipefail

MODE=""
PRESET=""
for arg in "$@"; do
  case "$arg" in
    --mode=*) MODE="${arg#*=}" ;;
    --preset=*) PRESET="${arg#*=}" ;;
    -h|--help)
      cat <<'EOF'
Usage: ./install.sh [--mode=caddy|proxy|tunnel] [--preset=minimal|blog|community|full]
Bootstraps .env with a generated SIMPLECMS_SECRET and starts SimpleCMS via Docker Compose.
EOF
      exit 0
      ;;
    *)
      echo "Error: unknown argument '$arg' (use --help)" >&2
      exit 2
      ;;
  esac
done

echo "=== SimpleCMS Installer ==="

if ! command -v docker >/dev/null 2>&1; then
  echo "Error: docker is required." >&2
  exit 1
fi

if [ -z "$MODE" ] && [ -t 0 ]; then
  echo "Select deployment mode:"
  echo "  1) caddy  (Direct HTTPS via Caddy + Let's Encrypt, no Cloudflare)"
  echo "  2) proxy  (Cloudflare Proxy + Origin Lock X-Origin-Auth + Caddyfile.cloudflare)"
  echo "  3) tunnel (Cloudflare Zero Trust Tunnel, zero open ports)"
  printf "Choice [1-3, default 1]: "
  read -r choice || true
  case "$choice" in
    2|proxy) MODE="proxy" ;;
    3|tunnel) MODE="tunnel" ;;
    *) MODE="caddy" ;;
  esac
fi
MODE="${MODE:-caddy}"

if [ -z "$PRESET" ] && [ -t 0 ]; then
  echo "Select module preset:"
  echo "  1) minimal   (core, datalogs, seo)"
  echo "  2) blog      (minimal + constructs, analytics, i18n, background [static]) [default]"
  echo "  3) community (blog + accounts, rbac, moderation, comments, reactions, notifications)"
  echo "  4) full      (community + cloudflare + WebGL2 scene background)"
  printf "Choice [1-4, default 2]: "
  read -r pchoice || true
  case "$pchoice" in
    1|minimal) PRESET="minimal" ;;
    3|community) PRESET="community" ;;
    4|full) PRESET="full" ;;
    *) PRESET="blog" ;;
  esac
fi
if [ -z "$PRESET" ]; then
  if [ "$MODE" = "proxy" ] || [ "$MODE" = "tunnel" ]; then
    PRESET="full"
  else
    PRESET="blog"
  fi
fi

case "$MODE" in
  caddy|proxy|tunnel) ;;
  *)
    echo "Error: invalid --mode='$MODE' (expected caddy, proxy, or tunnel)" >&2
    exit 2
    ;;
esac

case "$PRESET" in
  minimal|blog|community|full) ;;
  *)
    echo "Error: invalid --preset='$PRESET' (expected minimal, blog, community, or full)" >&2
    exit 2
    ;;
esac

set_env() {
  local key="$1"
  local val="$2"
  local tmp
  umask 077
  tmp="$(mktemp .env.tmp.XXXXXX)"
  if ! awk -v k="$key" -v v="$val" '
    BEGIN { found = 0 }
    index($0, k "=") == 1 { print k "=" v; found = 1; next }
    { print }
    END { if (!found) print k "=" v }
  ' .env > "$tmp"; then
    rm -f "$tmp"
    return 1
  fi
  mv "$tmp" .env
  chmod 600 .env
}

if [ ! -f .env ]; then
  umask 077
  cp .env.example .env
  chmod 600 .env
  SECRET="$(openssl rand -hex 32 2>/dev/null || head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')"
  if [ -n "$SECRET" ]; then
    set_env "SIMPLECMS_SECRET" "$SECRET"
  fi
  echo "Created .env (mode 600) with generated SIMPLECMS_SECRET."
fi

set_env "SIMPLECMS_PRESET" "$PRESET"

case "$MODE" in
  proxy)
    set_env "SIMPLECMS_CF_MODE" "proxy"
    set_env "SIMPLECMS_CF_ORIGIN_LOCK" "true"
    set_env "CADDYFILE" "./Caddyfile.cloudflare"
    docker compose build simplecms
    ORIGIN_TOK="$(docker compose run --rm --no-deps -T simplecms origin-auth-token)"
    set_env "SIMPLECMS_ORIGIN_AUTH_TOKEN" "$ORIGIN_TOK"
    echo "Configured Cloudflare Proxy + X-Origin-Auth. Ensure ./certs/origin.pem and ./certs/origin.key exist!"
    docker compose --profile caddy up -d
    ;;
  tunnel)
    set_env "SIMPLECMS_CF_MODE" "tunnel"
    set_env "SIMPLECMS_CF_ORIGIN_LOCK" "true"
    echo "Configured Cloudflare Tunnel mode (zero published ports)."
    docker compose --profile tunnel up --build -d
    ;;
  *)
    docker compose --profile caddy up --build -d
    ;;
esac

cat <<'EOF'

=== First-Run OPSEC Checklist ===
[ ] 1. Move domain NS to Cloudflare BEFORE exposing origin IP (for Cloudflare modes)
[ ] 2. Configure provider firewall & DOCKER-USER (close :8080, and :80/:443 in Tunnel mode)
[ ] 3. Enable Origin Lock + verify X-Origin-Auth or Tunnel token
[ ] 4. Run ./scripts/check-origin.sh --ip=<YOUR_ORIGIN_IP> --domain=<YOUR_DOMAIN> from another host

Docs:
- docs/en/QUICKSTART.md
- docs/en/CLOUDFLARE.md
- docs/en/HIDE-ORIGIN-IP.md
EOF

if [ -t 0 ] && [ "$MODE" != "caddy" ]; then
  printf "Run scripts/check-origin.sh against 127.0.0.1 now? [y/N]: "
  read -r run_chk || true
  if [ "$run_chk" = "y" ] || [ "$run_chk" = "Y" ]; then
    ./scripts/check-origin.sh --ip=127.0.0.1 || true
  fi
fi
