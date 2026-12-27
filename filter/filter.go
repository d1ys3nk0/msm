// Package filter implements the shared capture and recovery selection policy.
package filter

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/d1ys3nk0/msm/snapshot"
)

//go:embed app-filters.json
var policyJSON []byte

//go:embed native-settings.json
var nativeJSON []byte
var policy struct {
	Generic struct {
		Max      int      `json:"max_json_bytes"`
		Patterns []string `json:"exclude_key_patterns"`
	} `json:"generic"`
	Domains map[string]struct{ Include, Exclude []string } `json:"domains"`
}
var native struct {
	Domains map[string][]string `json:"domains"`
}
var patterns []*regexp.Regexp
var lifecycle = regexp.MustCompile(`(?i)migrat(?:e|ion)|timestamp|last(?:launch|sync|opened|used|run|seen|check|update)|window(?:frame|bounds|state)|^NSWindow Frame|^NSNav|^NSToolbar|toolbar(?:state|configuration)|navigation(?:history|state)`)
var normalizedLifecycle = regexp.MustCompile(`(?i)\b(?:last (?:launch|sync|opened|used|run|seen|check|update)|startup|boot|migration|timestamp)\b|\bcloud kit.*\b(?:progress|available records)\b`)
var acronym = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
var camel = regexp.MustCompile(`([a-z0-9])([A-Z])`)
var nonword = regexp.MustCompile(`[^a-zA-Z0-9]+`)
var opaqueDomain = regexp.MustCompile(`^(?:com\.amplitude\.storage\.amplitude-swift-(?:identify-|storage-)?[0-9a-f]{32}(?:-\$default_instance)?|com\.telemetrydeck\.[0-9a-f]{12})$`)

func init() {
	if json.Unmarshal(policyJSON, &policy) != nil || json.Unmarshal(nativeJSON, &native) != nil {
		panic("invalid embedded filter policy")
	}
	for _, p := range policy.Generic.Patterns {
		patterns = append(patterns, regexp.MustCompile("(?i)"+p))
	}
}
func matches(patterns []string, key string) bool {
	for _, p := range patterns {
		if regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(p), `\*`, ".*") + "$").MatchString(key) {
			return true
		}
	}
	return false
}

// Native reports whether a setting belongs to the curated native snapshot.
func Native(domain, key string) bool {
	return matches(native.Domains[domain], key) || domain == "NSGlobalDomain" && key == "NSUserKeyEquivalents"
}

// Reason returns the reason a validated entry is excluded, or an empty string.
func Reason(e snapshot.Entry, all bool) string {
	if all {
		return ""
	}
	rules := policy.Domains[e.Domain]
	if matches(rules.Exclude, e.Key) || opaqueDomain.MatchString(e.Domain) {
		return "explicit-exclude"
	}
	if Native(e.Domain, e.Key) || matches(rules.Include, e.Key) || e.Key == "NSUserKeyEquivalents" {
		return ""
	}
	if containsBinary(e.Value) {
		return "binary-value"
	}
	if len(canonicalValue(e.Value)) > policy.Generic.Max {
		return "large-value"
	}

	if state(e.Key, e.Value) {
		return "state-key"
	}
	return ""
}
func containsBinary(v snapshot.Value) bool {
	if v.Type == "data" {
		return true
	}
	switch v.Type {
	case "array":
		var a []snapshot.Value
		_ = json.Unmarshal(v.Value, &a)
		for _, x := range a {
			if containsBinary(x) {
				return true
			}
		}
	case "dict":
		var m map[string]snapshot.Value
		_ = json.Unmarshal(v.Value, &m)
		for _, x := range m {
			if containsBinary(x) {
				return true
			}
		}
	}
	return false
}
func state(key string, v snapshot.Value) bool {
	words := acronym.ReplaceAllString(key, "$1 $2")
	words = camel.ReplaceAllString(words, "$1 $2")
	words = strings.ToLower(strings.TrimSpace(nonword.ReplaceAllString(words, " ")))
	matched := false
	for _, p := range patterns {
		if p.MatchString(key) || p.MatchString(words) {
			matched = true
			break
		}
	}
	if v.Type == "bool" {
		return matched && (lifecycle.MatchString(key) || normalizedLifecycle.MatchString(words))
	}
	if matched {
		return true
	}
	switch v.Type {
	case "array":
		var a []snapshot.Value
		_ = json.Unmarshal(v.Value, &a)
		for _, x := range a {
			if state("", x) {
				return true
			}
		}
	case "dict":
		var m map[string]snapshot.Value
		_ = json.Unmarshal(v.Value, &m)
		for k, x := range m {
			if state(k, x) {
				return true
			}
		}
	}
	return false
}

// HasNativeDomain reports whether enumeration failures can affect curated keys.
func HasNativeDomain(domain string) bool { return len(native.Domains[domain]) != 0 }

// canonicalValue models Python's compact UTF-8 encoding of decoded typed values.
func canonicalValue(v snapshot.Value) string {
	var b strings.Builder
	b.WriteString(`{"type":`)
	writeJSONString(&b, v.Type)
	b.WriteString(`,"value":`)
	switch v.Type {
	case "array":
		var values []snapshot.Value
		_ = json.Unmarshal(v.Value, &values)
		b.WriteByte('[')
		for i, x := range values {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(canonicalValue(x))
		}
		b.WriteByte(']')
	case "dict":
		var values map[string]snapshot.Value
		_ = json.Unmarshal(v.Value, &values)
		keys := make([]string, 0, len(values))
		for k := range values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONString(&b, k)
			b.WriteByte(':')
			b.WriteString(canonicalValue(values[k]))
		}
		b.WriteByte('}')
	case "string", "data":
		var text string
		_ = json.Unmarshal(v.Value, &text)
		writeJSONString(&b, text)
	case "date":
		var text string
		_ = json.Unmarshal(v.Value, &text)
		if d, err := time.Parse(time.RFC3339Nano, text); err == nil {
			d = d.UTC()
			text = d.Format("2006-01-02T15:04:05")
			if us := d.Nanosecond() / 1000; us != 0 {
				text += fmt.Sprintf(".%06d", us)
			}
			text += "Z"
		}
		writeJSONString(&b, text)
	case "float":
		var text string
		if json.Unmarshal(v.Value, &text) == nil {
			writeJSONString(&b, text)
		} else {
			n, _ := strconv.ParseFloat(string(v.Value), 64)
			b.WriteString(pythonFloat(n))
		}
	case "absolute-date":
		n, _ := strconv.ParseFloat(string(v.Value), 64)
		b.WriteString(pythonFloat(n))
	default:
		b.Write(v.Value)
	}
	b.WriteByte('}')
	return b.String()
}
func pythonFloat(n float64) string {
	abs := math.Abs(n)
	format := byte('e')
	if abs == 0 || abs >= 1e-4 && abs < 1e16 {
		format = 'f'
	}
	s := strconv.FormatFloat(n, format, -1, 64)
	if format == 'f' && !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}
func writeJSONString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}
