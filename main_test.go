package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/d1ys3nk0/msm/snapshot"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI(t *testing.T) {
	for _, tc := range []struct {
		args     []string
		code     int
		contains string
	}{
		{nil, 2, "usage:"},
		{[]string{"--help"}, 0, "usage:"},
		{[]string{"--version"}, 0, "msm dev (revision unknown)"},
		{[]string{"backup"}, 2, "usage:"},
		{[]string{"recover", "--dry", "synthetic.json"}, 1, "invalid or unreadable snapshot"},
		{[]string{"backup", "--dry", "synthetic"}, 2, "usage:"},
		{[]string{"recover", "--bogus", "synthetic"}, 2, "usage:"},
	} {
		var out, err bytes.Buffer
		got := run(context.Background(), tc.args, strings.NewReader(""), &out, &err)
		if got != tc.code || !strings.Contains(out.String()+err.String(), tc.contains) {
			t.Errorf("run(%q) = %d, output %q %q", tc.args, got, out.String(), err.String())
		}
	}
}

func TestRecoveryRejectsInvalidInputBeforePreferences(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("testdata/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "first.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "second.json"), []byte(`{"version":1,"version":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, ".msm-index.json"), []byte(`{"version":1,"files":{"__native__":"first.json","domain:test":"second.json"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, ".msm-exclusions.json"), []byte(`{"version":1,"exclusions":[],"errors":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	code := run(context.Background(), []string{"recover", "--dry", dir}, strings.NewReader(""), &out, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "invalid or unreadable") {
		t.Fatalf("code=%d output=%q error=%q", code, out.String(), stderr.String())
	}
}

func TestRecoveryDirectFileAndCombinedMetadata(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("testdata/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "first.json")
	if err = os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = loadSnapshot(path); err != nil {
		t.Fatalf("direct file: %v", err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := snapshot.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	s.Entries = []snapshot.Entry{}
	s.CreatedAt = "2026-01-02T03:04:05Z"
	s.Complete = false
	s.Errors = []snapshot.CaptureError{{Scope: "any-host", Domain: "example.synthetic", Message: "synthetic"}}
	second, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "second.json"), second, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, ".msm-index.json"), []byte(`{"version":1,"files":{"__native__":"first.json","domain:test":"second.json"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, ".msm-exclusions.json"), []byte(`{"version":1,"exclusions":[],"errors":[{"scope":"any-host","domain":"example.synthetic","message":"synthetic"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	combined, err := loadSnapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	if combined.CreatedAt != s.CreatedAt || len(combined.Errors) != 1 || combined.Complete {
		t.Fatalf("unexpected metadata: %+v", combined)
	}
}
