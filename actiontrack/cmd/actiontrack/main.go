// Command actiontrack extracts action items from meeting notes.
package main

import (
	"io"
	"os"
	"time"

	"actiontrack/internal/cli"
)

func run(args []string, stdout, stderr io.Writer, now func() time.Time) int {
	return cli.Execute(args, stdout, stderr, cli.Env{Now: now, Getenv: os.Getenv, Stdin: os.Stdin})
}

// main is the only place the real clock is read.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, time.Now))
}
