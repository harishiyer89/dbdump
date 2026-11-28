package compress

import (
	"errors"
	"io/fs"
	"os"
)

// Created records the files a dump creates, so that a dump which fails
// part-way can remove all of them. A partial artifact is worse than none:
// a zip with a valid central directory, or a .dbdata file that ends
// cleanly, looks complete, and `dbdr restore` would load it without
// complaint (bug 0001). The zero value is ready to use.
type Created struct {
	paths []string
}

// Add records path as created by this dump.
func (c *Created) Add(path string) { c.paths = append(c.paths, path) }

// Paths returns the recorded paths, in the order they were added.
func (c *Created) Paths() []string { return c.paths }

// RemoveAll deletes every recorded path. A path that no longer exists is
// not an error. Callers must close their writers first (Windows will not
// delete an open file).
func (c *Created) RemoveAll() error {
	var errs []error
	for _, p := range c.paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
