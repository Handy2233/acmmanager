// acm-results converts one contest's member-labelled standings to results CSV.
// It preserves input order and multiplicity.
package main

import (
	"flag"
	"fmt"
	"os"

	"acmmanager/server/internal/ingestion"
)

func main() {
	numericMinutes := flag.Bool("penalty-minutes", false, "treat numeric penalties as minutes after verifying units")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: acm-results [-penalty-minutes] < members.jsonl")
		os.Exit(2)
	}
	if err := ingestion.Convert(os.Stdin, os.Stdout, *numericMinutes); err != nil {
		fmt.Fprintln(os.Stderr, "acm-results:", err)
		os.Exit(1)
	}
}
