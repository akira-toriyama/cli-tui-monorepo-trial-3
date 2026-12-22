#!/bin/sh
# check-release-invariants.sh — pin the release-config invariants that YAML/shell
# cannot express, so a one-token regression can't ship SILENTLY (green CI, broken
# tag). util/scripts/check-release-artifacts.sh asserts the release ARTIFACT SHAPE;
# this guards the release CONFIG/BEHAVIOR. Pure text-extraction — no
# goreleaser, no toolchain — so it always runs (unlike the artifact dry-run).
set -eu
cd "$(dirname "$0")/.."

fail=0
note() { printf 'check-release-invariants: %s\n' "$1" >&2; fail=1; }

# (1) ldflags -X symbol path. The build stamps
# <module>/internal/version.{Version,Commit,Date} from THREE places
# (.goreleaser.yaml, build.sh, flake.nix). Go's `-X` does NOT warn on an unknown
# symbol, so if the package moves or a var is renamed those all no-op and every
# release / nix / install ships Version="dev". A grep of the configs alone can't
# see that; assert (a) each config still names the path, (b) the path resolves to
# the REAL package+vars, (c) each config stamps the expected vars.
module="$(awk '/^module /{print $2; exit}' go.mod)"
verpkg="$module/internal/version"

# (1a) the version-package path is named in every build config (build.sh names it
# once as PKG=… then uses ${PKG}; the others inline it). The path must end
# THERE — followed by a non-path character (the `.Var=` dot, a quote) or the
# end of the line — because a substring grep also accepts `internal/versionXX`,
# which -X stamps into nothing while the guard stays green (measured).
verpkg_re="$(printf '%s' "$verpkg" | sed 's/[.[\*^$()+?{}|]/\\&/g')"
for f in .goreleaser.yaml build.sh flake.nix; do
	grep -Eq "${verpkg_re}($|[^A-Za-z0-9_/-])" "$f" || note "$f no longer names the ldflags target path $verpkg as a whole path (package moved or path extended?)"
done

# (1b) that path resolves to a real package declaring the stamped vars, so a
# rename of EITHER side (config or code) is caught — the check a grep of the
# configs alone cannot make.
dir="internal/version"
if [ ! -d "$dir" ]; then
	note "ldflags target $verpkg has no package dir $dir/ (package moved — every -X would no-op)"
else
	grep -rqs '^package version' "$dir"/*.go || note "$dir/ does not declare 'package version'"
	for v in Version Commit Date; do
		grep -rqs "^[[:space:]]*$v = " "$dir"/*.go || note "$dir/ does not declare var $v (ldflags -X $verpkg.$v would no-op)"
	done
fi

# (1c) each config actually stamps the vars. Form-agnostic: an -X sets
# "<path>.<Var>=<value>", so ".<Var>=" is present whether the path is inlined
# (`version.Version=`) or via a variable (`${PKG}.Version=`). flake.nix stamps
# Version+Commit only (nix has no commit-date input; Resolve backfills Date).
for v in Version Commit Date; do
	grep -q "\.${v}=" .goreleaser.yaml || note ".goreleaser.yaml does not stamp $v via -X"
	grep -q "\.${v}=" build.sh || note "build.sh does not stamp $v via -X"
done
for v in Version Commit; do
	grep -q "\.${v}=" flake.nix || note "flake.nix does not stamp $v via -X"
done

# (2) The tap moves only after the release is public: a cask pushed while the
# release is still a draft points brew at a 404 (cifail's 17-day window). So
# GoReleaser publishes nothing and pushes no cask, and publish.yml's cask job
# waits for the job that publishes.
wf=../../.github/workflows
job() { awk -v j="  $1:" '$0 == j { f = 1; next } f && /^  [^ #]/ { exit } f' "$2"; }
awk '/^release:/ { f = 1; next } f && /^[^ #]/ { exit } f' .goreleaser.yaml | grep -Eq '^  disable:[[:space:]]*true' || note ".goreleaser.yaml's release.disable must be true (publish.yml publishes glyph's draft)"
grep -Eq '^[[:space:]]*skip_upload:[[:space:]]*true' .goreleaser.yaml || note ".goreleaser.yaml's cask must set skip_upload: true (publish.yml pushes it, after the release is public)"
job cask "$wf/publish.yml" | grep -Eq '^    needs:[[:space:]]*(release|\[(.*[ ,])?release([ ,].*)?\])[[:space:]]*$' || note "publish.yml's cask job does not need its release job (the tap would move before the release is public)"

# (3) The version and the notes are glyph's: its release workflow keeps one draft
# per line, and publish.yml publishes that draft as it stands.
grep -Eq '^[[:space:]]*uses: akira-toriyama/glyph/\.github/workflows/release\.yml@v[0-9]' "$wf/release.yml" || note "release.yml no longer calls glyph's release workflow (nothing would draft a version or its notes)"

if [ "$fail" -ne 0 ]; then
	printf '  release-config invariants drifted — a regression here ships silently (green CI, broken tag).\n' >&2
	exit 1
fi
echo "ok — release-config invariants hold (ldflags path -> real package, the tap moves after the release, the draft is glyph's)"
