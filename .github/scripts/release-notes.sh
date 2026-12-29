#!/usr/bin/env bash
# Prints what a release's page says: the version's part of CHANGELOG.md, a link
# to all of its commits, and how to install it.
#
#   release-notes.sh <version> <owner/repo>
#
# Fails when CHANGELOG.md has no part for that version.
set -euo pipefail

version="${1:?usage: release-notes.sh <version> <owner/repo>}"
repo="${2:?usage: release-notes.sh <version> <owner/repo>}"
cd "$(dirname "$0")/../.."

# From the version's heading, "## 0.9.40 (27 December 2026)", to the next one.
notes=$(awk -v version="$version" '/^## / { on = ($2 == version); next } on' CHANGELOG.md | sed '/./,$!d')
if [[ -z "$notes" ]]; then
  echo "CHANGELOG.md has no part for $version" >&2
  exit 1
fi

# The version below it in CHANGELOG.md is the one before; the first has none.
before=$(awk -v version="$version" '/^## [0-9]/ { if (found) { print $2; exit } found = ($2 == version) }' CHANGELOG.md)
if [[ -n "$before" ]]; then
  all="compare/v$before...v$version"
else
  all="commits/v$version"
fi

cat <<EOF
$notes

**Every change:** https://github.com/$repo/$all

### Install or update

- **Website:** \`docker pull ghcr.io/$(tr '[:upper:]' '[:lower:]' <<<"$repo"):$version\`
- **Silo plug-in:** in Silo, **Admin › Plugins › Repositories › Add repository**, with the address \`https://raw.githubusercontent.com/$repo/main/repository.json\`
EOF
