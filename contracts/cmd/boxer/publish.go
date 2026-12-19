package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var errOutput = errors.New("output must be a new directory without symlinks")

func publish(out string, write func(string) error) error {
	// macOS exposes its system temp directories through these two aliases.
	if runtime.GOOS == "darwin" && (strings.HasPrefix(out, "/tmp/") || strings.HasPrefix(out, "/var/")) {
		out = "/private" + out
	}
	// Check components before cleaning so link/../ cannot change the destination.
	parent := "."
	if filepath.IsAbs(out) {
		parent = string(filepath.Separator)
	}
	for _, part := range strings.Split(out, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		parent = filepath.Join(parent, part)
		info, err := os.Lstat(parent)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%w: %s", errOutput, parent)
		}
	}
	out = filepath.Clean(out)
	available := func() error {
		_, err := os.Lstat(out)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("%w: %s", errOutput, out)
	}
	if err := available(); err != nil {
		return err
	}
	dir := filepath.Dir(out)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".boxer-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := write(stage); err != nil {
		return err
	}
	if err := available(); err != nil {
		return err
	}
	return os.Rename(stage, out)
}
