package snapshot

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var invalid = errors.New("invalid snapshot data")

// parse rejects duplicate object keys before decoding into wire types.
func parse(data []byte) (any, error) {
	if !utf8.Valid(data) || !validSurrogates(data) {
		return nil, invalid
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var node func() (any, error)
	node = func() (any, error) {
		t, e := d.Token()
		if e != nil {
			return nil, e
		}
		switch x := t.(type) {
		case json.Delim:
			switch x {
			case '{':
				m := map[string]any{}
				for d.More() {
					k, e := d.Token()
					if e != nil {
						return nil, e
					}
					s, ok := k.(string)
					if !ok {
						return nil, invalid
					}
					if _, ok = m[s]; ok {
						return nil, invalid
					}
					v, e := node()
					if e != nil {
						return nil, e
					}
					m[s] = v
				}
				_, e = d.Token()
				return m, e
			case '[':
				a := []any{}
				for d.More() {
					v, e := node()
					if e != nil {
						return nil, e
					}
					a = append(a, v)
				}
				_, e = d.Token()
				return a, e
			}
			return nil, invalid
		default:
			return x, nil
		}
	}
	v, e := node()
	if e != nil {
		return nil, e
	}
	if _, e = d.Token(); e != io.EOF {
		return nil, invalid
	}
	return v, nil
}
func object(v any, fields ...string) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	if !ok || len(m) != len(fields) {
		return nil, false
	}
	for _, f := range fields {
		if _, ok = m[f]; !ok {
			return nil, false
		}
	}
	return m, true
}
func str(v any, nonempty bool) bool {
	s, ok := v.(string)
	return ok && (!nonempty || s != "") && !strings.ContainsRune(s, 0)
}
func scope(v any) bool { return v == "any-host" || v == "current-host" }
func identity(m map[string]any) bool {
	return scope(m["scope"]) && str(m["domain"], true) && str(m["key"], false) && m["domain"] != ".GlobalPreferences" && m["domain"] != "kCFPreferencesAnyApplication"
}
func version(v any) bool { return v == json.Number("1") }
func date(v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	_, e := time.Parse(time.RFC3339Nano, s)
	return e == nil
}
func value(v any) bool {
	m, ok := object(v, "type", "value")
	if !ok {
		return false
	}
	x := m["value"]
	switch m["type"] {
	case "bool":
		_, ok = x.(bool)
		return ok
	case "string":
		_, ok := x.(string)
		return ok
	case "data":
		s, ok := x.(string)
		if !ok {
			return false
		}
		if strings.ContainsAny(s, "\r\n") {
			return false
		}
		_, e := base64.StdEncoding.Strict().DecodeString(s)
		return e == nil
	case "date":
		return date(x)
	case "int":
		n, ok := x.(json.Number)
		if !ok {
			return false
		}
		z, ok := new(big.Int).SetString(string(n), 10)
		if !ok {
			return false
		}
		lo := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 63))
		hi := new(big.Int).Lsh(big.NewInt(1), 64)
		return z.Cmp(lo) >= 0 && z.Cmp(hi) < 0
	case "float":
		if s, ok := x.(string); ok {
			return s == "nan" || s == "+inf" || s == "-inf"
		}
		return finite(x)
	case "absolute-date":
		n, ok := x.(json.Number)
		if !ok || !strings.ContainsAny(string(n), ".eE") || !finite(x) {
			return false
		}
		f, _ := n.Float64()
		return f < -63113904000 || f >= 252423993600
	case "array":
		a, ok := x.([]any)
		if !ok {
			return false
		}
		for _, v := range a {
			if !value(v) {
				return false
			}
		}
		return true
	case "dict":
		d, ok := x.(map[string]any)
		if !ok {
			return false
		}
		for _, v := range d {
			if !value(v) {
				return false
			}
		}
		return true
	}
	return false
}
func finite(v any) bool {
	n, ok := v.(json.Number)
	if !ok {
		return false
	}
	f, e := n.Float64()
	return e == nil && !math.IsInf(f, 0) && !math.IsNaN(f)
}
func validErrors(v any) bool {
	a, ok := v.([]any)
	if !ok {
		return false
	}
	for _, x := range a {
		m, ok := object(x, "scope", "domain", "message")
		if !ok || !scope(m["scope"]) || !str(m["domain"], true) || !str(m["message"], true) {
			return false
		}
	}
	return true
}
func decode(data []byte, target any, validate func(any) bool) error {
	v, e := parse(data)
	if e != nil || !validate(v) {
		return invalid
	}
	if e = json.Unmarshal(data, target); e != nil {
		return fmt.Errorf("%w: %v", invalid, e)
	}
	return nil
}

// Decode validates an entire version 1 snapshot before returning its wire representation.
func Decode(data []byte) (Snapshot, error) {
	var result Snapshot
	e := decode(data, &result, func(v any) bool {
		m, ok := object(v, "version", "created_at", "source", "complete", "errors", "entries")
		if !ok || !version(m["version"]) || !date(m["created_at"]) || !validErrors(m["errors"]) {
			return false
		}
		s, ok := object(m["source"], "macos", "host")
		if !ok || !str(s["macos"], true) || !str(s["host"], true) {
			return false
		}
		complete, ok := m["complete"].(bool)
		if !ok || complete != (len(m["errors"].([]any)) == 0) {
			return false
		}
		entries, ok := m["entries"].([]any)
		if !ok {
			return false
		}
		seen := map[[3]string]bool{}
		for _, v := range entries {
			e, ok := object(v, "scope", "domain", "key", "value")
			if !ok || !identity(e) || !value(e["value"]) {
				return false
			}
			id := [3]string{e["scope"].(string), e["domain"].(string), e["key"].(string)}
			if seen[id] {
				return false
			}
			seen[id] = true
		}
		return true
	})
	return result, e
}

// DecodeIndex validates version 1 directory index metadata.
func DecodeIndex(data []byte) (Index, error) {
	var result Index
	e := decode(data, &result, func(v any) bool {
		m, ok := object(v, "version", "files")
		if !ok || !version(m["version"]) {
			return false
		}
		files, ok := m["files"].(map[string]any)
		if !ok {
			return false
		}
		seen := map[string]bool{}
		for k, v := range files {
			s, ok := v.(string)
			if !ok || (k != "__native__" && !strings.HasPrefix(k, "domain:")) || !regexp.MustCompile(`^[A-Za-z0-9_%.-]+\.json$`).MatchString(s) || strings.HasPrefix(s, ".") || seen[strings.ToLower(s)] {
				return false
			}
			seen[strings.ToLower(s)] = true
		}
		return true
	})
	return result, e
}

// DecodeExclusions validates version 1 exclusion metadata.
func DecodeExclusions(data []byte) (Exclusions, error) {
	var result Exclusions
	e := decode(data, &result, func(v any) bool {
		m, ok := object(v, "version", "exclusions", "errors")
		if !ok || !version(m["version"]) || !validErrors(m["errors"]) {
			return false
		}
		a, ok := m["exclusions"].([]any)
		if !ok {
			return false
		}
		for _, v := range a {
			x, ok := object(v, "scope", "domain", "key", "reason")
			if !ok || !scope(x["scope"]) || !str(x["domain"], true) || !str(x["key"], false) || !str(x["reason"], true) {
				return false
			}
		}
		return true
	})
	return result, e
}

// EqualValues compares typed values by their preference semantics.
func EqualValues(a, b Value) bool {
	if a.Type != b.Type {
		return false
	}
	var av, bv any
	da := json.NewDecoder(bytes.NewReader(a.Value))
	da.UseNumber()
	db := json.NewDecoder(bytes.NewReader(b.Value))
	db.UseNumber()
	if da.Decode(&av) != nil || db.Decode(&bv) != nil {
		return false
	}
	return equalValue(a.Type, av, bv)
}
func equalValue(kind string, a, b any) bool {
	switch kind {
	case "float", "absolute-date":
		x, xok := a.(json.Number)
		y, yok := b.(json.Number)
		if xok && yok {
			xf, xe := x.Float64()
			yf, ye := y.Float64()
			return xe == nil && ye == nil && xf == yf
		}
		return reflect.DeepEqual(a, b)
	case "int":
		x, xok := a.(json.Number)
		y, yok := b.(json.Number)
		if !xok || !yok {
			return false
		}
		xi, xok := new(big.Int).SetString(string(x), 10)
		yi, yok := new(big.Int).SetString(string(y), 10)
		return xok && yok && xi.Cmp(yi) == 0
	case "date":
		x, xok := a.(string)
		y, yok := b.(string)
		if !xok || !yok {
			return false
		}
		xt, xe := time.Parse(time.RFC3339Nano, x)
		yt, ye := time.Parse(time.RFC3339Nano, y)
		return xe == nil && ye == nil && xt.Equal(yt)
	case "data":
		x, xok := a.(string)
		y, yok := b.(string)
		if !xok || !yok {
			return false
		}
		xb, xe := base64.StdEncoding.DecodeString(x)
		yb, ye := base64.StdEncoding.DecodeString(y)
		return xe == nil && ye == nil && bytes.Equal(xb, yb)
	case "array":
		x, xok := a.([]any)
		y, yok := b.([]any)
		if !xok || !yok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !equalNode(x[i], y[i]) {
				return false
			}
		}
		return true
	case "dict":
		x, xok := a.(map[string]any)
		y, yok := b.(map[string]any)
		if !xok || !yok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			other, ok := y[k]
			if !ok || !equalNode(v, other) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(a, b)
	}
}
func equalNode(a, b any) bool {
	x, xok := a.(map[string]any)
	y, yok := b.(map[string]any)
	if !xok || !yok || len(x) != 2 || len(y) != 2 {
		return false
	}
	kind, ok := x["type"].(string)
	if !ok || y["type"] != kind {
		return false
	}
	return equalValue(kind, x["value"], y["value"])
}

func validSurrogates(data []byte) bool {
	in := false
	for i := 0; i < len(data); i++ {
		if !in {
			if data[i] == '"' {
				in = true
			}
			continue
		}
		if data[i] == '"' {
			in = false
			continue
		}
		if data[i] != '\\' {
			continue
		}
		i++
		if i >= len(data) {
			return false
		}
		if data[i] != 'u' {
			continue
		}
		if i+4 >= len(data) {
			return false
		}
		n, e := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
		if e != nil {
			return false
		}
		i += 4
		if n >= 0xdc00 && n <= 0xdfff {
			return false
		}
		if n >= 0xd800 && n <= 0xdbff {
			if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
				return false
			}
			lo, e := strconv.ParseUint(string(data[i+3:i+7]), 16, 16)
			if e != nil || lo < 0xdc00 || lo > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return true
}
