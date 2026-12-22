#!/bin/sh
# check-release-pin.sh <line>/vX.Y.Z — refuse a tag the line's tree does not
# carry: go.mod's major suffix (Go resolves a module by it), and flake.nix's
# version where the line has a flake (a flake sees no tag at eval time).
set -eu
cd "$(dirname "$0")/../.."
tag="${1:?usage: check-release-pin.sh <line>/vX.Y.Z}"
line="${tag%/v*}"
v="${tag#"$line"/v}"
major="${v%%.*}"
path="$(sed -nE 's/^module[[:space:]]+([^[:space:]]+).*/\1/p' "$line/go.mod")"
have="$(printf '%s\n' "$path" | sed -nE 's#^.*(/v[0-9]+)$#\1#p')"
want=""
[ "$major" -lt 2 ] || want="/v$major"
if [ "$have" != "$want" ]; then
  echo "✖ $tag over module path $path: its major suffix is ${have:-none}, this tag needs ${want:-none}" >&2
  exit 1
fi
if [ -f "$line/flake.nix" ]; then
  pin="$(sed -n 's/^[[:space:]]*version = "\([^"]*\)";.*/\1/p' "$line/flake.nix" | head -1)"
  if [ "$pin" != "$v" ]; then
    echo "✖ $line/flake.nix says $pin and the release is $v — land the release-prep change first" >&2
    exit 1
  fi
fi
echo "ok — $tag matches $path${pin:+ and flake.nix $pin}"
