package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"syscall"
	"unsafe"

	"github.com/d1ys3nk0/msm/preferences"
	"github.com/d1ys3nk0/msm/recovery"
	"github.com/d1ys3nk0/msm/snapshot"
)

func privateInfo(info os.FileInfo, dir bool) bool {
	if info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return false
	}
	if dir != info.IsDir() || (!dir && !info.Mode().IsRegular()) {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Getuid()
}
func readInRoot(root *os.Root, name string, private bool) ([]byte, error) {
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() || (private && !privateInfo(before, false)) {
		return nil, fmt.Errorf("invalid snapshot file")
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || (private && !privateInfo(after, false)) || !os.SameFile(before, after) {
		return nil, fmt.Errorf("snapshot file changed")
	}
	return io.ReadAll(f)
}
func readPrivate(path string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readInRoot(root, filepath.Base(path), false)
}
func isTerminal(f *os.File) bool {
	var state [256]byte
	request := uintptr(0x5401)
	if runtime.GOOS == "darwin" {
		request = 0x40487413
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), request, uintptr(unsafe.Pointer(&state[0])))
	return errno == 0
}
func loadSnapshot(path string) (snapshot.Snapshot, error) {
	info, e := os.Lstat(path)
	if e != nil {
		return snapshot.Snapshot{}, e
	}
	if !info.IsDir() {
		data, e := readPrivate(path)
		if e != nil {
			return snapshot.Snapshot{}, e
		}
		return snapshot.Decode(data)
	}
	if !privateInfo(info, true) {
		return snapshot.Snapshot{}, fmt.Errorf("invalid snapshot directory")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return snapshot.Snapshot{}, err
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil || !privateInfo(opened, true) || !os.SameFile(info, opened) {
		return snapshot.Snapshot{}, fmt.Errorf("snapshot directory changed")
	}
	read := func(name string) ([]byte, error) { return readInRoot(root, name, true) }
	data, e := read(".msm-index.json")
	if e != nil {
		return snapshot.Snapshot{}, e
	}
	idx, e := snapshot.DecodeIndex(data)
	if e != nil {
		return snapshot.Snapshot{}, e
	}
	data, e = read(".msm-exclusions.json")
	if e != nil {
		return snapshot.Snapshot{}, e
	}
	meta, e := snapshot.DecodeExclusions(data)
	if e != nil {
		return snapshot.Snapshot{}, e
	}
	if len(idx.Files) == 0 {
		return snapshot.Snapshot{}, fmt.Errorf("empty index")
	}
	keys := make([]string, 0, len(idx.Files))
	for k := range idx.Files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var result snapshot.Snapshot
	seen := map[[3]string]bool{}
	for i, k := range keys {
		data, e = read(idx.Files[k])
		if e != nil {
			return result, e
		}
		s, err := snapshot.Decode(data)
		if err != nil {
			return result, err
		}
		if i == 0 {
			result = s
			result.Entries = nil
			result.Errors = nil
		}
		for _, entry := range s.Entries {
			id := [3]string{entry.Scope, entry.Domain, entry.Key}
			if seen[id] {
				return result, fmt.Errorf("duplicate preference")
			}
			seen[id] = true
			result.Entries = append(result.Entries, entry)
		}
		result.Errors = append(result.Errors, s.Errors...)
		if s.CreatedAt > result.CreatedAt {
			result.CreatedAt = s.CreatedAt
		}
	}
	for _, item := range meta.Errors {
		found := false
		for _, existing := range result.Errors {
			if item == existing {
				found = true
				break
			}
		}
		if !found {
			result.Errors = append(result.Errors, item)
		}
	}
	result.Complete = len(result.Errors) == 0
	return result, nil
}
func recoverSnapshot(ctx context.Context, path string, all, dry bool, in io.Reader, out, errOut io.Writer) (code int) {
	defer func() {
		if ctx.Err() != nil {
			code = 130
		}
	}()
	if ctx.Err() != nil {
		return 130
	}
	s, err := loadSnapshot(path)
	if ctx.Err() != nil {
		return 130
	}
	if err != nil {
		fmt.Fprintln(errOut, "msm: invalid or unreadable snapshot")
		return 1
	}
	if !dry {
		f, ok := in.(*os.File)
		if !ok {
			fmt.Fprintln(errOut, "msm: recovery requires an interactive terminal")
			return 1
		}
		if !isTerminal(f) {
			fmt.Fprintln(errOut, "msm: recovery requires an interactive terminal")
			return 1
		}
	}
	backend, err := preferences.New()
	if ctx.Err() != nil {
		return 130
	}
	if err != nil {
		fmt.Fprintln(errOut, "msm: preference backend unavailable")
		return 1
	}
	code, aborted := recovery.RunOutcome(ctx, s, backend, all, dry, in, out)
	if ctx.Err() != nil {
		return 130
	}
	if !dry && code == 0 {
		if aborted {
			fmt.Fprintln(errOut, "recovery: aborted")
		} else {
			fmt.Fprintln(errOut, "recovery: review complete")
		}
	}
	return code
}
