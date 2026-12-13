package main

import (
	"flag"
	"fmt"
	"os"
)

// Version is overridden at build time via -ldflags "-X main.Version=vX.Y.Z".
var Version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("hub", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	showVersion := fs.Bool("version", false, "print hub version")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: hub [--version] <command> [args]")
		fmt.Fprintln(os.Stderr, "Commands:")
		fmt.Fprintln(os.Stderr, "  version   Print version")
	}

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Println(Version)
		return 0
	}

	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		return 2
	}

	switch rest[0] {
	case "version":
		fmt.Println(Version)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", rest[0])
		fs.Usage()
		return 2
	}
}
