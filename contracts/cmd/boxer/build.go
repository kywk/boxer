package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"

	"github.com/boxer/contracts/composition/gogen"
	"github.com/boxer/contracts/composition/konggen"
)

var platformPattern = regexp.MustCompile(`^[a-z0-9]+/[a-z0-9]+$`)
var errContract = errors.New("invalid project")
var errCapability = errors.New("unsupported target capability")

func deliver(cmd, target, module, out, addr, platform string, flows []*flow, e *environment) (int, error) {
	var binary, digest string
	write := func(dir string) error {
		var err error
		if target == "kong" {
			err = konggen.WriteProject(dir, flows, e)
		} else {
			for _, f := range flows {
				if err := checkGo(f); err != nil {
					return err
				}
			}
			err = gogen.WriteProject(dir, module, flows, e)
		}
		if err != nil {
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				return err
			}
			for _, reason := range []string{"conflict", "module path", "operation name"} {
				if strings.Contains(err.Error(), reason) {
					return fmt.Errorf("%w: %w", errContract, err)
				}
			}
			return fmt.Errorf("%w [%s]: %w", errCapability, target, err)
		}
		if cmd == "build" || cmd == "serve" {
			binary, digest, err = compile(dir, platform)
		}
		return err
	}
	var err error
	if cmd == "validate" || cmd == "serve" {
		out, err = os.MkdirTemp("", "boxer-*")
		if err != nil {
			return 1, err
		}
		defer os.RemoveAll(out)
		err = write(out)
	} else {
		err = publish(out, write)
	}
	if err != nil {
		switch {
		case errors.Is(err, errOutput), errors.Is(err, errContract):
			return 2, err
		case errors.Is(err, errCapability):
			return 4, err
		default:
			return 1, err
		}
	}
	switch cmd {
	case "validate":
		for _, f := range flows {
			fmt.Printf("%s [%s] static validation passed, external dependencies unverified\n", f.Metadata.Name, target)
		}
	case "generate":
		fmt.Printf("generated %s in %s (unbuilt, not deployed)\n", target, out)
	case "build":
		fmt.Printf("built %s sha256=%s\n", filepath.Join(out, binary), digest)
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		server := exec.CommandContext(ctx, filepath.Join(out, binary), "-addr", addr)
		server.Stdout, server.Stderr = os.Stdout, os.Stderr
		if err := server.Run(); err != nil && ctx.Err() == nil {
			return 1, err
		}
	}
	return 0, nil
}

// Reject execution options absent from the generated runtime, including
// explicit zero-valued policies. The generator checks the dependency graph.
func checkGo(f *flow) error {
	if f.Spec.TimeoutMS != 0 || f.Spec.MaxCalls != 0 || f.Spec.MaxConcurrent != 0 {
		return fmt.Errorf("%w: %s [go] flow limits", errCapability, f.File)
	}
	var src struct {
		Spec struct{ Nodes []map[string]any }
	}
	if err := f.Source.Decode(&src); err != nil {
		return err
	}
	for i, n := range f.Spec.Nodes {
		for field := range src.Spec.Nodes[i] {
			switch field {
			case "id", "type", "service", "method", "path", "inputs", "jq", "outputMode", "status", "headers":
			default:
				return fmt.Errorf("%w: %s [go] node %s field %s", errCapability, f.File, n.ID, field)
			}
		}
		if n.Type == "call" && len(n.Headers) > 0 {
			return fmt.Errorf("%w: %s [go] node %s headers", errCapability, f.File, n.ID)
		}
	}
	return nil
}

func compile(dir, platform string) (string, string, error) {
	goos, arch := runtime.GOOS, runtime.GOARCH
	if platform != "" {
		goos, arch, _ = strings.Cut(platform, "/")
	}
	name := "server"
	if goos == "windows" {
		name += ".exe"
	}
	run := func(system, cpu string, args ...string) error {
		c := exec.Command("go", args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0", "GOOS="+system, "GOARCH="+cpu)
		c.Stdout, c.Stderr = os.Stderr, os.Stderr
		return c.Run()
	}
	if err := run(runtime.GOOS, runtime.GOARCH, "test", "-mod=readonly", "./..."); err != nil {
		return "", "", fmt.Errorf("go test: %w", err)
	}
	if err := run(goos, arch, "build", "-mod=readonly", "-trimpath", "-buildvcs=false", "-o", name, "./cmd/server"); err != nil {
		return "", "", fmt.Errorf("go build: %w", err)
	}
	file, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return "", "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", "", err
	}
	return name, fmt.Sprintf("%x", h.Sum(nil)), nil
}
