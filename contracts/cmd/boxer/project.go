package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Project inputs are explicit. Never walk the tree or collect old dist files.
type project struct {
	Module string
	Flows  []string
	Env    string
	Suites []string
}

func (p *project) resolve() error {
	if len(p.Flows) == 0 {
		p.Flows = []string{"boxer.yaml"}
	}
	file := p.Flows[0]
	if info, err := os.Stat(file); err == nil && info.IsDir() {
		file = filepath.Join(file, "boxer.yaml")
	}
	if len(p.Flows) == 1 && filepath.Base(file) == "boxer.yaml" {
		m, err := loadProject(file)
		if err != nil {
			return err
		}
		if p.Env == "" {
			p.Env = m.Env
		}
		if p.Module == "" {
			p.Module = m.Module
		}
		if len(p.Suites) == 0 {
			p.Suites = m.Suites
		}
		p.Flows = m.Flows
	}
	if len(p.Flows) == 0 || p.Env == "" {
		return errors.New(usage)
	}
	return nil
}

func loadProject(file string) (project, error) {
	var m project
	in, err := os.Open(file)
	if err != nil {
		return m, err
	}
	defer in.Close()
	dec := yaml.NewDecoder(in)
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return m, fmt.Errorf("%s: %w", file, err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return m, errors.New("expected one project document")
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(file))
	if err != nil {
		return m, err
	}
	resolve := func(path string) (string, error) {
		path = filepath.Clean(path)
		if !filepath.IsLocal(path) || strings.Split(filepath.ToSlash(path), "/")[0] == "dist" {
			return "", fmt.Errorf("invalid project input %q", path)
		}
		full := filepath.Join(root, path)
		real, err := filepath.EvalSymlinks(full)
		if err != nil {
			return "", err
		}
		if real != full {
			return "", fmt.Errorf("project input uses symlink: %s", path)
		}
		info, err := os.Stat(full)
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("expected regular project input: %s", path)
		}
		return full, nil
	}
	if m.Env != "" {
		m.Env, err = resolve(m.Env)
		if err != nil {
			return m, err
		}
	}
	for _, files := range [][]string{m.Flows, m.Suites} {
		for i, path := range files {
			files[i], err = resolve(path)
			if err != nil {
				return m, err
			}
		}
	}
	return m, nil
}
