package filter_test

import (
	"encoding/json"
	"github.com/d1ys3nk0/msm/filter"
	"github.com/d1ys3nk0/msm/snapshot"
	"strings"
	"testing"
)

func TestSelection(t *testing.T) {
	cases := []struct {
		domain, key, typ, payload, want string
		all                             bool
	}{
		{"Mixpanel", "synthetic/key", "bool", `true`, "explicit-exclude", false},
		{"com.telemetrydeck.012345abcdef", "setting", "bool", `true`, "explicit-exclude", false},
		{"example.app", "RecentFiles", "string", `"x"`, "state-key", false},
		{"example.app", "KeepHistory", "bool", `true`, "", false},
		{"example.app", "blob", "data", `"AA=="`, "binary-value", false},
		{"com.apple.dock", "show-recents", "data", `"AA=="`, "", false},
		{"com.apple.assistant", "Accounts", "bool", `true`, "explicit-exclude", false},
		{"com.apple.assistant", "Accounts", "bool", `true`, "", true},
	}
	for _, c := range cases {
		e := snapshot.Entry{Domain: c.domain, Key: c.key, Value: snapshot.Value{Type: c.typ, Value: json.RawMessage(c.payload)}}
		if got := filter.Reason(e, c.all); got != c.want {
			t.Errorf("%s: got %q want %q", c.key, got, c.want)
		}
	}
}

func TestSizeUsesDecodedStringAndCanonicalFloat(t *testing.T) {
	escaped := `"` + strings.Repeat(`\u0061`, 8164) + `"`
	e := snapshot.Entry{Domain: "example.app", Key: "setting", Value: snapshot.Value{Type: "string", Value: json.RawMessage(escaped)}}
	if got := filter.Reason(e, false); got != "" {
		t.Fatalf("escaped value falsely excluded: %s", got)
	}
	// Python encodes each float as 1.0; the canonical value crosses the 8192 byte limit.
	values := strings.Repeat(`{"type":"float","value":1},`, 290)
	e.Value = snapshot.Value{Type: "array", Value: json.RawMessage(`[` + strings.TrimSuffix(values, ",") + `]`)}
	if got := filter.Reason(e, false); got != "large-value" {
		t.Fatalf("canonical floats: %q", got)
	}
}
