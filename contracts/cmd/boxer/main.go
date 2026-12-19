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
	if args[0] == "editor" {
		return editor(args[1:])
	}
	c := command{action: args[0], target: "go"}
	if err := c.parseFlags(args[1:]); err != nil {
		switch err {
		case flag.ErrHelp:
			return 0, nil
		case errUsage:
			return 2, err
		default:
			// FlagSet already printed the diagnostic and usage.
			return 2, nil
		}
	}
	if code, err := c.resolveArgs(); err != nil {
		return code, err
	}
	return c.execute()
}

func (c command) execute() (int, error) {
	e, err := read[composition.Environment](c.project.Env)
	if err != nil {
		return invalid(err, c.target)
	}
	var flows []*flow
	byName := map[string]*flow{}
	mock := c.action == "simulate" || c.action == "test"
	for _, file := range c.project.Flows {
		f, err := read[composition.Flow](file)
		if err != nil {
			return invalid(err, c.target)
		}
		warnings, err := composition.ValidateWithWarnings(f, e, func(service, url string) bool { return e.Spec.Services[service].URL == url })
		if err != nil {
			return invalid(err, c.target)
		}
		for _, w := range warnings {
			w.Target = c.target
			fmt.Fprintln(os.Stderr, w.Error())
		}
		if prev := byName[f.Metadata.Name]; prev != nil {
			return 2, fmt.Errorf("%s and %s: duplicate flow %q", prev.File, file, f.Metadata.Name)
		}
		byName[f.Metadata.Name] = f
		flows = append(flows, f)
	}
	if mock || ((c.action == "build" || c.action == "serve") && len(c.project.Suites) > 0) {
		code, err := checkSuites(c.project.Suites, byName, e, c.caseName, c.action == "test")
		if mock || err != nil {
			return code, err
		}
	}
	return deliver(c.action, c.target, c.project.Module, c.out, c.addr, c.platform, flows, e)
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
