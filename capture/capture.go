// Package capture collects split version 1 snapshots through a preferences backend.
package capture

import (
	"github.com/d1ys3nk0/msm/filter"
	"github.com/d1ys3nk0/msm/snapshot"
	"sort"
)

const Native = "__native__"

type Backend interface {
	Domains(string) ([]string, error)
	Keys(string, string) ([]string, error)
	Read(string, string, string, bool) (snapshot.Value, bool, error)
}
type Result struct {
	Snapshots         map[string]snapshot.Snapshot
	Errors            []snapshot.CaptureError
	Exclusions        []snapshot.Exclusion
	DiscoveryComplete bool
}

// Split captures both host scopes without exposing backend errors or values in reports.
func Split(backend Backend, all bool, source snapshot.Source, created string) Result {
	r := Result{Snapshots: map[string]snapshot.Snapshot{}, Errors: []snapshot.CaptureError{}, Exclusions: []snapshot.Exclusion{}, DiscoveryComplete: true}
	document := func(name string) snapshot.Snapshot {
		if d, ok := r.Snapshots[name]; ok {
			return d
		}
		return snapshot.Snapshot{Version: 1, CreatedAt: created, Source: source, Complete: true, Errors: []snapshot.CaptureError{}, Entries: []snapshot.Entry{}}
	}
	failure := func(scope, domain, message string, names ...string) {
		e := snapshot.CaptureError{Scope: scope, Domain: domain, Message: message}
		r.Errors = append(r.Errors, e)
		for _, name := range names {
			d := document(name)
			d.Complete = false
			d.Errors = append(d.Errors, e)
			r.Snapshots[name] = d
		}
	}
	r.Snapshots[Native] = document(Native)
	for _, scope := range []string{"any-host", "current-host"} {
		domains, err := backend.Domains(scope)
		if err != nil {
			r.DiscoveryComplete = false
			domains = nil
			failure(scope, "*", "Cannot enumerate preference domains", Native)
		}
		domains = unique(append(domains, "NSGlobalDomain"))
		for _, domain := range domains {
			name := "domain:" + domain
			r.Snapshots[name] = document(name)
			keys, err := backend.Keys(scope, domain)
			if err != nil {
				names := []string{name}
				if filter.HasNativeDomain(domain) {
					names = append(names, Native)
				}
				failure(scope, domain, "Cannot enumerate preference keys", names...)
				continue
			}
			for _, key := range unique(keys) {
				target := name
				if filter.Native(domain, key) {
					target = Native
				}
				e := snapshot.Entry{Scope: scope, Domain: domain, Key: key}
				// Explicit exclusions do not require reading potentially sensitive values.
				if filter.Reason(e, all) == "explicit-exclude" {
					r.Exclusions = append(r.Exclusions, snapshot.Exclusion{Scope: scope, Domain: domain, Key: key, Reason: "explicit-exclude"})
					continue
				}
				value, found, err := backend.Read(scope, domain, key, false)
				if err != nil {
					failure(scope, domain, "Cannot read or encode preference key", target)
					continue
				}
				if !found {
					continue
				}
				e.Value = value
				if reason := filter.Reason(e, all); reason != "" {
					r.Exclusions = append(r.Exclusions, snapshot.Exclusion{Scope: scope, Domain: domain, Key: key, Reason: reason})
					continue
				}
				d := document(target)
				d.Entries = append(d.Entries, e)
				r.Snapshots[target] = d
			}
		}
	}
	for name, d := range r.Snapshots {
		for _, e := range r.Errors {
			if e.Domain == "*" {
				found := false
				for _, de := range d.Errors {
					if de == e {
						found = true
					}
				}
				if !found {
					d.Complete = false
					d.Errors = append(d.Errors, e)
				}
			}
		}
		sort.Slice(d.Entries, func(i, j int) bool {
			a, b := d.Entries[i], d.Entries[j]
			if a.Scope != b.Scope {
				return a.Scope < b.Scope
			}
			if a.Domain != b.Domain {
				return a.Domain < b.Domain
			}
			return a.Key < b.Key
		})
		r.Snapshots[name] = d
	}
	return r
}
func unique(in []string) []string {
	m := map[string]bool{}
	for _, v := range in {
		m[v] = true
	}
	out := make([]string, 0, len(m))
	for v := range m {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}
