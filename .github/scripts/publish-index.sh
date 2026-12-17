#!/usr/bin/env bash
# publish-index.sh copies a release's Silo repository index to repository.json
# on the main branch, so Silo can read it at a fixed raw address:
#   https://raw.githubusercontent.com/<owner>/<repo>/main/repository.json
# The release keeps its own copy (releases/latest/download/repository.json)
# as well. An index never replaces a newer release's index on main.
#
# Usage: publish-index.sh <repository.json> <tag> <owner/repo>
set -euo pipefail
index=$1 tag=$2 repo=$3
dir=$(mktemp -d)
trap 'git worktree remove --force "$dir" >/dev/null 2>&1 || true' EXIT

# newer_than A B: whether version tag A sorts after B (sort -V, no "v").
newer_than() {
  [[ "$1" != "$2" && "$(printf '%s\n%s\n' "${1#v}" "${2#v}" | sort -V | tail -n 1)" == "${1#v}" ]]
}

# main may move while the release runs: start from its newest commit, and
# try again if a push gets in first.
for try in 1 2 3; do
  git fetch --depth=1 origin refs/heads/main
  git worktree remove --force "$dir" >/dev/null 2>&1 || true
  git worktree add --detach "$dir" FETCH_HEAD
  current=""
  if [[ -f "$dir/repository.json" ]]; then
    current=$(jq -r '.plugins[0].tag // empty' "$dir/repository.json" 2>/dev/null || true)
  fi
  if [[ -n "$current" ]] && newer_than "$current" "$tag"; then
    echo "repository.json on main is already $current, newer than $tag; leaving it"
    exit 0
  fi
  cp "$index" "$dir/repository.json"
  git -C "$dir" add repository.json
  if git -C "$dir" diff --cached --quiet; then
    echo "repository.json on main is already up to date"
    exit 0
  fi
  git -C "$dir" -c user.name="github-actions[bot]" -c user.email="41898282+github-actions[bot]@users.noreply.github.com" \
    commit --quiet -m "Silo repository index for $tag"
  if git -C "$dir" push origin HEAD:refs/heads/main; then
    echo "repository.json on main is now $tag: https://raw.githubusercontent.com/$repo/main/repository.json"
    exit 0
  fi
  echo "main moved; trying again ($try)"
  sleep 5
done
echo "could not update repository.json on main" >&2
exit 1
