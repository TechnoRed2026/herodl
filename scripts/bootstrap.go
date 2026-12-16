//go:build ignore

// Run with go run ./scripts/bootstrap.go from a source checkout.
package main

import (
	"fmt"
	"os"

	"herodl/internal/setup"
)

func main() {
	if err := setup.Run("install", append([]string{"--source"}, os.Args[1:]...), nil); err != nil {
		fmt.Fprintln(os.Stderr, "  [x]", err)
		os.Exit(1)
	}
}
