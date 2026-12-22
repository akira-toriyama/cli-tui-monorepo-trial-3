// Package version carries the build identity the release stamps through
// -ldflags -X; a from-source build stays "dev".
package version

// Build identity, injected by the linker (apps/tui/.goreleaser.yaml).
var (
	Version = "dev"
	Commit  = ""
	Date    = ""
)

// String is the one line `ridge -version` prints.
func String() string {
	s := "ridge " + Version
	if Commit != "" {
		s += " (" + Commit + ", " + Date + ")"
	}
	return s
}

// Trial: the first fix of the candidate.
