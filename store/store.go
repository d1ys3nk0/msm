// Package store publishes owner-private snapshots under coordinated writer locks.
package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/d1ys3nk0/msm/capture"
	"github.com/d1ys3nk0/msm/snapshot"
)

const indexFile = ".msm-index.json"
const exclusionsFile = ".msm-exclusions.json"

type repository struct{ root, gitdir string }
type Locks struct{ files []*os.File }

func (l *Locks) Close() error {
	for i := len(l.files) - 1; i >= 0; i-- {
		_ = syscall.Flock(int(l.files[i].Fd()), syscall.LOCK_UN)
		_ = l.files[i].Close()
	}
	return nil
}
func privateFile(f *os.File, exact bool) error {
	s, e := f.Stat()
	if e != nil {
		return e
	}
	st, ok := s.Sys().(*syscall.Stat_t)
	if !ok || !s.Mode().IsRegular() || int(st.Uid) != os.Getuid() || s.Mode().Perm()&0077 != 0 || exact && s.Mode().Perm() != 0600 {
		return errors.New("expected owner-private regular file")
	}
	return nil
}
func privateDir(path string, create bool) error {
	s, e := os.Lstat(path)
	if os.IsNotExist(e) && create {
		if e = os.Mkdir(path, 0700); e != nil {
			return e
		}
		s, e = os.Lstat(path)
	}
	if e != nil {
		return e
	}
	st, ok := s.Sys().(*syscall.Stat_t)
	if !ok || !s.IsDir() || s.Mode()&os.ModeSymlink != 0 || int(st.Uid) != os.Getuid() || s.Mode().Perm()&0077 != 0 {
		return errors.New("snapshot directory must be owner-private")
	}
	return nil
}
func lockFile(path string) (*os.File, error) {
	fd, e := syscall.Open(path, syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), path)
	if e = privateFile(f, true); e == nil {
		e = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
	}
	if e != nil {
		f.Close()
		return nil, e
	}
	return f, nil
}
func git(dir string, args ...string) ([]byte, error) {
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			c.Env = append(c.Env, entry)
		}
	}
	return c.Output()
}
func findRepo(dir string) (*repository, error) {
	if _, e := exec.LookPath("git"); e != nil {
		return nil, e
	}
	p := dir
	for {
		if _, e := os.Stat(p); e == nil {
			break
		}
		parent := filepath.Dir(p)
		if parent == p {
			return nil, nil
		}
		p = parent
	}
	root, e := git(p, "rev-parse", "--show-toplevel")
	if e != nil {
		if bare, err := git(p, "rev-parse", "--is-bare-repository"); err == nil && strings.TrimSpace(string(bare)) == "true" {
			return nil, errors.New("bare Git repository cannot hold snapshots")
		}
		for current := p; ; current = filepath.Dir(current) {
			if _, err := os.Lstat(filepath.Join(current, ".git")); err == nil {
				return nil, errors.New("cannot verify Git repository")
			} else if !os.IsNotExist(err) {
				return nil, err
			}
			if filepath.Dir(current) == current {
				break
			}
		}
		return nil, nil
	}
	gd, e := git(p, "rev-parse", "--absolute-git-dir")
	if e != nil {
		return nil, e
	}
	return &repository{strings.TrimSpace(string(root)), strings.TrimSpace(string(gd))}, nil
}
func readPrivate(path string) ([]byte, error) {
	fd, e := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	if e = privateFile(f, false); e != nil {
		return nil, e
	}
	return io.ReadAll(f)
}
func protected(repo *repository, dir string, names []string) error {
	key, e := readPrivate(filepath.Join(repo.gitdir, "git-crypt/keys/default"))
	if e != nil {
		return errors.New("repository git-crypt is locked")
	}
	exe, e := exec.LookPath("git-crypt")
	if e != nil {
		return errors.New("git-crypt unavailable")
	}
	required, e := git(repo.root, "config", "--bool", "--get", "filter.git-crypt.required")
	if e != nil || strings.TrimSpace(string(required)) != "true" {
		return errors.New("git-crypt filter must be required")
	}
	for _, op := range []string{"clean", "smudge"} {
		b, e := git(repo.root, "config", "--get", "filter.git-crypt."+op)
		fields := strings.Fields(string(b))
		if e != nil || len(fields) != 2 || fields[1] != op {
			return errors.New("unsafe git-crypt filter")
		}
		command := strings.Trim(fields[0], "\"'")
		if command != "git-crypt" {
			a, _ := filepath.EvalSymlinks(command)
			b, _ := filepath.EvalSymlinks(exe)
			if !filepath.IsAbs(command) || a != b {
				return errors.New("unsafe git-crypt executable")
			}
		}
	}
	c := exec.Command(exe, "export-key", "-")
	c.Dir = repo.root
	exported, e := c.Output()
	if e != nil || !bytes.Equal(exported, key) {
		return errors.New("git-crypt key mismatch")
	}
	return attributes(repo, dir, names)
}
func attributes(repo *repository, dir string, names []string) error {
	rel, e := filepath.Rel(repo.root, dir)
	if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return errors.New("destination outside repository")
	}
	paths := make([]string, len(names))
	for i, n := range names {
		paths[i] = filepath.Join(rel, n)
	}
	var attrs []string
	existing := false
	for p := dir; ; p = filepath.Dir(p) {
		rel, e := filepath.Rel(repo.root, filepath.Join(p, ".gitattributes"))
		if e != nil {
			return e
		}
		attrs = append(attrs, rel)
		if _, e = os.Lstat(filepath.Join(p, ".gitattributes")); e == nil {
			existing = true
			if _, e = git(repo.root, "cat-file", "-e", "HEAD:"+filepath.ToSlash(rel)); e != nil {
				return errors.New("uncommitted snapshot attributes")
			}
		}
		if p == repo.root {
			break
		}
		if filepath.Dir(p) == p {
			return errors.New("invalid repository path")
		}
	}
	if !existing {
		return errors.New("snapshot attributes must be committed")
	}
	args := append([]string{"diff", "--quiet", "HEAD", "--"}, attrs...)
	if _, e = git(repo.root, args...); e != nil {
		return errors.New("snapshot attributes differ from HEAD")
	}
	for _, cached := range []bool{false, true} {
		args := []string{"check-attr"}
		if cached {
			args = append(args, "--cached")
		}
		args = append(args, "-z", "filter", "--")
		args = append(args, paths...)
		out, e := git(repo.root, args...)
		if e != nil {
			return e
		}
		parts := bytes.Split(bytes.TrimSuffix(out, []byte{0}), []byte{0})
		if len(parts) != len(paths)*3 {
			return errors.New("invalid attribute result")
		}
		for i := 2; i < len(parts); i += 3 {
			if string(parts[i]) != "git-crypt" {
				return errors.New("snapshot paths require git-crypt")
			}
		}
	}
	return nil
}

// Lock acquires the shared capture lock and, for Git destinations, repository writer locks.
func Lock(dir, lock string) (l *Locks, err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	parent, e := filepath.EvalSymlinks(filepath.Dir(dir))
	if e != nil {
		return nil, e
	}
	dir = filepath.Join(parent, filepath.Base(dir))
	lock, err = filepath.Abs(lock)
	if err != nil {
		return nil, err
	}
	if dir == lock {
		return nil, errors.New("lock and destination must differ")
	}
	l = &Locks{}
	held := l
	defer func() {
		if err != nil {
			held.Close()
		}
	}()
	f, err := lockFile(lock)
	if err != nil {
		return nil, err
	}
	l.files = append(l.files, f)
	repo, err := findRepo(dir)
	if err != nil {
		return nil, err
	}
	if repo != nil {
		for _, n := range []string{"repo-sync.lock", "sfm-sync.lock"} {
			f, err = lockFile(filepath.Join(repo.gitdir, n))
			if err != nil {
				return nil, err
			}
			l.files = append(l.files, f)
		}
		for _, n := range []string{"repo-sync-owned.json", "sfm-owned.json"} {
			if _, e := os.Lstat(filepath.Join(repo.gitdir, n)); !os.IsNotExist(e) {
				return nil, errors.New("unfinished repository ownership journal")
			}
		}
		if err = protected(repo, dir, []string{indexFile, exclusionsFile, ".msm-temp-test", "macos.json"}); err != nil {
			return nil, err
		}
	}
	if err = privateDir(dir, true); err != nil {
		return nil, err
	}
	return l, nil
}
func filename(logical string) (string, error) {
	if logical == capture.Native {
		return "macos.json", nil
	}
	if !strings.HasPrefix(logical, "domain:") || len(logical) == 7 {
		return "", errors.New("invalid logical name")
	}
	var b strings.Builder
	for _, c := range []byte(logical[7:]) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._-", rune(c)) {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	name := b.String()
	if strings.HasPrefix(name, ".") || strings.EqualFold(name, "macos") || len(name) > 180 {
		h := sha256.Sum256([]byte(logical))
		name = strings.TrimLeft(name, ".")
		if len(name) > 130 {
			name = name[:130]
		}
		name = "domain-" + name + "-" + hex.EncodeToString(h[:8])
	}
	return name + ".json", nil
}
func namesFor(s map[string]snapshot.Snapshot) (map[string]string, error) {
	names := map[string]string{}
	groups := map[string][]string{}
	for k := range s {
		n, e := filename(k)
		if e != nil {
			return nil, e
		}
		names[k] = n
		groups[strings.ToLower(n)] = append(groups[strings.ToLower(n)], k)
	}
	for _, g := range groups {
		if len(g) > 1 {
			for _, k := range g {
				h := sha256.Sum256([]byte(k))
				names[k] = strings.TrimSuffix(names[k], ".json") + "-" + hex.EncodeToString(h[:8]) + ".json"
			}
		}
	}
	seen := map[string]bool{}
	for _, n := range names {
		n = strings.ToLower(n)
		if seen[n] {
			return nil, errors.New("ambiguous filenames")
		}
		seen[n] = true
	}
	return names, nil
}
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	e := enc.Encode(v)
	return b.Bytes(), e
}
func atomic(dir, name string, v any, repo *repository) error {
	data, e := marshal(v)
	if e != nil {
		return e
	}
	p := filepath.Join(dir, name)
	if old, e := readPrivate(p); e == nil {
		var a, b any
		da, db := json.NewDecoder(bytes.NewReader(old)), json.NewDecoder(bytes.NewReader(data))
		da.UseNumber()
		db.UseNumber()
		if da.Decode(&a) == nil && db.Decode(&b) == nil {
			x, _ := json.Marshal(a)
			y, _ := json.Marshal(b)
			if bytes.Equal(x, y) {
				return nil
			}
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	f, e := os.CreateTemp(dir, ".msm-temp-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if repo != nil {
		if e = attributes(repo, dir, []string{filepath.Base(tmp)}); e != nil {
			f.Close()
			return e
		}
	}
	if _, e = f.Write(data); e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if _, e = os.Lstat(p); e == nil {
		check, e := readPrivate(p)
		_ = check
		if e != nil {
			return e
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	return os.Rename(tmp, p)
}

type Report struct {
	Written, Unchanged, Removed []string
	Errors                      []snapshot.CaptureError
	Exclusions                  []snapshot.Exclusion
}

// Publish updates healthy snapshots while preserving failed domains and unrelated files.
func Publish(dir string, r capture.Result) (Report, error) {
	return publish(dir, r, atomic)
}

func publish(dir string, r capture.Result, write func(string, string, any, *repository) error) (Report, error) {
	dir, e := filepath.Abs(dir)
	if e != nil {
		return Report{}, e
	}
	parent, e := filepath.EvalSymlinks(filepath.Dir(dir))
	if e != nil {
		return Report{}, e
	}
	dir = filepath.Join(parent, filepath.Base(dir))
	report := Report{Errors: append([]snapshot.CaptureError{}, r.Errors...), Exclusions: r.Exclusions}
	if e := privateDir(dir, false); e != nil {
		return report, e
	}
	repo, e := findRepo(dir)
	if e != nil {
		return report, e
	}
	previous := map[string]string{}
	b, e := readPrivate(filepath.Join(dir, indexFile))
	if e == nil {
		idx, e := snapshot.DecodeIndex(b)
		if e != nil {
			return report, e
		}
		previous = idx.Files
	} else if !os.IsNotExist(e) {
		return report, e
	}
	names, e := namesFor(r.Snapshots)
	if e != nil {
		return report, e
	}
	if repo != nil {
		all := []string{indexFile, exclusionsFile, ".msm-temp-test"}
		for _, n := range names {
			all = append(all, n)
		}
		if e = protected(repo, dir, all); e != nil {
			return report, e
		}
	}
	if report.Exclusions == nil {
		report.Exclusions = []snapshot.Exclusion{}
	}
	meta := snapshot.Exclusions{Version: 1, Exclusions: report.Exclusions, Errors: report.Errors}
	metaData, e := marshal(meta)
	if e != nil {
		return report, e
	}
	if _, e = snapshot.DecodeExclusions(metaData); e != nil {
		return report, e
	}
	oldMetaBytes, e := readPrivate(filepath.Join(dir, exclusionsFile))
	oldMetaExists := e == nil
	var oldMeta snapshot.Exclusions
	if oldMetaExists {
		oldMeta, e = snapshot.DecodeExclusions(oldMetaBytes)
		if e != nil {
			return report, e
		}
	} else if !os.IsNotExist(e) {
		return report, e
	}
	// Only remove newly created files if their exact contents remain ours.
	created := map[string][]byte{}
	committed := false
	defer func() {
		if !committed {
			for name, expected := range created {
				p := filepath.Join(dir, name)
				data, err := readPrivate(p)
				if err == nil && bytes.Equal(data, expected) {
					_ = os.Remove(p)
				}
			}
		}
	}()
	owned := map[string]string{}
	for k, v := range previous {
		owned[k] = v
	}
	failed := map[string]bool{}
	keys := make([]string, 0, len(r.Snapshots))
	for k := range r.Snapshots {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		d := r.Snapshots[k]
		data, err := marshal(d)
		if err == nil {
			_, err = snapshot.Decode(data)
		}
		if !d.Complete {
			err = errors.New("incomplete snapshot")
		}
		if err == nil && len(d.Entries) == 0 {
			continue
		}
		p := filepath.Join(dir, names[k])
		newFile := false
		if err == nil {
			old, oe := readPrivate(p)
			if oe == nil {
				if previous[k] != names[k] {
					err = errors.New("refusing to replace unrelated file")
				} else {
					existing, de := snapshot.Decode(old)
					if de != nil {
						err = de
					} else {
						if sameSnapshot(existing, d) {
							owned[k] = names[k]
							report.Unchanged = append(report.Unchanged, k)
							continue
						}
					}
				}
			} else if !os.IsNotExist(oe) {
				err = oe
			} else {
				newFile = true
			}
		}
		if err == nil {
			err = write(dir, names[k], d, repo)
		}
		if err != nil {
			failed[k] = true
			report.Errors = append(report.Errors, snapshot.CaptureError{Scope: "any-host", Domain: k, Message: "Domain publication failed"})
			continue
		}
		if newFile {
			created[names[k]] = data
		}
		owned[k] = names[k]
		report.Written = append(report.Written, k)
	}
	obsolete := map[string]string{}
	if r.DiscoveryComplete {
		retained := map[string]string{}
		for _, k := range append(append([]string{}, report.Written...), report.Unchanged...) {
			retained[k] = owned[k]
		}
		for k, n := range previous {
			if failed[k] {
				retained[k] = n
			}
			if retained[k] != n {
				obsolete[k] = n
			}
		}
		owned = retained
	}

	idx := snapshot.Index{Version: 1, Files: owned}
	encodedIndex, e := marshal(idx)
	if e != nil {
		return report, e
	}
	if _, e = snapshot.DecodeIndex(encodedIndex); e != nil {
		return report, e
	}
	meta = snapshot.Exclusions{Version: 1, Exclusions: report.Exclusions, Errors: report.Errors}
	metaData, e = marshal(meta)
	if e != nil {
		return report, e
	}
	if _, e = snapshot.DecodeExclusions(metaData); e != nil {
		return report, e
	}
	if e = write(dir, exclusionsFile, meta, repo); e != nil {
		return report, e
	}
	writtenMeta, e := readPrivate(filepath.Join(dir, exclusionsFile))
	if e != nil {
		return report, e
	}
	if e = write(dir, indexFile, idx, repo); e != nil {
		current, checkErr := readPrivate(filepath.Join(dir, exclusionsFile))
		if checkErr != nil || !bytes.Equal(current, writtenMeta) {
			return report, fmt.Errorf("index publication failed; exclusions changed before rollback: %w", e)
		}
		var restoreErr error
		if oldMetaExists {
			restoreErr = write(dir, exclusionsFile, oldMeta, repo)
		} else {
			restoreErr = os.Remove(filepath.Join(dir, exclusionsFile))
		}
		if restoreErr != nil {
			return report, fmt.Errorf("index publication failed (%v); exclusions rollback failed: %w", e, restoreErr)
		}
		return report, e
	}
	committed = true
	for k, n := range obsolete {
		p := filepath.Join(dir, n)
		_, err := readPrivate(p)
		if err == nil {
			err = os.Remove(p)
		} else if os.IsNotExist(err) {
			err = nil
		}
		if err != nil {
			report.Errors = append(report.Errors, snapshot.CaptureError{Scope: "any-host", Domain: k, Message: "Owned file cleanup failed"})
		} else {
			report.Removed = append(report.Removed, n)
		}
	}

	if len(report.Errors) > len(meta.Errors) {
		if e = write(dir, exclusionsFile, snapshot.Exclusions{Version: 1, Exclusions: report.Exclusions, Errors: report.Errors}, repo); e != nil {
			return report, e
		}
	}
	return report, nil
}

// sameSnapshot ignores capture time but compares typed values semantically.
func sameSnapshot(a, b snapshot.Snapshot) bool {
	if a.Version != b.Version || a.Source != b.Source || a.Complete != b.Complete || len(a.Errors) != len(b.Errors) || len(a.Entries) != len(b.Entries) {
		return false
	}
	for i := range a.Errors {
		if a.Errors[i] != b.Errors[i] {
			return false
		}
	}
	for i := range a.Entries {
		x, y := a.Entries[i], b.Entries[i]
		if x.Scope != y.Scope || x.Domain != y.Domain || x.Key != y.Key || !snapshot.EqualValues(x.Value, y.Value) {
			return false
		}
	}
	return true
}
