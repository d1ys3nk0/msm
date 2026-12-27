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

func TestAbsoluteDateMustBeOutOfRangeFloat(t *testing.T) {
	b, err := os.ReadFile("../testdata/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"1", "1.0", "1e5"} {
		input := bytes.Replace(b, []byte("1e+20"), []byte(v), 1)
		if _, err := snapshot.Decode(input); err == nil {
			t.Errorf("accepted absolute date %s", v)
		}
	}
}

func TestAbsoluteDateLegacyBoundaries(t *testing.T) {
	b, err := os.ReadFile("../testdata/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		value string
		valid bool
	}{{"-63113904000.0", false}, {"-63113904000.00001", true}, {"252423993600.0", true}, {"252423993599.99997", false}} {
		input := bytes.Replace(b, []byte("1e+20"), []byte(tc.value), 1)
		_, err := snapshot.Decode(input)
		if (err == nil) != tc.valid {
			t.Errorf("%s valid=%v error=%v", tc.value, tc.valid, err)
		}
	}
}

func TestUnicodeSurrogateValidation(t *testing.T) {
	b, err := os.ReadFile("../testdata/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		v     string
		valid bool
	}{{`\ud800`, false}, {`\udc00`, false}, {`\ud83d\ude00`, true}, {`�`, true}} {
		x := bytes.Replace(b, []byte(`"synthetic"`), []byte(`"`+tc.v+`"`), 1)
		_, err := snapshot.Decode(x)
		if (err == nil) != tc.valid {
			t.Errorf("%q: %v", tc.v, err)
		}
	}
}
