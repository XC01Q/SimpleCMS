#!/usr/bin/env bash
set -euo pipefail

ERRORS=0

for required in README.md README.ru.md docs/CLOUDFLARE.md docs/HIDE-ORIGIN-IP.md .env.example internal/config/config.go; do
  if [ ! -f "$required" ]; then
    echo "MISSING FILE: $required" >&2
    ERRORS=$((ERRORS + 1))
  fi
done

# 1. Verify all relative markdown links across README*.md and docs/*.md resolve to real files
check_md_links() {
  local md_file="$1"
  local dir
  dir="$(dirname "$md_file")"
  local links
  links="$(grep -oE '\[[^]]*\]\([^)]+\)' "$md_file" | sed -E 's/.*\]\(([^)]+)\)/\1/' || true)"
  while IFS= read -r target; do
    [ -z "$target" ] && continue
    case "$target" in
      http://*|https://*|mailto:*|\#*) continue ;;
    esac
    local path_only="${target%%#*}"
    [ -z "$path_only" ] && continue
    local resolved
    if [ "$dir" = "." ]; then
      resolved="$path_only"
    else
      resolved="$dir/$path_only"
    fi
    if [ ! -e "$resolved" ]; then
      echo "BROKEN LINK in $md_file: $target (resolved: $resolved)" >&2
      ERRORS=$((ERRORS + 1))
    fi
  done <<< "$links"
}

for doc in README.md README.ru.md docs/*.md; do
  [ -f "$doc" ] && check_md_links "$doc"
done

# 2. Verify language switcher links between README.md and README.ru.md
grep -q '(README.ru.md)' README.md || { echo "README.md missing link to README.ru.md" >&2; ERRORS=$((ERRORS + 1)); }
grep -q '(README.md)' README.ru.md || { echo "README.ru.md missing link to README.md" >&2; ERRORS=$((ERRORS + 1)); }

# 3. Verify every SIMPLECMS_* env var in config.go exists in .env.example, README.md, and README.ru.md
vars="$(grep -oE '"(SIMPLECMS_[A-Z0-9_]+)"' internal/config/config.go | tr -d '"' | sort -u)"
while IFS= read -r var; do
  [ -z "$var" ] && continue
  for target in .env.example README.md README.ru.md; do
    if ! grep -q "$var" "$target"; then
      echo "ENV VAR $var from config.go is missing in $target" >&2
      ERRORS=$((ERRORS + 1))
    fi
  done
done <<< "$vars"

# Also check compose-only env vars in .env.example are documented in README.md and README.ru.md
for var in CLOUDFLARE_TUNNEL_TOKEN CADDYFILE SIMPLECMS_ORIGIN_AUTH_TOKEN SIMPLECMS_DOMAIN; do
  for target in .env.example README.md README.ru.md; do
    if ! grep -q "$var" "$target"; then
      echo "ENV VAR $var missing in $target" >&2
      ERRORS=$((ERRORS + 1))
    fi
  done
done

if [ "$ERRORS" -gt 0 ]; then
  echo "Documentation verification failed with $ERRORS error(s)." >&2
  exit 1
fi

echo "Documentation links and env var parity: OK"
