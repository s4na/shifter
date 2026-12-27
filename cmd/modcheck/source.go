package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"

	"github.com/s4na/shifter/internal/modcheck"
)

func git(args ...string) ([]byte, error) {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out, nil
}

func workingFiles() (map[string][]byte, error) {
	list, err := git("ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files := map[string][]byte{}
	for raw := range bytes.SplitSeq(list, []byte{0}) {
		name := string(raw)
		if !modcheck.Included(name) {
			continue
		}
		info, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected regular file: %q", name)
		}
		files[name], err = root.ReadFile(name)
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

// Read blobs by object ID. Never check out, compile or run the base revision.
func baseFiles(ref string) (map[string][]byte, error) {
	commit, err := git("rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return nil, fmt.Errorf("resolve base %q: %w", ref, err)
	}
	ancestor, err := git("merge-base", "HEAD", strings.TrimSpace(string(commit)))
	if err != nil {
		return nil, err
	}
	list, err := git("ls-tree", "-rz", "--full-tree", strings.TrimSpace(string(ancestor)))
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for raw := range bytes.SplitSeq(list, []byte{0}) {
		desc, name, ok := strings.Cut(string(raw), "\t")
		if !ok || !modcheck.Included(name) {
			continue
		}
		fields := strings.Fields(desc)
		if len(fields) != 3 || !strings.HasPrefix(fields[0], "100") || fields[1] != "blob" {
			return nil, fmt.Errorf("expected regular file at base: %q", name)
		}
		files[name], err = git("cat-file", "blob", fields[2])
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}
