package main

import (
	"bytes"
	"context"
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
		{[]string{"recover", "--dry", "synthetic.json"}, 1, "not implemented"},
		{[]string{"backup", "synthetic"}, 1, "not implemented"},
		{[]string{"recover", "--bogus", "synthetic"}, 2, "usage:"},
	} {
		var out, err bytes.Buffer
		got := run(context.Background(), tc.args, strings.NewReader(""), &out, &err)
		if got != tc.code || !strings.Contains(out.String()+err.String(), tc.contains) {
			t.Errorf("run(%q) = %d, output %q %q", tc.args, got, out.String(), err.String())
		}
	}
}
