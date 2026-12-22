package cli

import (
	"os"
	"testing"
)

func TestZZFails(t *testing.T) {
	if os.Getenv("ZZ_NEVER_SET") == "" {
		t.Fatal("broken on purpose")
	}
}
