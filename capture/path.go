package capture

import (
	"path/filepath"
	"strings"
)

// ExpandHome expands the invoking user's tilde prefix without accessing the filesystem.
func ExpandHome(path, home string) string {
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[2:])
	}
	return path
}
