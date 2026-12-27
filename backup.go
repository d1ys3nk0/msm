package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/d1ys3nk0/msm/capture"
	"github.com/d1ys3nk0/msm/preferences"
	"github.com/d1ys3nk0/msm/snapshot"
	"github.com/d1ys3nk0/msm/store"
)

func backup(ctx context.Context, path string, all bool, out, errOut io.Writer) int {
	if ctx.Err() != nil {
		return 130
	}
	backend, err := preferences.New()
	if err != nil {
		fmt.Fprintln(errOut, "msm:", err)
		return 1
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(errOut, "msm: cannot locate backup lock")
		return 1
	}
	lockDir := filepath.Join(home, ".local", "share", "msm")
	if err = os.MkdirAll(lockDir, 0700); err != nil {
		fmt.Fprintln(errOut, "msm: cannot prepare backup lock")
		return 1
	}
	destination, err := filepath.Abs(capture.ExpandHome(path, home))
	if err != nil {
		fmt.Fprintln(errOut, "msm: invalid destination")
		return 1
	}
	locks, err := store.Lock(destination, filepath.Join(lockDir, "backup.lock"))
	if err != nil {
		fmt.Fprintln(errOut, "msm:", err)
		return 1
	}
	defer locks.Close()
	host, err := os.Hostname()
	if err != nil {
		fmt.Fprintln(errOut, "msm: cannot determine host")
		return 1
	}
	version, err := exec.CommandContext(ctx, "sw_vers", "-productVersion").Output()
	if err != nil {
		if ctx.Err() != nil {
			return 130
		}
		version, err = exec.CommandContext(ctx, "uname", "-r").Output()
		if err != nil {
			if ctx.Err() != nil {
				return 130
			}
			fmt.Fprintln(errOut, "msm: cannot determine system version")
			return 1
		}
	}
	result := capture.Split(backend, all, snapshot.Source{MacOS: strings.TrimSpace(string(version)), Host: host}, time.Now().UTC().Format(time.RFC3339Nano))
	if ctx.Err() != nil {
		return 130
	}
	report, err := store.Publish(destination, result)
	if err != nil {
		fmt.Fprintln(errOut, "msm:", err)
		return 1
	}
	count := 0
	for _, name := range report.Written {
		count += len(result.Snapshots[name].Entries)
	}
	fmt.Fprintf(out, "Saved %d settings across %d updated snapshots to %s; %d snapshots unchanged\n", count, len(report.Written), destination, len(report.Unchanged))
	reasons := map[string]int{}
	for _, e := range report.Exclusions {
		reasons[e.Reason]++
	}
	keys := make([]string, 0, len(reasons))
	for k := range reasons {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(out, "excluded: %d", len(report.Exclusions))
	if len(keys) > 0 {
		fmt.Fprint(out, " (")
		for i, k := range keys {
			if i > 0 {
				fmt.Fprint(out, ", ")
			}
			fmt.Fprintf(out, "%s: %d", k, reasons[k])
		}
		fmt.Fprint(out, ")")
	}
	fmt.Fprintln(out)
	for _, e := range report.Errors {
		b, _ := json.Marshal(e)
		fmt.Fprintln(errOut, string(b))
	}
	if len(report.Errors) > 0 {
		return 1
	}
	return 0
}
