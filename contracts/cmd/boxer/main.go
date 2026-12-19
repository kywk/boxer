package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/boxer/contracts/composition"
	"github.com/boxer/contracts/composition/gogen"
	"github.com/boxer/contracts/composition/konggen"
)

const usage = "usage: boxer {validate|simulate|test|generate go|generate kong} FLOW --env ENV [options]"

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

func run(args []string) (int, error) {
	if len(args) < 2 {
		return 2, errors.New(usage)
	}
	cmd, target := args[0], "go"
	args = args[1:]
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	var env, suite, name, module, out string
	flags.StringVar(&env, "env", "", "environment file")
	switch cmd {
	case "validate":
		flags.StringVar(&target, "target", "go", "go or kong")
	case "simulate", "test":
		flags.StringVar(&suite, "suite", "", "test suite")
		if cmd == "simulate" {
			flags.StringVar(&name, "case", "", "mock case name")
		}
	case "generate":
		target, args = args[0], args[1:]
		flags.StringVar(&out, "out", "", "new output directory")
		if target == "go" {
			flags.StringVar(&module, "module", "", "Go module path")
		}
	default:
		return 2, errors.New(usage)
	}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return 2, errors.New(usage)
	}
	file := args[0]
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, nil
		}
		return 2, nil
	}
	if flags.NArg() != 0 || env == "" {
		return 2, errors.New(usage)
	}
	if target != "go" && target != "kong" {
		return 4, errors.New("supported targets: go, kong")
	}
	if (cmd == "simulate" || cmd == "test") && suite == "" {
		return 2, errors.New("--suite is required")
	}
	if cmd == "simulate" && name == "" {
		return 2, errors.New("--case is required")
	}
	if cmd == "generate" {
		if out == "" {
			return 2, errors.New("--out is required")
		}
		if target == "go" && !validModule(module) {
			return 2, errors.New("provide a valid --module path")
		}
	}
	f, err := read[composition.Flow](file)
	if err != nil {
		return invalid(err, target)
	}
	e, err := read[composition.Environment](env)
	if err != nil {
		return invalid(err, target)
	}
	// --env selects the bindings for static checks and generation only.
	if err := composition.Validate(f, e, func(service, url string) bool { return e.Spec.Services[service].URL == url }); err != nil {
		return invalid(err, target)
	}
	if f.Spec.Endpoint.Method != "GET" {
		return 4, fmt.Errorf("%s [%s] endpoint.method: B2 requires GET", file, target)
	}
	for _, n := range f.Spec.Nodes {
		if n.Type == "call" && n.Method != "GET" || n.Type == "jq" && n.OutputMode != "single" || n.RequiredEffect || len(n.After) > 0 {
			return 4, fmt.Errorf("%s [%s] node %s: B2 supports GET and single jq without after or requiredEffect", file, target, n.ID)
		}
	}
	switch cmd {
	case "validate":
		fmt.Printf("%s [%s] static validation passed, external dependencies unverified\n", f.Metadata.Name, target)
	case "generate":
		err := publish(out, func(dir string) error {
			if target == "kong" {
				return konggen.Write(dir, f, e)
			}
			return gogen.Write(dir, module, f, e)
		})
		if err != nil {
			if errors.Is(err, errOutput) {
				return 2, err
			}
			return 1, err
		}
		fmt.Printf("generated %s in %s (unbuilt, not deployed)\n", target, out)
	case "simulate", "test":
		s, err := read[composition.Suite](suite)
		if err != nil {
			return invalid(err, target)
		}
		if err := composition.ValidateSuite(s, f, e); err != nil {
			return invalid(err, target)
		}
		seen := map[string]bool{}
		for _, c := range s.Spec.Cases {
			if seen[c.Name] {
				return 2, fmt.Errorf("%s: duplicate case %q", suite, c.Name)
			}
			seen[c.Name] = true
		}
		if cmd == "test" {
			if err := composition.Test(f, e, s); err != nil {
				return 3, err
			}
			fmt.Printf("%d mock cases passed\n", len(s.Spec.Cases))
			return 0, nil
		}
		for _, c := range s.Spec.Cases {
			if c.Name != name {
				continue
			}
			reply, err := composition.Simulate(f, e, c)
			if err != nil {
				return 2, err
			}
			if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"status": reply.Status, "headers": reply.Headers, "body": reply.Body}); err != nil {
				return 1, err
			}
			return 0, nil
		}
		return 2, fmt.Errorf("%s: unknown case %q", suite, name)
	}
	return 0, nil
}

var modulePart = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._~-]*$`)

func validModule(module string) bool {
	for _, part := range strings.Split(module, "/") {
		if !modulePart.MatchString(part) || strings.HasSuffix(part, ".") {
			return false
		}
	}
	return true
}
