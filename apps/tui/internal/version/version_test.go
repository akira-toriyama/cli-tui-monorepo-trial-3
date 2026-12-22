package version

import (
	"os"
	"testing"
)

func TestFailsOnTheFirstAttemptOnly(t *testing.T) {
	if os.Getenv("GITHUB_RUN_ATTEMPT") == "1" {
		t.Fatal("first attempt")
	}
	if String() == "" {
		t.Fatal("no version")
	}
}
