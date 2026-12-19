package main

import (
	"errors"
	"flag"
	"strings"
)

var errUsage = errors.New(usage)

type command struct {
	action, target                string
	project                       project
	caseName, out, addr, platform string
}

func (c *command) parseFlags(args []string) error {
	flags := flag.NewFlagSet(c.action, flag.ContinueOnError)
	p := &c.project
	flags.StringVar(&p.Env, "env", "", "environment file")
	suites := func() {
		flags.Func("suite", "mock suite (repeatable)", func(v string) error {
			p.Suites = append(p.Suites, v)
			return nil
		})
	}
	switch c.action {
	case "validate":
		flags.StringVar(&c.target, "target", "go", "go or kong")
	case "test":
		suites()
	case "simulate":
		suites()
		flags.StringVar(&c.caseName, "case", "", "mock case name")
	case "generate":
		if len(args) == 0 {
			return errUsage
		}
		c.target, args = args[0], args[1:]
		flags.StringVar(&c.out, "out", "", "new output directory")
		if c.target == "go" {
			flags.StringVar(&p.Module, "module", "", "Go module path")
		}
	case "build", "serve":
		suites()
		flags.StringVar(&p.Module, "module", "", "Go module path")
		if c.action == "serve" {
			flags.StringVar(&c.addr, "addr", "127.0.0.1:8080", "HTTP listen address")
		} else {
			flags.StringVar(&c.out, "out", "", "new output directory")
			flags.StringVar(&c.platform, "platform", "", "GOOS/GOARCH")
		}
	default:
		return errUsage
	}

	// Positional flows precede all flags, including repeatable --flow.
	for len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		p.Flows = append(p.Flows, args[0])
		args = args[1:]
	}
	flags.Func("flow", "additional flow", func(v string) error {
		p.Flows = append(p.Flows, v)
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errUsage
	}
	return nil
}

func (c *command) resolveArgs() (int, error) {
	if c.target != "go" && c.target != "kong" {
		return 4, errors.New("supported targets: go, kong")
	}
	if err := c.project.resolve(); err != nil {
		return invalid(err, c.target)
	}
	if (c.action == "build" || c.action == "generate") && c.out == "" {
		return 2, errors.New("--out is required")
	}
	if c.action == "simulate" && c.caseName == "" {
		return 2, errors.New("--case is required")
	}
	if c.action == "serve" || c.action == "build" || c.action == "validate" {
		if c.project.Module == "" {
			c.project.Module = "example.org/boxer"
		}
	}
	if c.target == "go" && c.action == "generate" && c.project.Module == "" {
		return 2, errors.New("--module is required")
	}
	if c.platform != "" && !platformPattern.MatchString(c.platform) {
		return 2, errors.New("expected --platform GOOS/GOARCH")
	}
	return 0, nil
}
