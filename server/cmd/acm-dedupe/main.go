// acm-dedupe collapses identical observations of individual standings.
// A conflicting result is an error, never a silent last-write-wins update.
package main

import (
	"fmt"
	"os"

	"acmmanager/server/internal/ingestion"
)

func main() {
	if len(os.Args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: acm-dedupe < standings.jsonl")
		os.Exit(2)
	}
	if err := ingestion.Deduplicate(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "acm-dedupe:", err)
		os.Exit(1)
	}
}
