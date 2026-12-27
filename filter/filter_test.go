package filter_test

import (
	"encoding/json"
	"github.com/d1ys3nk0/msm/filter"
	"github.com/d1ys3nk0/msm/snapshot"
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
