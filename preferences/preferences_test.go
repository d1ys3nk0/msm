//go:build darwin && cgo

package preferences

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/d1ys3nk0/msm/snapshot"
)

// Exercise only in-memory CF objects. These tests never access preference domains.
func TestSyntheticFixtureRoundTrip(t *testing.T) {
	b, err := os.ReadFile("../testdata/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	var s snapshot.Snapshot
	if err = json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	for _, entry := range s.Entries {
		t.Run(entry.Key, func(t *testing.T) {
			p, err := decode(entry.Value)
			if err != nil {
				t.Fatal(err)
			}
			got, err := encode(p)
			releaseValue(p)
			if err != nil {
				t.Fatal(err)
			}
			if entry.Key == "integer" && string(got.Value) != "18446744073709551615" {
				t.Fatalf("integer lost precision: %s", got.Value)
			}
			var wantPayload, gotPayload any
			if err = json.Unmarshal(entry.Value.Value, &wantPayload); err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(got.Value, &gotPayload); err != nil {
				t.Fatal(err)
			}
			if got.Type != entry.Value.Type || !reflect.DeepEqual(gotPayload, wantPayload) {
				t.Fatalf("got %s %s, want %s %s", got.Type, got.Value, entry.Value.Type, entry.Value.Value)
			}
		})
	}
}
func TestInvalidValuesAreRejectedBeforeNativeWrite(t *testing.T) {
	for _, v := range []snapshot.Value{{Type: "int", Value: json.RawMessage(`18446744073709551616`)}, {Type: "float", Value: json.RawMessage(`"bad"`)}, {Type: "unknown", Value: json.RawMessage(`null`)}} {
		p, err := decode(v)
		if err == nil {
			releaseValue(p)
			t.Fatalf("accepted invalid %s %s", v.Type, v.Value)
		}
	}
}

func TestSignedIntegerAndNonFiniteFloatRoundTrip(t *testing.T) {
	for _, v := range []snapshot.Value{{Type: "int", Value: json.RawMessage(`-1`)}, {Type: "int", Value: json.RawMessage(`9223372036854775808`)}, {Type: "float", Value: json.RawMessage(`"nan"`)}, {Type: "float", Value: json.RawMessage(`"-inf"`)}} {
		p, err := decode(v)
		if err != nil {
			t.Fatal(err)
		}
		got, err := encode(p)
		releaseValue(p)
		if err != nil {
			t.Fatal(err)
		}
		if got.Type != v.Type || string(got.Value) != string(v.Value) {
			t.Fatalf("got %s %s, want %s %s", got.Type, got.Value, v.Type, v.Value)
		}
	}
}

func TestDateHalfMicrosecondRoundsToEven(t *testing.T) {
	for _, raw := range []string{"0.0000005", "-0.0000005"} {
		p, err := decode(snapshot.Value{Type: "absolute-date", Value: json.RawMessage(raw)})
		if err != nil {
			t.Fatal(err)
		}
		got, err := encode(p)
		releaseValue(p)
		if err != nil {
			t.Fatal(err)
		}
		if string(got.Value) != `"2001-01-01T00:00:00Z"` {
			t.Fatalf("%s: got %s", raw, got.Value)
		}
	}
}

func TestAbsoluteDateUsesFloatJSONToken(t *testing.T) {
	p, err := decode(snapshot.Value{Type: "absolute-date", Value: json.RawMessage(`-1e15`)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := encode(p)
	releaseValue(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != "absolute-date" || string(got.Value) != "-1e+15" {
		t.Fatalf("got %s %s", got.Type, got.Value)
	}
}
