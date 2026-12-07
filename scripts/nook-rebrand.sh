#!/usr/bin/env bash
# Writes the product name of this fork (Nook) over the upstream name (Orbit) in the text that people read: the web
# and mobile apps, the server's messages and emails, the API descriptions. Run it again after a merge from upstream:
# it only changes what still says "Orbit".
#
#   scripts/nook-rebrand.sh             # Orbit -> Nook
#   scripts/nook-rebrand.sh --reverse   # Nook -> Orbit, to merge upstream without a conflict in each renamed line
#   scripts/nook-rebrand.sh --check     # lists the files that still need the rename; exit 1 if there are any
#
# Only the word "Orbit" changes. Everything a deployment or a client depends on keeps its name: ORBIT_* settings,
# the `orbit` binary and Go module, `orbit:*` browser storage keys, cookies, the `orb_` token prefix, the
# `X-Orbit-*` and `Orbit-*/1.0` HTTP names, `orbit.test`, and links to orbit.dev.
set -euo pipefail
cd "$(dirname "$0")/.."

mode=forward
case "${1:-}" in
  "") ;;
  --reverse) mode=reverse ;;
  --check) mode=check ;;
  *) echo "usage: $0 [--reverse|--check]" >&2; exit 2 ;;
esac

# What is renamed. Not in the list: migrations (their text is fixed once released), vendored code, developer
# tools, documentation, release notes and marketing. Nor the fixtures that tests compare byte for byte (mail, the
# Cloudflare worker script that one of them holds, formula cases), and the donation card, which asks for upstream.
files() {
  git ls-files -z -- \
    'apps/web/src' 'apps/web/e2e' 'apps/web/index.html' 'apps/web/public/manifest.webmanifest' 'apps/web/public/sw.js' \
    'apps/mobile/src' 'apps/mobile/app.json' \
    'packages' \
    'server/cmd' 'server/internal' \
    ':!server/internal/mail/testdata' ':!server/internal/mail/inbound/cloudflare.go' \
    ':!server/internal/databases/testdata' \
    ':!apps/web/src/app/shell/DonationReminder.tsx' ':!apps/web/src/app/shell/DonationReminder.test.ts' \
    ':!*.png' ':!*.jpg' ':!*.gif' ':!*.webp' ':!*.woff2' ':!*.sql' ':!*.txt'
}

# "Orbit" as a word, but not in an HTTP header or user agent (X-Orbit-Signature, Orbit-Webhooks/1.0), nor in an
# email address or host name (Me@Orbit.test, MX.Orbit.Test). A string escape before it (\nOrbit) is no letter.
# "Nook or Orbit" names both products on purpose (the import from another server): both directions keep it.
forward='s/(?:(?<![\w@.])(?<!X-)|(?<=\\[nrt]))(?<!Nook or )Orbit(?![\w]|-[A-Z]|\.[A-Za-z])/Nook/g'
reverse='s/(?:(?<![\w@.])|(?<=\\[nrt]))Nook(?![\w]|\.[A-Za-z]| or Orbit)/Orbit/g'
needs='(?:(?<![\w@.])(?<!X-)|(?<=\\[nrt]))(?<!Nook or )Orbit(?![\w]|-[A-Z]|\.[A-Za-z])'

case "$mode" in
  forward) files | xargs -0 perl -pi -e "$forward" ;;
  reverse) files | xargs -0 perl -pi -e "$reverse" ;;
  check)
    left=$(files | xargs -0 perl -ne "if (/$needs/) { print \"\$ARGV\n\"; close ARGV }" | sort -u)
    if [ -n "$left" ]; then
      echo "$left"
      echo "These files still say Orbit. Run scripts/nook-rebrand.sh." >&2
      exit 1
    fi
    ;;
esac
