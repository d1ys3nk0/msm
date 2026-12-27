package capture_test

import (
	"github.com/d1ys3nk0/msm/capture"
	"testing"
)

func TestExpandHome(t *testing.T) {
	for _, c := range []struct{ in, want string }{{"~", "/synthetic/home"}, {"~/snap", "/synthetic/home/snap"}, {"relative", "relative"}, {"~other/snap", "~other/snap"}} {
		if got := capture.ExpandHome(c.in, "/synthetic/home"); got != c.want {
			t.Errorf("%q: %q", c.in, got)
		}
	}
}
