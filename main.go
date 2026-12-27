// Command msm manages snapshots of macOS user preferences.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
)

var version = "dev"
var revision = "unknown"

const usage = "usage: msm {backup|recover} [--all] [--dry] PATH\n"

func run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) int {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintf(out, "msm %s (revision %s)\n", version, revision)
		return 0
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(out, usage)
		return 0
	}
	if len(args) == 0 || (args[0] != "backup" && args[0] != "recover") {
		fmt.Fprint(errOut, usage)
		return 2
	}
	action := args[0]
	var path string
	var all, dry, positional bool
	for _, arg := range args[1:] {
		if !positional && arg == "--" {
			positional = true
			continue
		}
		if !positional && (arg == "--help" || arg == "-h") {
			fmt.Fprint(out, usage)
			return 0
		}
		if !positional && arg == "--all" {
			all = true
			continue
		}
		if !positional && arg == "--dry" && action == "recover" {
			dry = true
			continue
		}
		if (!positional && strings.HasPrefix(arg, "-")) || path != "" || arg == "" {
			fmt.Fprint(errOut, usage)
			return 2
		}
		path = arg
	}
	if path == "" {
		fmt.Fprint(errOut, usage)
		return 2
	}
	if action == "backup" {
		return backup(ctx, path, all, out, errOut)
	}
	return recoverSnapshot(ctx, path, all, dry, in, out, errOut)
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
