package snapshot_test

import (
	"bytes"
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

func TestMetadataAndTypedPayloadValidation(t *testing.T) {
	for _, data := range []string{`{"version":1,"files":{"bad":"x.json"}}`, `{"version":1,"files":{"__native__":".hidden.json"}}`, `{"version":1,"files":{"__native__":"X.json","domain:x":"x.json"}}`} {
		if _, err := snapshot.DecodeIndex([]byte(data)); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
	b, err := os.ReadFile("../testdata/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	withNUL := bytes.Replace(b, []byte(`"value": "synthetic"`), []byte(`"value": "syn\u0000thetic"`), 1)
	if _, err := snapshot.Decode(withNUL); err != nil {
		t.Fatal(err)
	}
	broken := bytes.Replace(b, []byte(`"AP8="`), []byte(`"AP\n8="`), 1)
	if _, err := snapshot.Decode(broken); err == nil {
		t.Fatal("accepted base64 newline")
	}
}
