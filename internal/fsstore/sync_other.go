//go:build !windows

package fsstore

import "os"

// syncDir fsyncs a directory so file creations and renames within it survive
// a host crash. Linux requires this — fsyncing a renamed file alone does not
// flush the parent directory's updated entry.
func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
