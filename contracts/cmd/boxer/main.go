package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/boxer/contracts/composition"
)

const usage = "usage: boxer {validate|simulate|test|generate go|generate kong|build|serve|editor} FLOW... --env ENV | boxer.yaml [options]"

func main() {
	code, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(code)
}

func read[T composition.Flow | composition.Environment | composition.Suite](file string) (*composition.Document[T], error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return composition.Parse[T](file, data)
}

func invalid(err error, target string) (int, error) {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return 1, err
	}
	var d *composition.Diagnostic
	if errors.As(err, &d) {
		d.Target = target
		if strings.HasPrefix(d.Reason, "unsupported ") {
			return 4, err
		}
	}
	return 2, err
}

type flow = composition.Document[composition.Flow]
type environment = composition.Document[composition.Environment]

func run(args []string) (int, error) {
	if len(args) == 0 {
		return 2, errors.New(usage)
	}
	cmd, args := args[0], args[1:]
	if cmd == "editor" {
		return editor(args)
	}
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	var p project
	var target, out, name, addr, platform string
	target = "go"
	flags.StringVar(&p.Env, "env", "", "environment file")
	switch cmd {
	case "validate":
		flags.StringVar(&target, "target", "go", "go or kong")
	case "test", "simulate":
		if cmd == "simulate" {
			flags.StringVar(&name, "case", "", "mock case name")
		}
	case "generate", "build", "serve":
		if cmd == "generate" {
			if len(args) == 0 {
				return 2, errors.New(usage)
			}
			target, args = args[0], args[1:]
		}
		if cmd == "serve" {
			flags.StringVar(&addr, "addr", "127.0.0.1:8080", "HTTP listen address")
		} else {
			flags.StringVar(&out, "out", "", "new output directory")
		}
		if cmd == "build" {
			flags.StringVar(&platform, "platform", "", "GOOS/GOARCH")
		}
		if target == "go" {
			flags.StringVar(&p.Module, "module", "", "Go module path")
		}
	default:
		return 2, errors.New(usage)
	}
	if cmd == "test" || cmd == "simulate" || cmd == "build" || cmd == "serve" {
		flags.Func("suite", "mock suite (repeatable)", func(v string) error { p.Suites = append(p.Suites, v); return nil })
	}
	for len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		p.Flows = append(p.Flows, args[0])
		args = args[1:]
	}
	flags.Func("flow", "additional flow", func(v string) error { p.Flows = append(p.Flows, v); return nil })
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, nil
		}
		return 2, nil
	}
	if flags.NArg() != 0 {
		return 2, errors.New(usage)
	}
	if target != "go" && target != "kong" {
		return 4, errors.New("supported targets: go, kong")
	}
	if err := p.resolve(); err != nil {
		return invalid(err, target)
	}
	if (cmd == "build" || cmd == "generate") && out == "" {
		return 2, errors.New("--out is required")
	}
	if cmd == "simulate" && name == "" {
		return 2, errors.New("--case is required")
	}
	if cmd == "serve" || cmd == "build" || cmd == "validate" {
		if p.Module == "" {
			p.Module = "example.org/boxer"
		}
	}
	if target == "go" && cmd == "generate" && p.Module == "" {
		return 2, errors.New("--module is required")
	}
	if platform != "" && !platformPattern.MatchString(platform) {
		return 2, errors.New("expected --platform GOOS/GOARCH")
	}
	e, err := read[composition.Environment](p.Env)
	if err != nil {
		return invalid(err, target)
	}
	var flows []*flow
	byName := map[string]*flow{}
	mock := cmd == "simulate" || cmd == "test"
	for _, file := range p.Flows {
		f, err := read[composition.Flow](file)
		if err != nil {
			return invalid(err, target)
		}
		warnings, err := composition.ValidateWithWarnings(f, e, func(service, url string) bool { return e.Spec.Services[service].URL == url })
		if err != nil {
			return invalid(err, target)
		}
		for _, w := range warnings {
			w.Target = target
			fmt.Fprintln(os.Stderr, w.Error())
		}
		if prev := byName[f.Metadata.Name]; prev != nil {
			return 2, fmt.Errorf("%s and %s: duplicate flow %q", prev.File, file, f.Metadata.Name)
		}
		byName[f.Metadata.Name] = f
		flows = append(flows, f)
	}
	if mock || ((cmd == "build" || cmd == "serve") && len(p.Suites) > 0) {
		code, err := checkSuites(p.Suites, byName, e, name, cmd == "test")
		if mock || err != nil {
			return code, err
		}
	}
	return deliver(cmd, target, p.Module, out, addr, platform, flows, e)
}

func checkSuites(files []string, flows map[string]*flow, e *environment, name string, report bool) (int, error) {
	if len(files) == 0 {
		return 2, errors.New("--suite is required")
	}
	count := 0
	var selected *flow
	var sample composition.Case
	for _, file := range files {
		s, err := read[composition.Suite](file)
		if err != nil {
			return invalid(err, "go")
		}
		f := flows[s.Spec.Composition]
		if f == nil {
			return 2, fmt.Errorf("%s: unknown suite target", file)
		}
		if err := composition.ValidateSuite(s, f, e); err != nil {
			return invalid(err, "go")
		}
		seen := map[string]bool{}
		for _, c := range s.Spec.Cases {
			if seen[c.Name] {
				return 2, fmt.Errorf("%s: duplicate case %q", file, c.Name)
			}
			seen[c.Name] = true
			if c.Name == name {
				if selected != nil {
					return 2, fmt.Errorf("ambiguous case %q", name)
				}
				selected, sample = f, c
			}
			count++
		}
		if name == "" {
			if err := composition.Test(f, e, s); err != nil {
				return 3, fmt.Errorf("%s: %w", file, err)
			}
		}
	}
	if name == "" {
		if report {
			fmt.Printf("%d mock cases passed\n", count)
		}
		return 0, nil
	}
	if selected == nil {
		return 2, fmt.Errorf("unknown case %q", name)
	}
	reply, err := simulate(selected, e, sample)
	if err != nil {
		return 2, err
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"status": reply.Status, "headers": reply.Headers, "body": reply.Body}); err != nil {
		return 1, err
	}
	return 0, nil
}
