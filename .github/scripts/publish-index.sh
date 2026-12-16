#!/usr/bin/env bash
# publish-index.sh copies a release's Silo repository index to the "silo"
# branch, so Silo can also read it at a fixed raw address:
#   https://raw.githubusercontent.com/<owner>/<repo>/silo/repository.json
# The branch holds only that file and a README; the release keeps its own
# copy (releases/latest/download/repository.json) as well.
#
# Usage: publish-index.sh <repository.json> <tag> <owner/repo>
set -euo pipefail
index=$1 tag=$2 repo=$3
dir=$(mktemp -d)
trap 'git worktree remove --force "$dir" >/dev/null 2>&1 || true' EXIT

if git fetch --depth=1 origin refs/heads/silo 2>/dev/null; then
  git worktree add --detach "$dir" FETCH_HEAD
else
  # First release with this script: start the branch with no history.
  git worktree add --detach "$dir"
  git -C "$dir" checkout --quiet --orphan silo
  git -C "$dir" rm -rf --quiet .
fi

cp "$index" "$dir/repository.json"
cat > "$dir/README.md" <<README
# BadgARR plug-in repository for Silo

This branch only holds the Silo plug-in repository index of the latest BadgARR
release ($tag). The release workflow updates it; do not edit it by hand.

In Silo: **Admin › Plugins › Repositories › Add repository**, URL

\`\`\`
https://raw.githubusercontent.com/$repo/silo/repository.json
\`\`\`

The code is on the [main branch](https://github.com/$repo).
README

git -C "$dir" add repository.json README.md
if git -C "$dir" diff --cached --quiet; then
  echo "repository.json is already up to date"
  exit 0
fi
git -C "$dir" -c user.name="github-actions[bot]" -c user.email="41898282+github-actions[bot]@users.noreply.github.com" \
  commit --quiet -m "Silo repository index for $tag"
git -C "$dir" push origin HEAD:refs/heads/silo
