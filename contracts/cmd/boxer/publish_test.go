package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPublish(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "dist", "kong")
	write := func(dir string) error { return os.WriteFile(filepath.Join(dir, "kong.yaml"), []byte("original"), 0600) }
	failure := errors.New("generation failed")
	if err := publish(dest, func(dir string) error {
		if err := write(dir); err != nil {
			return err
		}
		return failure
	}); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(filepath.Dir(dest)); err != nil || len(files) != 0 {
		t.Fatalf("leftovers %v, %v", files, err)
	}
	if err := publish(dest, write); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(dest, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dest, link, filepath.Join(link, "escape"), link + "/../escape"} {
		if err := publish(path, write); !errors.Is(err, errOutput) {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(dest, "kong.yaml")); err != nil || string(data) != "original" {
		t.Fatalf("%s, %v", data, err)
	}
}
