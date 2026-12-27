package capture_test

import (
	"encoding/json"
	"errors"
	"github.com/d1ys3nk0/msm/capture"
	"github.com/d1ys3nk0/msm/snapshot"
	"testing"
)

type fake struct{}

func (fake) Domains(s string) ([]string, error) { return []string{"example.app"}, nil }
func (fake) Keys(s, d string) ([]string, error) {
	if d == "example.app" && s == "any-host" {
		return []string{"RecentFiles", "Theme"}, nil
	}
	return nil, nil
}
func (fake) Read(s, d, k string, sync bool) (snapshot.Value, bool, error) {
	if !sync {
		return snapshot.Value{}, false, errors.New("expected synchronization")
	}
	if k == "Theme" {
		return snapshot.Value{Type: "string", Value: json.RawMessage(`"dark"`)}, true, nil
	}
	if k == "RecentFiles" {
		return snapshot.Value{Type: "string", Value: json.RawMessage(`"x"`)}, true, nil
	}
	return snapshot.Value{}, false, errors.New("unexpected")
}
func TestCapture(t *testing.T) {
	r := capture.Split(fake{}, false, snapshot.Source{MacOS: "test", Host: "test"}, "2025-01-01T00:00:00Z")
	if len(r.Errors) != 0 || len(r.Exclusions) != 1 || len(r.Snapshots["domain:example.app"].Entries) != 1 {
		t.Fatalf("unexpected result: %+v", r)
	}
}
