#!/usr/bin/env bash
# push-cask.sh <tag> — copy the cask a published release carries into the tap.
# Reads the release, not a run's artifact, so any run can finish the job.
set -euo pipefail
tag="${1:?usage: push-cask.sh <line>/vX.Y.Z}"
want="${tag##*/v}"
work="$(mktemp -d)"
gh release download "$tag" --repo "$GITHUB_REPOSITORY" --pattern '*.rb' --dir "$work/cask"
cask="$(basename "$work"/cask/*.rb)"

umask 077
printf '%s\n' "${TAP_KEY:?the tap deploy key is empty}" > "$work/key"
export GIT_SSH_COMMAND="ssh -i $work/key -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -F /dev/null"
umask 022

# Two lines can release at the same moment, and the second push is then not a
# fast-forward: start over from the tap's new tip.
for attempt in 1 2 3 4 5; do
  tap="$work/tap$attempt"
  git clone --quiet --depth 1 git@github.com:akira-toriyama/homebrew-cli-tui-monorepo-trial-3.git "$tap"
  mkdir -p "$tap/Casks"
  if [ -f "$tap/Casks/$cask" ]; then
    have="$(sed -nE 's/^[[:space:]]*version "([^"]+)".*/\1/p' "$tap/Casks/$cask" | head -n 1)"
    if [ "$have" != "$want" ] && [ "$(printf '%s\n%s\n' "$have" "$want" | sort -V | tail -n 1)" != "$want" ]; then
      echo "::error::the tap carries $cask $have, newer than $tag; not moving it back"
      exit 1
    fi
  fi
  cp "$work/cask/$cask" "$tap/Casks/$cask"
  git -C "$tap" add "Casks/$cask"
  if git -C "$tap" diff --cached --quiet; then
    echo "the tap already carries $cask $want"
    exit 0
  fi
  git -C "$tap" -c user.name="github-actions[bot]" -c user.email="41898282+github-actions[bot]@users.noreply.github.com" \
    commit --quiet -m ":package:(tap)= bump ${cask%.rb} to $tag"
  if git -C "$tap" push --quiet origin HEAD; then
    echo "pushed $cask $want (attempt $attempt)"
    exit 0
  fi
  echo "::warning::the tap moved under attempt $attempt; retrying"
done
echo "::error::could not push $cask after 5 attempts; re-run this job"
exit 1
