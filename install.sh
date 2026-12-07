#!/usr/bin/env bash
set -euo pipefail

echo "=== SimpleCMS Installer ==="

if ! command -v docker >/dev/null 2>&1; then
  echo "Error: docker is required." >&2
  exit 1
fi

if [ ! -f .env ]; then
  cp .env.example .env
  SECRET=$(openssl rand -hex 32 2>/dev/null || head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')
  if [ -n "$SECRET" ]; then
    sed -i.bak "s/^SIMPLECMS_SECRET=.*/SIMPLECMS_SECRET=${SECRET}/" .env && rm -f .env.bak
  fi
  echo "Created .env with generated SIMPLECMS_SECRET."
fi

echo "Building and starting SimpleCMS..."
docker compose up --build -d

echo "Done. Visit your configured SIMPLECMS_DOMAIN (or http://localhost) to complete /setup."
echo "If using Cloudflare Tunnel, set CLOUDFLARE_TUNNEL_TOKEN in .env and run:"
echo "  docker compose --profile tunnel up -d"
