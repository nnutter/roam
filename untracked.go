package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type untrackedStash struct {
	home  string
	dir   string
	paths []string
}

func (s *untrackedStash) moveAside(rel string) error {
	src := filepath.Join(s.home, rel)
	dst := filepath.Join(s.dir, rel)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		return err
	}
	s.paths = append(s.paths, rel)
	return nil
}

func (s *untrackedStash) restore() error {
	var errs []error
	for _, rel := range s.paths {
		src := filepath.Join(s.dir, rel)
		dst := filepath.Join(s.home, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			errs = append(errs, fmt.Errorf("restore %s (backup kept at %s): %w", rel, src, err))
			continue
		}
		if err := os.Rename(src, dst); err != nil {
			errs = append(errs, fmt.Errorf("restore %s (backup kept at %s): %w", rel, src, err))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return os.RemoveAll(s.dir)
}

func stashUntracked(home, gitDir string, paths []string) (*untrackedStash, error) {
	dir, err := os.MkdirTemp(gitDir, "roam-untracked-*")
	if err != nil {
		return nil, fmt.Errorf("create untracked backup directory: %w", err)
	}
	stash := &untrackedStash{
		home: home,
		dir:  dir,
	}
	for _, rel := range paths {
		if err := stash.moveAside(rel); err != nil {
			restoreErr := stash.restore()
			return nil, errors.Join(fmt.Errorf("move aside %s: %w", rel, err), restoreErr)
		}
	}
	return stash, nil
}

func existingFiles(home string, paths []string) []string {
	var existing []string
	for _, rel := range paths {
		info, err := os.Lstat(filepath.Join(home, rel))
		if err != nil {
			continue
		}
		if info.IsDir() {
			continue
		}
		existing = append(existing, rel)
	}
	return existing
}

func isSafeRelPath(rel string) bool {
	if rel == "." {
		return false
	}
	return filepath.IsLocal(rel)
}

func parseNullPaths(data []byte) []string {
	var paths []string
	for entry := range bytes.SplitSeq(data, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		rel := filepath.Clean(filepath.FromSlash(string(entry)))
		if !isSafeRelPath(rel) {
			continue
		}
		paths = append(paths, rel)
	}
	return paths
}
