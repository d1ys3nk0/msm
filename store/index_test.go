package store

import (
	"bytes"
	"errors"
	"github.com/d1ys3nk0/msm/capture"
	"github.com/d1ys3nk0/msm/snapshot"
	"os"
	"path/filepath"
	"testing"
)

func TestIndexFailurePreservesOldAndPermitsRetry(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "snap")
	lock := filepath.Join(t.TempDir(), "lock")
	l, e := Lock(dir, lock)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	d := snapshot.Snapshot{Version: 1, CreatedAt: "2025-01-01T00:00:00Z", Source: snapshot.Source{MacOS: "test", Host: "test"}, Complete: true, Errors: []snapshot.CaptureError{}, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "old.app", Key: "k", Value: snapshot.Value{Type: "bool", Value: []byte("true")}}}}
	r := capture.Result{Snapshots: map[string]snapshot.Snapshot{"domain:old.app": d}, Errors: []snapshot.CaptureError{}, Exclusions: []snapshot.Exclusion{}, DiscoveryComplete: true}
	if _, e = Publish(dir, r); e != nil {
		t.Fatal(e)
	}
	oldMeta, e := os.ReadFile(filepath.Join(dir, exclusionsFile))
	if e != nil {
		t.Fatal(e)
	}
	r.Exclusions = []snapshot.Exclusion{{Scope: "any-host", Domain: "new.app", Key: "secret", Reason: "explicit-exclude"}}
	d.Entries[0].Domain = "new.app"
	r.Snapshots = map[string]snapshot.Snapshot{"domain:new.app": d}
	fail := func(dir, name string, v any, repo *repository) error {
		if name == indexFile {
			return errors.New("synthetic index failure")
		}
		return atomic(dir, name, v, repo)
	}
	if _, e = publish(dir, r, fail); e == nil {
		t.Fatal("expected index failure")
	}
	newMeta, e := os.ReadFile(filepath.Join(dir, exclusionsFile))
	if e != nil || !bytes.Equal(oldMeta, newMeta) {
		t.Fatal("old exclusions not restored")
	}
	if _, e = os.Stat(filepath.Join(dir, "old.app.json")); e != nil {
		t.Fatal("old file missing")
	}
	if _, e = os.Stat(filepath.Join(dir, "new.app.json")); !os.IsNotExist(e) {
		t.Fatal("new file not rolled back")
	}
	b, e := os.ReadFile(filepath.Join(dir, indexFile))
	if e != nil {
		t.Fatal(e)
	}
	idx, e := snapshot.DecodeIndex(b)
	if e != nil || idx.Files["domain:old.app"] != "old.app.json" {
		t.Fatal("old index lost")
	}
	if _, e = Publish(dir, r); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(dir, "old.app.json")); !os.IsNotExist(e) {
		t.Fatal("obsolete file remains")
	}
}

func TestExclusionFailurePreservesIndex(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "snap")
	lock := filepath.Join(t.TempDir(), "lock")
	l, e := Lock(dir, lock)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	d := snapshot.Snapshot{Version: 1, CreatedAt: "2025-01-01T00:00:00Z", Source: snapshot.Source{MacOS: "test", Host: "test"}, Complete: true, Errors: []snapshot.CaptureError{}, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "old.app", Key: "k", Value: snapshot.Value{Type: "bool", Value: []byte("true")}}}}
	r := capture.Result{Snapshots: map[string]snapshot.Snapshot{"domain:old.app": d}, Errors: []snapshot.CaptureError{}, Exclusions: []snapshot.Exclusion{}, DiscoveryComplete: true}
	if _, e = Publish(dir, r); e != nil {
		t.Fatal(e)
	}
	before, _ := os.ReadFile(filepath.Join(dir, indexFile))
	d.Entries[0].Domain = "new.app"
	r.Snapshots = map[string]snapshot.Snapshot{"domain:new.app": d}
	fail := func(dir, name string, v any, repo *repository) error {
		if name == exclusionsFile {
			return errors.New("synthetic metadata failure")
		}
		return atomic(dir, name, v, repo)
	}
	if _, e = publish(dir, r, fail); e == nil {
		t.Fatal("expected failure")
	}
	after, _ := os.ReadFile(filepath.Join(dir, indexFile))
	if !bytes.Equal(before, after) {
		t.Fatal("index changed")
	}
	if _, e = os.Stat(filepath.Join(dir, "old.app.json")); e != nil {
		t.Fatal(e)
	}
	if _, e = Publish(dir, r); e != nil {
		t.Fatal(e)
	}
}
