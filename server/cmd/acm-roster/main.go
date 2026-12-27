// acm-roster joins snapshots on (platform,uid) with a team CSV.
package main

import (
	"errors"
	"fmt"
	"os"

	"acmmanager/server/internal/ingestion"
)

func run() error {
	if len(os.Args) != 2 {
		return errors.New("usage: acm-roster roster.csv < snapshots.jsonl")
	}
	csvFile, err := os.Open(os.Args[1])
	if err != nil {
		return err
	}
	defer csvFile.Close()
	return ingestion.Join(os.Stdin, csvFile, os.Stdout)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "acm-roster:", err)
		os.Exit(1)
	}
}
