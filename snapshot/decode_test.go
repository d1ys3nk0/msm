package snapshot_test

import (
	"github.com/d1ys3nk0/msm/snapshot"
	"os"
	"testing"
)

func TestDecodeRejectsDuplicateFields(t *testing.T) {
	b, err := os.ReadFile("../testdata/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.Decode(b); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.Decode([]byte(`{"version":1,"version":1}`)); err == nil {
		t.Fatal("duplicate field accepted")
	}
}
