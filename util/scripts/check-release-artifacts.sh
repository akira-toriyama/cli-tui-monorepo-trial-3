#!/bin/sh
# check-release-artifacts.sh <line> — assert that what GoReleaser put in
# <line>/dist is what the release workflow attests and uploads. Runs on every
# pull request over a snapshot and again in the release, over the same paths.
# Writes project= and version= to GITHUB_OUTPUT, so no workflow restates either.
set -eu
cd "$(dirname "$0")/../.."
line="${1:?usage: check-release-artifacts.sh <line>}"
cfg="$line/.goreleaser.yaml"
dist="$line/dist"
[ -f "$cfg" ] || { echo "✖ $line has no .goreleaser.yaml" >&2; exit 1; }
[ -d "$dist" ] || { echo "✖ no such directory: $dist (run goreleaser first)" >&2; exit 1; }

list() { sed -n "s/^[[:space:]]*$1:[[:space:]]*\[\(.*\)\].*/\1/p" "$cfg" | head -1 | tr ',' ' '; }
proj="$(sed -n 's/^project_name:[[:space:]]*//p' "$cfg")"
goos="$(list goos)"
goarch="$(list goarch)"
[ -n "$proj" ] && [ -n "$goos" ] && [ -n "$goarch" ] || { echo "✖ could not read project_name/goos/goarch from $cfg" >&2; exit 1; }

# The version as the FILENAMES carry it, so the paths below are concrete.
f=""
for candidate in "$dist/${proj}"_*_*_*.tar.gz; do
  [ -f "$candidate" ] && { f="$candidate"; break; }
done
[ -n "$f" ] || { echo "✖ no ${proj}_<version>_<os>_<arch>.tar.gz in $dist" >&2; exit 1; }
v="${f#"$dist/${proj}"_}"
v="${v%_*_*.tar.gz}"

fail=0
note() { echo "✖ $*" >&2; fail=1; }

expected=""
for os in $goos; do for arch in $goarch; do expected="$expected ${os}_${arch}"; done; done
actual=""
for a in "$dist/${proj}_${v}"_*_*.tar.gz; do
  p="${a#"$dist/${proj}_${v}"_}"
  actual="$actual ${p%.tar.gz}"
done
for platform in $actual; do
  case " $expected " in *" $platform "*) : ;; *) note "$dist carries $platform, which $cfg does not configure" ;; esac
done

sums="$dist/checksums.txt"
[ -f "$sums" ] || note "no $sums"
for platform in $expected; do
  archive="${proj}_${v}_${platform}.tar.gz"
  sbom="${archive}.spdx.sbom.json"
  [ -f "$dist/$archive" ] || note "missing $dist/$archive"
  # sbom-path is NOT glob-expanded by actions/attest: the exact file must exist.
  if [ ! -f "$dist/$sbom" ]; then
    note "missing $dist/$sbom"
  elif ! grep -q '"spdxVersion"[: ]*"SPDX-2.3"' "$dist/$sbom"; then
    note "$sbom is not SPDX-2.3 — the attestation's predicateType would change"
  fi
  # One attest step per platform, in the build action, for every line.
  grep -q "_${platform}.tar.gz.spdx.sbom.json\$" .github/actions/attest-line/action.yml || note "attest-line has no SBOM step for $platform"
  n="$(awk -v f="$archive" '$2 == f' "$sums" 2>/dev/null | wc -l | tr -d ' ')"
  [ "$n" = "1" ] || note "checksums.txt names $archive on $n line(s), want 1"
done

# The cask names the public URL of every archive, and the tap is pushed from it.
cask="$dist/homebrew/Casks/${proj}.rb"
if [ -f "$cask" ]; then
  n="$(grep -c "/releases/download/$line/v#{version}/" "$cask" || true)"
  want="$(echo "$expected" | wc -w | tr -d ' ')"
  [ "$n" = "$want" ] || note "$cask has $n url(s) under $line/v#{version}, want $want"
  for platform in $expected; do
    sum="$(awk -v f="${proj}_${v}_${platform}.tar.gz" '$2 == f { print $1 }' "$sums")"
    grep -q "sha256 \"$sum\"" "$cask" || note "$cask lacks the sha256 of $platform"
  done
else
  note "no $cask"
fi

# -X no-ops on an unknown symbol path, so only running the binary shows the stamp.
os="$(uname | tr '[:upper:]' '[:lower:]')"
case "$(uname -m)" in x86_64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; *) arch="" ;; esac
native="$dist/${proj}_${v}_${os}_${arch}.tar.gz"
if [ -f "$native" ]; then
  tmp="$(mktemp -d "${TMPDIR:-/tmp}/check-artifacts.XXXXXX")"
  tar -xzf "$native" -C "$tmp" "$proj"
  got="$("$tmp/$proj" --version 2>/dev/null || true)"
  case "$got" in *"$v"*) : ;; *) note "the native binary reports ${got:-<nothing>}, not $v" ;; esac
  rm -rf "$tmp"
fi

[ "$fail" -eq 0 ] || exit 1
if [ -n "${GITHUB_OUTPUT:-}" ]; then
  { echo "project=$proj"; echo "version=$v"; } >> "$GITHUB_OUTPUT"
fi
echo "ok — $line: $proj $v,$expected"
