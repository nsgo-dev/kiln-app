package garment

import (
	"fmt"
	"os"
)

func dbg(format string, args ...any) {
	if os.Getenv("KILN_GARMENT_DEBUG") != "" {
		fmt.Fprintf(os.Stderr, "garment: "+format+"\n", args...)
	}
}
