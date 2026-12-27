package store_test

import (
	"bytes"
	"github.com/d1ys3nk0/msm/capture"
	"github.com/d1ys3nk0/msm/snapshot"
	"github.com/d1ys3nk0/msm/store"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPublishPreservesUnchanged(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "snap")
	lock := filepath.Join(t.TempDir(), "lock")
	d := snapshot.Snapshot{Version: 1, CreatedAt: "2025-01-01T00:00:00Z", Source: snapshot.Source{MacOS: "test", Host: "test"}, Complete: true, Errors: []snapshot.CaptureError{}, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "example.app", Key: "theme", Value: snapshot.Value{Type: "bool", Value: []byte("true")}}}}
	r := capture.Result{Snapshots: map[string]snapshot.Snapshot{"domain:example.app": d}, Errors: []snapshot.CaptureError{}, Exclusions: []snapshot.Exclusion{}, DiscoveryComplete: true}
	l, err := store.Lock(dir, lock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, err = store.Publish(dir, r); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "example.app.json")
	before, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	d.CreatedAt = "2026-01-01T00:00:00Z"
	r.Snapshots["domain:example.app"] = d
	report, err := store.Publish(dir, r)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(p)
	if len(report.Unchanged) != 1 || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("unchanged snapshot was replaced")
	}
}

func TestUnprotectedGitRefused(t *testing.T) {
	root := t.TempDir()
	cmd := exec.Command("git", "init", "-q", root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %s: %v", out, err)
	}
	dir := filepath.Join(root, "snapshots")
	lock := filepath.Join(t.TempDir(), "lock")
	if l, err := store.Lock(dir, lock); err == nil {
		l.Close()
		t.Fatal("accepted unprotected repository")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("created destination before protection check")
	}
}
func TestLockContention(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "snap")
	lock := filepath.Join(t.TempDir(), "lock")
	a, err := store.Lock(dir, lock)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if b, err := store.Lock(dir, lock); err == nil {
		b.Close()
		t.Fatal("accepted second writer")
	}
}

func TestProtectedRepositoryAndJournal(t *testing.T) {
	if _, err := exec.LookPath("git-crypt"); err != nil {
		t.Skip("git-crypt unavailable")
	}
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command(args[0], args[1:]...)
		c.Dir = root
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=synthetic", "GIT_AUTHOR_EMAIL=synthetic@example.invalid", "GIT_COMMITTER_NAME=synthetic", "GIT_COMMITTER_EMAIL=synthetic@example.invalid")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("command failed: %v: %s", err, out)
		}
	}
	run("git", "init", "-q")
	run("git-crypt", "init")
	if err := os.WriteFile(filepath.Join(root, ".gitattributes"), []byte("snapshots/** filter=git-crypt diff=git-crypt\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("git", "add", ".gitattributes")
	run("git", "commit", "-qm", "synthetic policy")
	dir := filepath.Join(root, "snapshots")
	lock := filepath.Join(t.TempDir(), "lock")
	l, err := store.Lock(dir, lock)
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	if err = os.WriteFile(filepath.Join(root, ".git", "repo-sync-owned.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if l, err = store.Lock(dir, lock); err == nil {
		l.Close()
		t.Fatal("accepted unresolved journal")
	}
}

func TestFailurePreservesOwnedAndUnrelated(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "snap")
	lock := filepath.Join(t.TempDir(), "lock")
	l, err := store.Lock(dir, lock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d := snapshot.Snapshot{Version: 1, CreatedAt: "2025-01-01T00:00:00Z", Source: snapshot.Source{MacOS: "test", Host: "test"}, Complete: true, Errors: []snapshot.CaptureError{}, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "example.app", Key: "theme", Value: snapshot.Value{Type: "bool", Value: []byte("true")}}}}
	r := capture.Result{Snapshots: map[string]snapshot.Snapshot{"domain:example.app": d}, Errors: []snapshot.CaptureError{}, Exclusions: []snapshot.Exclusion{}, DiscoveryComplete: true}
	if _, err = store.Publish(dir, r); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "example.app.json")
	before, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(dir, "unrelated.json")
	if err = os.WriteFile(unrelated, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	d.Complete = false
	d.Errors = []snapshot.CaptureError{{Scope: "any-host", Domain: "example.app", Message: "Cannot enumerate preference keys"}}
	r.Snapshots["domain:example.app"] = d
	report, err := store.Publish(dir, r)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(p)
	if err != nil || !bytes.Equal(before, after) || len(report.Errors) == 0 {
		t.Fatal("failed snapshot not preserved")
	}
	if _, err = os.Stat(unrelated); err != nil {
		t.Fatal("unrelated file removed")
	}
}

func TestAdjacentLargeIntegersArePublished(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "snap")
	lock := filepath.Join(t.TempDir(), "lock")
	l, err := store.Lock(dir, lock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d := snapshot.Snapshot{Version: 1, CreatedAt: "2025-01-01T00:00:00Z", Source: snapshot.Source{MacOS: "test", Host: "test"}, Complete: true, Errors: []snapshot.CaptureError{}, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "example.app", Key: "number", Value: snapshot.Value{Type: "int", Value: []byte("18446744073709551614")}}}}
	r := capture.Result{Snapshots: map[string]snapshot.Snapshot{"domain:example.app": d}, Errors: []snapshot.CaptureError{}, Exclusions: []snapshot.Exclusion{}, DiscoveryComplete: true}
	if _, err = store.Publish(dir, r); err != nil {
		t.Fatal(err)
	}
	d.Entries[0].Value.Value = []byte("18446744073709551615")
	r.Snapshots["domain:example.app"] = d
	if _, err = store.Publish(dir, r); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "example.app.json"))
	if err != nil || !bytes.Contains(data, []byte("18446744073709551615")) {
		t.Fatal("new integer not published")
	}
}

func TestTildeDomainRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "snap")
	lock := filepath.Join(t.TempDir(), "lock")
	l, err := store.Lock(dir, lock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d := snapshot.Snapshot{Version: 1, CreatedAt: "2025-01-01T00:00:00Z", Source: snapshot.Source{MacOS: "test", Host: "test"}, Complete: true, Errors: []snapshot.CaptureError{}, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "example~synthetic", Key: "theme", Value: snapshot.Value{Type: "bool", Value: []byte("true")}}}}
	r := capture.Result{Snapshots: map[string]snapshot.Snapshot{"domain:example~synthetic": d}, Errors: []snapshot.CaptureError{}, Exclusions: []snapshot.Exclusion{}, DiscoveryComplete: true}
	if _, err = store.Publish(dir, r); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ".msm-index.json"))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := snapshot.DecodeIndex(b)
	if err != nil {
		t.Fatal(err)
	}
	if idx.Files["domain:example~synthetic"] != "example%7Esynthetic.json" {
		t.Fatal(idx.Files)
	}
	if report, err := store.Publish(dir, r); err != nil || len(report.Unchanged) != 1 {
		t.Fatalf("repeat: %+v %v", report, err)
	}
}

func TestEquivalentFloatEncodingKeepsPythonSnapshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "snap")
	lock := filepath.Join(t.TempDir(), "lock")
	l, err := store.Lock(dir, lock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d := snapshot.Snapshot{Version: 1, CreatedAt: "2025-01-01T00:00:00Z", Source: snapshot.Source{MacOS: "test", Host: "test"}, Complete: true, Errors: []snapshot.CaptureError{}, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "example.app", Key: "number", Value: snapshot.Value{Type: "float", Value: []byte("1.0")}}}}
	r := capture.Result{Snapshots: map[string]snapshot.Snapshot{"domain:example.app": d}, Errors: []snapshot.CaptureError{}, Exclusions: []snapshot.Exclusion{}, DiscoveryComplete: true}
	if _, err = store.Publish(dir, r); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "example.app.json")
	before, _ := os.ReadFile(p)
	stat, _ := os.Stat(p)
	d.CreatedAt = "2026-01-01T00:00:00Z"
	d.Entries[0].Value.Value = []byte("1")
	r.Snapshots["domain:example.app"] = d
	report, err := store.Publish(dir, r)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(p)
	now, _ := os.Stat(p)
	if len(report.Unchanged) != 1 || !bytes.Equal(before, after) || !stat.ModTime().Equal(now.ModTime()) {
		t.Fatal("equivalent snapshot replaced")
	}
}

func TestBrokenGitDirectoryFailsClosed(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "snap")
	lock := filepath.Join(t.TempDir(), "lock")
	if l, err := store.Lock(dir, lock); err == nil {
		l.Close()
		t.Fatal("accepted broken Git repository")
	}
}
