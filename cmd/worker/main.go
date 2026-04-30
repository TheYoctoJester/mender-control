package main

import (
	"fmt"
	"os"
)

var version = "dev"

func main() {
	fmt.Fprintf(os.Stderr, "mender-control worker %s: not yet implemented (slice 2+); see docs/planning/02-architecture.md §2.2\n", version)
	os.Exit(1)
}
