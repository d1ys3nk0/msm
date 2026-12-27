package recovery_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/d1ys3nk0/msm/recovery"
	"github.com/d1ys3nk0/msm/snapshot"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

type missing struct{}

func (missing) Read(string, string, string, bool) (snapshot.Value, bool, error) {
	return snapshot.Value{}, false, nil
}
func (missing) Write(string, string, string, snapshot.Value) error { panic("unexpected write") }
func TestDryFixture(t *testing.T) {
	b, e := os.ReadFile("../testdata/snapshot.json")
	if e != nil {
		t.Fatal(e)
	}
	s, e := snapshot.Decode(b)
	if e != nil {
		t.Fatal(e)
	}
	if got := recovery.Run(context.Background(), s, missing{}, true, true, nil, io.Discard); got != 0 {
		t.Fatal(got)
	}
}

func TestLegacyFixtureOutcomes(t *testing.T) {
	data, err := os.ReadFile("../testdata/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	s, err := snapshot.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	expectedData, err := os.ReadFile("../testdata/expected.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]struct {
		Status int    `json:"status"`
		Stdout string `json:"stdout"`
	}
	if err = json.Unmarshal(expectedData, &expected); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, input string
		dry         bool
	}{{"dry_missing", "", true}, {"recover_skip", strings.Repeat("s\n", 7), false}, {"recover_quit", "q\n", false}, {"recover_eof", "", false}} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			code := recovery.Run(context.Background(), s, missing{}, true, tc.dry, strings.NewReader(tc.input), &out)
			want := expected[tc.name]
			if code != want.Status || out.String() != want.Stdout {
				t.Errorf("status %d want %d\noutput: %q\nwant: %q", code, want.Status, out.String(), want.Stdout)
			}
		})
	}
}

type memoryBackend struct {
	value         snapshot.Value
	present       bool
	reads, writes int
	fail          bool
	syncs         []bool
}

func (m *memoryBackend) Read(_, _, _ string, sync bool) (snapshot.Value, bool, error) {
	m.reads++
	m.syncs = append(m.syncs, sync)
	return m.value, m.present, nil
}
func (m *memoryBackend) Write(_, _, _ string, v snapshot.Value) error {
	m.writes++
	if m.fail {
		return errors.New("failed")
	}
	m.value = v
	m.present = true
	return nil
}
func TestRecoveryWriteRetryAndPreview(t *testing.T) {
	s := snapshot.Snapshot{Complete: true, Entries: []snapshot.Entry{{Scope: "current-host", Domain: "example.synthetic", Key: "test", Value: snapshot.Value{Type: "bool", Value: json.RawMessage(`true`)}}}}
	b := &memoryBackend{}
	var out bytes.Buffer
	if code := recovery.Run(context.Background(), s, b, true, true, nil, &out); code != 0 || b.writes != 0 || len(b.syncs) != 1 || b.syncs[0] {
		t.Fatalf("preview: code=%d backend=%+v", code, b)
	}
	b.fail = true
	out.Reset()
	if code := recovery.Run(context.Background(), s, b, true, false, strings.NewReader("u\n"), &out); code != 1 || b.present {
		t.Fatalf("failure code=%d backend=%+v", code, b)
	}
	b.fail = false
	out.Reset()
	if code := recovery.Run(context.Background(), s, b, true, false, strings.NewReader("u\n"), &out); code != 0 || !b.present {
		t.Fatalf("write code=%d backend=%+v", code, b)
	}
	writes := b.writes
	out.Reset()
	if code := recovery.Run(context.Background(), s, b, true, false, strings.NewReader(""), &out); code != 0 || b.writes != writes || !strings.Contains(out.String(), "matching: 1") {
		t.Fatalf("retry code=%d output=%q", code, out.String())
	}
}

func TestExcludedSummaryMatchesLegacy(t *testing.T) {
	s := snapshot.Snapshot{Complete: true, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "example.synthetic", Key: "lastLaunch", Value: snapshot.Value{Type: "bool", Value: json.RawMessage(`true`)}}}}
	var out bytes.Buffer
	code := recovery.Run(context.Background(), s, missing{}, false, true, nil, &out)
	if code != 0 || !strings.Contains(out.String(), "excluded: 1 (state-key: 1)\n") {
		t.Fatalf("code=%d output=%q", code, out.String())
	}
}

type notifyingReader struct {
	io.Reader
	started chan struct{}
}

func (r notifyingReader) Read(p []byte) (int, error) { close(r.started); return r.Reader.Read(p) }

func TestCancellationInterruptsPendingPrompt(t *testing.T) {
	s := snapshot.Snapshot{Complete: true, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "example.synthetic", Key: "test", Value: snapshot.Value{Type: "bool", Value: json.RawMessage(`true`)}}}}
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	started := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- recovery.Run(ctx, s, missing{}, true, false, notifyingReader{reader, started}, io.Discard)
	}()
	<-started
	cancel()
	select {
	case code := <-done:
		if code != 130 {
			t.Fatal(code)
		}
	case <-time.After(time.Second):
		t.Fatal("prompt did not stop on cancellation")
	}
}

func TestEquivalentValuesAreNotPrompted(t *testing.T) {
	for _, tc := range []struct{ kind, saved, current string }{{"float", "1.0", "1"}, {"date", `"2025-01-02T03:04:05Z"`, `"2025-01-02T04:04:05+01:00"`}, {"array", `[{"type":"float","value":1.0}]`, `[{"type":"float","value":1}]`}} {
		t.Run(tc.kind, func(t *testing.T) {
			s := snapshot.Snapshot{Complete: true, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "example.synthetic", Key: "test", Value: snapshot.Value{Type: tc.kind, Value: json.RawMessage(tc.saved)}}}}
			b := &memoryBackend{present: true, value: snapshot.Value{Type: tc.kind, Value: json.RawMessage(tc.current)}}
			var out bytes.Buffer
			code := recovery.Run(context.Background(), s, b, true, false, strings.NewReader(""), &out)
			if code != 0 || !strings.Contains(out.String(), "matching: 1") {
				t.Fatalf("code=%d output=%q", code, out.String())
			}
		})
	}
}

func TestAdjacentLargeIntegersDiffer(t *testing.T) {
	s := snapshot.Snapshot{Complete: true, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "example.synthetic", Key: "test", Value: snapshot.Value{Type: "int", Value: json.RawMessage(`18446744073709551615`)}}}}
	b := &memoryBackend{present: true, value: snapshot.Value{Type: "int", Value: json.RawMessage(`18446744073709551614`)}}
	var out bytes.Buffer
	if code := recovery.Run(context.Background(), s, b, true, true, nil, &out); code != 0 || !strings.Contains(out.String(), "modified: 1") {
		t.Fatalf("code=%d output=%q", code, out.String())
	}
}

type cancellingBackend struct{ cancel context.CancelFunc }

func (b cancellingBackend) Read(string, string, string, bool) (snapshot.Value, bool, error) {
	b.cancel()
	return snapshot.Value{}, false, nil
}
func (b cancellingBackend) Write(string, string, string, snapshot.Value) error { return nil }
func TestCancellationDuringFinalRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := snapshot.Snapshot{Complete: true, Entries: []snapshot.Entry{{Scope: "any-host", Domain: "example.synthetic", Key: "test", Value: snapshot.Value{Type: "bool", Value: json.RawMessage(`true`)}}}}
	var out bytes.Buffer
	if code := recovery.Run(ctx, s, cancellingBackend{cancel}, true, true, nil, &out); code != 130 {
		t.Fatalf("code=%d output=%q", code, out.String())
	}
}

type scriptedBackend struct {
	values   map[string]snapshot.Value
	reads    map[string]int
	writes   []string
	fail     string
	change   bool
	cancel   context.CancelFunc
	cancelAt string
}

func (b *scriptedBackend) Read(_, _, key string, sync bool) (snapshot.Value, bool, error) {
	if !sync {
		panic("interactive read did not synchronize")
	}
	b.reads[key]++
	if b.change && b.reads[key] == 2 {
		b.values[key] = snapshot.Value{Type: "int", Value: json.RawMessage(`2`)}
	}
	if b.cancelAt == "readback" && b.reads[key] == 3 {
		b.cancel()
	}
	v, ok := b.values[key]
	return v, ok, nil
}
func (b *scriptedBackend) Write(_, _, key string, v snapshot.Value) error {
	b.writes = append(b.writes, key)
	if b.cancelAt == "write" {
		b.cancel()
	}
	if key == b.fail {
		return errors.New("synchronization failed")
	}
	b.values[key] = v
	return nil
}
func syntheticEntries(keys ...string) snapshot.Snapshot {
	s := snapshot.Snapshot{Complete: true}
	for _, k := range keys {
		s.Entries = append(s.Entries, snapshot.Entry{Scope: "current-host", Domain: "example.synthetic", Key: k, Value: snapshot.Value{Type: "int", Value: json.RawMessage(`3`)}})
	}
	return s
}
func TestChangedDuringApprovalReprompts(t *testing.T) {
	b := &scriptedBackend{values: map[string]snapshot.Value{"a": {Type: "int", Value: json.RawMessage(`1`)}}, reads: map[string]int{}, change: true}
	var out bytes.Buffer
	code := recovery.Run(context.Background(), syntheticEntries("a"), b, true, false, strings.NewReader("u\nu\n"), &out)
	if code != 0 || len(b.writes) != 1 || b.reads["a"] != 4 || !strings.Contains(out.String(), "Setting changed since the prompt; comparing again.") {
		t.Fatalf("code=%d backend=%+v output=%q", code, b, out.String())
	}
}
func TestPartialFailureRetry(t *testing.T) {
	b := &scriptedBackend{values: map[string]snapshot.Value{}, reads: map[string]int{}, fail: "b"}
	var out bytes.Buffer
	s := syntheticEntries("a", "b")
	code := recovery.Run(context.Background(), s, b, true, false, strings.NewReader("u\nu\n"), &out)
	if code != 1 || len(b.writes) != 2 || len(b.values) != 1 || !strings.Contains(out.String(), "updated: 1") || !strings.Contains(out.String(), "failed: 1") {
		t.Fatalf("code=%d backend=%+v output=%q", code, b, out.String())
	}
	b.fail = ""
	b.writes = nil
	out.Reset()
	code = recovery.Run(context.Background(), s, b, true, false, strings.NewReader("u\n"), &out)
	if code != 0 || len(b.writes) != 1 || b.writes[0] != "b" || !strings.Contains(out.String(), "matching: 1, updated: 1") {
		t.Fatalf("retry code=%d backend=%+v output=%q", code, b, out.String())
	}
}
func TestCancellationDuringFinalWriteOrReadback(t *testing.T) {
	for _, at := range []string{"write", "readback"} {
		t.Run(at, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			b := &scriptedBackend{values: map[string]snapshot.Value{}, reads: map[string]int{}, cancel: cancel, cancelAt: at}
			var out bytes.Buffer
			code := recovery.Run(ctx, syntheticEntries("a"), b, true, false, strings.NewReader("u\n"), &out)
			if code != 130 || len(b.values) != 1 {
				t.Fatalf("code=%d backend=%+v output=%q", code, b, out.String())
			}
		})
	}
}
func TestCancellationEmptySelection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	if code := recovery.Run(ctx, syntheticEntries(), missing{}, true, false, strings.NewReader(""), &out); code != 130 {
		t.Fatalf("code=%d output=%q", code, out.String())
	}
}
