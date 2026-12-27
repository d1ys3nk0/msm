// Package snapshot defines the version 1 JSON wire shapes shared by capture and recovery.
// Untrusted input must be validated before use; these types alone do not validate it.
package snapshot

import "encoding/json"

type Snapshot struct {
	Version   int            `json:"version"`
	CreatedAt string         `json:"created_at"`
	Source    Source         `json:"source"`
	Complete  bool           `json:"complete"`
	Errors    []CaptureError `json:"errors"`
	Entries   []Entry        `json:"entries"`
}
type Source struct {
	MacOS string `json:"macos"`
	Host  string `json:"host"`
}
type CaptureError struct {
	Scope   string `json:"scope"`
	Domain  string `json:"domain"`
	Message string `json:"message"`
}
type Entry struct {
	Scope  string `json:"scope"`
	Domain string `json:"domain"`
	Key    string `json:"key"`
	Value  Value  `json:"value"`
}

// Value's raw payload preserves the wire representation, including large integers.
type Value struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}
type Index struct {
	Version int               `json:"version"`
	Files   map[string]string `json:"files"`
}
type Exclusion struct {
	Scope  string `json:"scope"`
	Domain string `json:"domain"`
	Key    string `json:"key"`
	Reason string `json:"reason"`
}
type Exclusions struct {
	Version    int            `json:"version"`
	Exclusions []Exclusion    `json:"exclusions"`
	Errors     []CaptureError `json:"errors"`
}
