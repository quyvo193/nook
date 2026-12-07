#!/usr/bin/env bash
# Merges upstream Orbit into the current branch as one merge commit. The rename to Nook is reversed for the merge
# and applied again after it (scripts/nook-rebrand.sh), so only real changes of both sides can conflict.
#
#   scripts/nook-merge-upstream.sh              # fetches and merges upstream/main
#   scripts/nook-merge-upstream.sh v0.6.0       # merges a tag or another ref
#   scripts/nook-merge-upstream.sh --continue   # after you resolved conflicts and ran `git add`
#   scripts/nook-merge-upstream.sh --abort      # back to the commit before the merge
#
# It does not push, and it does not run the tests: run them before you push.
set -euo pipefail
cd "$(dirname "$0")/.."

state="$(git rev-parse --git-dir)/nook-merge-upstream"

finish() {
  local start ref theirs tree commit
  start=$(sed -n 1p "$state")
  ref=$(sed -n 2p "$state")
  theirs=$(sed -n 3p "$state")
  if git diff --name-only --diff-filter=U | grep -q .; then
    echo "These files still have conflicts. Resolve them, run \`git add\`, then $0 --continue" >&2
    git diff --name-only --diff-filter=U >&2
    exit 1
  fi
  scripts/nook-rebrand.sh
  git add -A
  tree=$(git write-tree)
  commit=$(git commit-tree "$tree" -p "$start" -p "$theirs" -m "Merge upstream Orbit ($ref)

Merged with the rename reversed (scripts/nook-rebrand.sh --reverse), then renamed again.")
  git reset -q --hard "$commit"
  rm -f "$state"
  echo "Merged $ref as $(git rev-parse --short HEAD). Run the tests, then push."
}

case "${1:-}" in
  --continue)
    [ -f "$state" ] || { echo "No upstream merge is in progress." >&2; exit 1; }
    finish
    exit
    ;;
  --abort)
    [ -f "$state" ] || { echo "No upstream merge is in progress." >&2; exit 1; }
    git merge --abort 2> /dev/null || true
    git reset -q --hard "$(sed -n 1p "$state")"
    rm -f "$state"
    echo "Back at $(git rev-parse --short HEAD)."
    exit
    ;;
esac

[ ! -f "$state" ] || { echo "An upstream merge is in progress: use --continue or --abort." >&2; exit 1; }
[ -z "$(git status --porcelain)" ] || { echo "Commit or stash your changes first." >&2; exit 1; }

ref=${1:-upstream/main}
[ $# -gt 0 ] || git fetch --quiet --tags upstream
theirs=$(git rev-parse --verify --quiet "$ref^{commit}") || { echo "Unknown ref: $ref" >&2; exit 1; }
start=$(git rev-parse HEAD)
if git merge-base --is-ancestor "$theirs" "$start"; then
  echo "Already up to date with $ref."
  exit
fi
printf '%s\n%s\n%s\n' "$start" "$ref" "$theirs" > "$state"

scripts/nook-rebrand.sh --reverse
git diff --quiet || git commit -qam "temp: reverse the rename to merge upstream"
if ! git merge --no-commit --no-ff "$theirs"; then
  echo >&2
  echo "Resolve the conflicts (the files say Orbit for now), run \`git add\`, then $0 --continue" >&2
  exit 1
fi
finish
