package main

import (
	"fmt"
	"os"
)

var version = "dev"

func main() {
	fmt.Fprintf(os.Stderr, "mender-control admin %s: not yet implemented; see docs/planning/09-conventions.md §15\n", version)
	os.Exit(1)
}
