// Package recovery compares and restores validated snapshots through an injected backend.
package recovery

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/d1ys3nk0/msm/filter"
	"github.com/d1ys3nk0/msm/snapshot"
)

type Backend interface {
	Read(string, string, string, bool) (snapshot.Value, bool, error)
	Write(string, string, string, snapshot.Value) error
}

func equal(a snapshot.Value, ap bool, b snapshot.Value, bp bool) bool {
	if ap != bp {
		return false
	}
	if !ap {
		return true
	}
	var av, bv any
	da := json.NewDecoder(bytes.NewReader(a.Value))
	da.UseNumber()
	db := json.NewDecoder(bytes.NewReader(b.Value))
	db.UseNumber()
	if da.Decode(&av) != nil || db.Decode(&bv) != nil {
		return false
	}
	aj, _ := json.Marshal(av)
	bj, _ := json.Marshal(bv)
	return a.Type == b.Type && bytes.Equal(aj, bj)
}
func display(v snapshot.Value, present bool) string {
	if !present {
		return "<missing>"
	}
	b, _ := json.Marshal(v)
	var out bytes.Buffer
	if json.Indent(&out, b, "", "  ") != nil {
		return "<invalid>"
	}
	return out.String()
}
func ident(e snapshot.Entry) string {
	b, _ := json.Marshal([]string{e.Scope, e.Domain, e.Key})
	return strings.ReplaceAll(string(b), ",", ", ")
}
func Run(ctx context.Context, s snapshot.Snapshot, b Backend, all, dry bool, in io.Reader, out io.Writer) int {
	code, _ := RunOutcome(ctx, s, b, all, dry, in, out)
	return code
}

// RunOutcome reports whether a successful interactive session was deliberately aborted.
func RunOutcome(ctx context.Context, s snapshot.Snapshot, b Backend, all, dry bool, in io.Reader, out io.Writer) (code int, aborted bool) {
	entries := append([]snapshot.Entry(nil), s.Entries...)
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.Scope != b.Scope {
			return a.Scope < b.Scope
		}
		if a.Domain != b.Domain {
			return a.Domain < b.Domain
		}
		return a.Key < b.Key
	})
	selected := entries[:0]
	reasons := map[string]int{}
	for _, e := range entries {
		r := filter.Reason(e, all)
		if r != "" {
			reasons[r]++
		} else {
			selected = append(selected, e)
		}
	}
	excluded := 0
	for _, n := range reasons {
		excluded += n
	}
	printExcluded := func() {
		fmt.Fprintf(out, "excluded: %d", excluded)
		keys := make([]string, 0, len(reasons))
		for k := range reasons {
			keys = append(keys, k)
		}
		sort.Strings(keys)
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
	}
	if dry {
		added, modified, matching := 0, 0, 0
		defer func() {
			fmt.Fprintf(out, "\nadded: %d, modified: %d, matching: %d\n", added, modified, matching)
			printExcluded()
		}()
		if !s.Complete {
			fmt.Fprintln(out, "Incomplete snapshot; previewing available entries only.")
		}
		for _, e := range selected {
			if ctx.Err() != nil {
				fmt.Fprintln(out, "\nPreview interrupted.")
				return 130, false
			}
			cur, ok, err := b.Read(e.Scope, e.Domain, e.Key, false)
			if err != nil {
				fmt.Fprintf(out, "\nFailed to inspect %s; comparison incomplete.\n", ident(e))
				return 1, false
			}
			if equal(cur, ok, e.Value, true) {
				matching++
				continue
			}
			kind := "ADDED"
			if ok {
				kind = "MODIFIED"
				modified++
			} else {
				added++
			}
			fmt.Fprintf(out, "\n%s %s\nCurrent: %s\n→ Saved: %s\n", kind, ident(e), display(cur, ok), display(e.Value, true))
		}
		if !s.Complete {
			return 1, false
		}
		return 0, false
	}
	matching, updated, skipped, failed := 0, 0, 0, 0
	defer func() {
		fmt.Fprintf(out, "\nmatching: %d, updated: %d, skipped: %d, failed: %d\n", matching, updated, skipped, failed)
		printExcluded()
	}()
	reader := bufio.NewReader(in)
	ask := func(prompt string) (string, error) {
		fmt.Fprint(out, prompt)
		type answer struct {
			line string
			err  error
		}
		answers := make(chan answer, 1)
		go func() { line, err := reader.ReadString('\n'); answers <- answer{line, err} }()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case result := <-answers:
			if result.err != nil {
				return "", result.err
			}
			return strings.ToLower(strings.TrimSpace(result.line)), nil
		}
	}
	interrupt := func() (int, bool) {
		fmt.Fprintln(out, "\nRecovery interrupted; earlier approved changes remain.")
		return 130, true
	}
	fail := func(id string) (int, bool) {
		failed++
		fmt.Fprintf(out, "\nFailed at %s; earlier approved changes remain.\n", id)
		return 1, true
	}
	if !s.Complete {
		raw, _ := json.Marshal(s.Errors)
		fmt.Fprintf(out, "Incomplete snapshot; capture errors: %s\n", raw)
		choice, err := ask("Type continue to recover available entries, or press Enter to quit: ")
		if err != nil {
			return interrupt()
		}
		if choice != "continue" {
			return 0, true
		}
	}
	for _, e := range selected {
		if ctx.Err() != nil {
			return interrupt()
		}
		id := ident(e)
		cur, ok, err := b.Read(e.Scope, e.Domain, e.Key, true)
		if err != nil {
			return fail(id)
		}
		for !equal(cur, ok, e.Value, true) {
			fmt.Fprintf(out, "\n%s\nCurrent: %s\nSaved: %s\n", id, display(cur, ok), display(e.Value, true))
			choice, err := ask("update (u) / skip (s) / quit (q) [skip]: ")
			if err != nil {
				return interrupt()
			}
			if ctx.Err() != nil {
				return interrupt()
			}
			switch choice {
			case "q", "quit":
				return 0, true
			case "", "s", "skip":
				skipped++
				goto next
			case "u", "update":
			default:
				fmt.Fprintln(out, "Choose update, skip or quit.")
				continue
			}
			latest, exists, err := b.Read(e.Scope, e.Domain, e.Key, true)
			if err != nil {
				return fail(id)
			}
			if !equal(cur, ok, latest, exists) {
				fmt.Fprintln(out, "Setting changed since the prompt; comparing again.")
				cur, ok = latest, exists
				continue
			}
			if ctx.Err() != nil {
				return interrupt()
			}
			if err = b.Write(e.Scope, e.Domain, e.Key, e.Value); err != nil {
				return fail(id)
			}
			latest, exists, err = b.Read(e.Scope, e.Domain, e.Key, true)
			if err != nil || !equal(latest, exists, e.Value, true) {
				return fail(id)
			}
			updated++
			goto next
		}
		matching++
	next:
	}
	return 0, false
}
