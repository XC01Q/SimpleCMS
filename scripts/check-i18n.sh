#!/usr/bin/env bash
set -euo pipefail

fail=0

# 1. Fail on any hardcoded Cyrillic text inside HTML templates outside Go template {{...}} expressions.
while IFS= read -r -d '' tmpl; do
  if perl -CSDA -0777 -e '
    my $f = shift @ARGV;
    open my $fh, "<:encoding(UTF-8)", $f or die $!;
    local $/;
    my $c = <$fh>;
    $c =~ s/<!--.*?-->//gs;
    $c =~ s/\{\{.*?\}\}//gs;
    my $bad = 0;
    my $n = 0;
    for my $line (split /\n/, $c) {
      $n++;
      if ($line =~ /\p{Cyrillic}/) {
        print STDERR "$f:$n: hardcoded Cyrillic outside T/Tn: $line\n";
        $bad = 1;
      }
    }
    exit $bad;
  ' "$tmpl"; then
    :
  else
    fail=1
  fi
done < <(find web/templates -type f -name '*.html' -print0)

# 2. Check all 7 locale JSON files exist and match en.json keys identically.
locales=(en ru fr es de uk ja)
base_keys=""
for lang in "${locales[@]}"; do
  f="web/locales/${lang}.json"
  if [ ! -f "$f" ]; then
    echo "I18N ERROR: missing locale file $f" >&2
    fail=1
    continue
  fi
  keys="$(grep -oE '^[[:space:]]*"[^"]+"[[:space:]]*:' "$f" | sed -E 's/^[[:space:]]*"([^"]+)".*/\1/' | sort -u)"
  if [ -z "$base_keys" ]; then
    base_keys="$keys"
  else
    diff_out="$(diff -u <(printf '%s\n' "$base_keys") <(printf '%s\n' "$keys") || true)"
    if [ -n "$diff_out" ]; then
      echo "I18N ERROR: key mismatch in $f vs web/locales/en.json:" >&2
      printf '%s\n' "$diff_out" >&2
      fail=1
    fi
  fi
done

if [ "$fail" -ne 0 ]; then
  exit 1
fi

echo "i18n template and 7-locale parity check: OK"
