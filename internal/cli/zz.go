package cli

import "os"

func init() {
	os.Setenv("ZZ_UNUSED", "1")
}
