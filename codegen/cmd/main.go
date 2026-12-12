package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/boxer/codegen/core"
	"github.com/boxer/codegen/ir"
	"github.com/boxer/codegen/server"
	"github.com/boxer/codegen/targets/golang"
	"github.com/boxer/codegen/targets/kong"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := migrate(os.Args[2:]); err != nil {
			fatal("migrate: %v", err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		// HTTP service mode
		serveCmd := flag.NewFlagSet("serve", flag.ExitOnError)
		addr := serveCmd.String("addr", ":8080", "listen address")
		serveCmd.Parse(os.Args[2:])
		if err := server.ListenAndServe(*addr); err != nil {
			fatal("server: %v", err)
		}
		return
	}

	// CLI mode
	target := flag.String("target", "golang", "codegen target: golang | kong")
	input := flag.String("input", "", "input IR JSON file (required)")
	output := flag.String("output", "", "output file (default: stdout)")
	deck := flag.Bool("deck", false, "also generate kong.yaml (kong target only)")
	flag.Parse()

	if *input == "" {
		fmt.Fprintln(os.Stderr, "usage:")
		fmt.Fprintln(os.Stderr, "  gateway-codegen -input flow.json [-target golang|kong] [-output file]")
		fmt.Fprintln(os.Stderr, "  gateway-codegen serve [-addr :8080]")
		os.Exit(1)
	}

	data, err := os.ReadFile(*input)
	if err != nil {
		fatal("read input: %v", err)
	}

	var flow ir.GatewayIR
	if err := json.Unmarshal(data, &flow); err != nil {
		fatal("parse IR: %v", err)
	}

	var code string
	var prereqs []string

	switch *target {
	case "golang":
		result, err := golang.Generate(&flow)
		if err != nil {
			fatal("codegen: %v", err)
		}
		code = result.Code
		prereqs = result.Prerequisites
		for _, w := range result.Warnings {
			fmt.Fprintf(os.Stderr, "warning: %s\n", w)
		}

	case "kong":
		result, err := kong.Generate(&flow)
		if err != nil {
			fatal("codegen: %v", err)
		}
		code = result.Code
		prereqs = result.Prerequisites

		if *deck {
			deckYaml, err := kong.DeckConfig(&flow, result.Filename)
			if err != nil {
				fatal("deck config: %v", err)
			}
			deckFile := "kong.yaml"
			if err := os.WriteFile(deckFile, []byte(deckYaml), 0644); err != nil {
				fatal("write deck: %v", err)
			}
			fmt.Fprintf(os.Stderr, "wrote %s\n", deckFile)
		}

	default:
		fatal("unknown target: %s", *target)
	}

	fmt.Fprintf(os.Stderr, "prerequisites: %v\n", prereqs)

	if *output != "" {
		if err := os.WriteFile(*output, []byte(code), 0644); err != nil {
			fatal("write output: %v", err)
		}
		fmt.Fprintf(os.Stderr, "wrote %s\n", *output)
	} else {
		fmt.Print(code)
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}

func migrate(args []string) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	input := fs.String("input", "", "v1.0 IR")
	output := fs.String("output", "", "新草稿檔案（不可覆寫）")
	host := fs.String("host", "", "受管 Route 主機")
	confirm := fs.Bool("confirm-optional", false, "確認 skip 與 default-value 轉為選用呼叫")
	refs := map[string]string{}
	fs.Func("operation", "節點ID=operationRef，每次呼叫各指定一次", func(v string) error {
		id, ref, ok := strings.Cut(v, "=")
		if !ok || id == "" || ref == "" || refs[id] != "" {
			return fmt.Errorf("需要唯一的節點ID=operationRef")
		}
		refs[id] = ref
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *input == "" || *output == "" || *host == "" || fs.NArg() != 0 {
		return fmt.Errorf("需要 -input、-output、-host 及逐節點 -operation")
	}
	data, err := os.ReadFile(*input)
	if err != nil {
		return err
	}
	var f ir.GatewayIR
	if err = json.Unmarshal(data, &f); err != nil {
		return err
	}
	d, err := core.Migrate(f, *host, refs, *confirm)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	out, err := os.OpenFile(*output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = out.Write(append(b, '\n'))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	fmt.Fprintf(os.Stderr, "已另存草稿，入口 %s → %s。呼叫改用目錄操作，請比對路徑、權限、重試與選用結果後再發布。\n", f.Trigger.Path, d.Trigger.Path)
	return nil
}
