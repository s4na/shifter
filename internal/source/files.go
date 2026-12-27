package source

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// OptionalFile accepts absent inputs, but rejects symlinks and special files.
func OptionalFile(dir *os.Root, name string) ([]byte, error) {
	info, err := dir.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file: %s", name)
	}
	return dir.ReadFile(name)
}
