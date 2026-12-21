//go:build js && wasm

// Each worker runs one request and exits. YAML filenames label diagnostics only.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"syscall/js"
	"time"

	"github.com/boxer/contracts/composition"
)

type request struct {
	Op, Flow, Env, Suite, CaseName string
	Filter, Mode                   string
	Input                          map[string]any
}

func execute(r request) (any, error) {
	switch r.Op {
	case "jq":
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		return composition.RunJQ(ctx, r.Filter, r.Mode, r.Input, 1024)
	case "simulate":
	default:
		return nil, fmt.Errorf("unknown operation")
	}

	f, err := composition.Parse[composition.Flow]("composition.yaml", []byte(r.Flow))
	if err != nil {
		return nil, err
	}
	e, err := composition.Parse[composition.Environment]("environment.yaml", []byte(r.Env))
	if err != nil {
		return nil, err
	}
	s, err := composition.Parse[composition.Suite]("tests.yaml", []byte(r.Suite))
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	for _, c := range s.Spec.Cases {
		if seen[c.Name] {
			return nil, fmt.Errorf("duplicate case %q", c.Name)
		}
		seen[c.Name] = true
	}
	if r.CaseName == "" {
		if err := composition.Test(f, e, s); err != nil {
			return nil, err
		}
		return map[string]int{"passed": len(s.Spec.Cases)}, nil
	}
	if err := composition.ValidateSuite(s, f, e); err != nil {
		return nil, err
	}
	for _, c := range s.Spec.Cases {
		if c.Name == r.CaseName {
			reply, calls, err := composition.SimulateWithTrace(f, e, c)
			// A separate JSON string keeps boxerError and boxerResult compatible.
			data, marshalErr := json.Marshal(calls)
			if marshalErr != nil {
				return nil, marshalErr
			}
			js.Global().Set("boxerCalls", string(data))
			if err != nil {
				return nil, err
			}
			return map[string]any{"status": reply.Status, "headers": reply.Headers, "body": reply.Body}, nil
		}
	}
	return nil, fmt.Errorf("unknown case %q", r.CaseName)
}

func main() {
	var r request
	err := json.Unmarshal([]byte(js.Global().Get("boxerRequest").String()), &r)
	if err == nil {
		var result any
		result, err = execute(r)
		if err == nil {
			var data []byte
			data, err = json.Marshal(result)
			if err == nil {
				js.Global().Set("boxerResult", string(data))
				return
			}
		}
	}
	js.Global().Set("boxerError", err.Error())
}
