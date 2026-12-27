package main

import (
	"bytes"
	"context"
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
