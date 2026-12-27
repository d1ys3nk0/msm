//go:build !darwin || !cgo

// Package preferences provides access to the current user's macOS preferences.
package preferences

import (
	"errors"
	"github.com/d1ys3nk0/msm/snapshot"
)

var errUnsupported = errors.New("macOS preferences require Darwin with cgo enabled")

type Backend struct{}

func New() (*Backend, error)                           { return nil, errUnsupported }
func (*Backend) Domains(string) ([]string, error)      { return nil, errUnsupported }
func (*Backend) Keys(string, string) ([]string, error) { return nil, errUnsupported }
func (*Backend) Read(string, string, string, bool) (snapshot.Value, bool, error) {
	return snapshot.Value{}, false, errUnsupported
}
func (*Backend) Write(string, string, string, snapshot.Value) error { return errUnsupported }
