package store

import (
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
