package main

import (
	"fmt"
	"io"
	"os"

	"github.com/boxer/contracts/composition/konggen"
	"gopkg.in/yaml.v3"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) != 1 || (args[0] != "validate" && args[0] != "export") {
		return fmt.Errorf("用法：boxer-jq-config validate|export < delegation.yaml")
	}
	dec := yaml.NewDecoder(in)
	dec.KnownFields(true)
	var d konggen.HTTPDelegation
	if err := dec.Decode(&d); err != nil {
		return err
	}
	if err := dec.Decode(new(yaml.Node)); err != io.EOF {
		return fmt.Errorf("僅接受單份 YAML 文件")
	}
	plugin, err := konggen.CompileHTTPDelegation(d)
	if err != nil || args[0] == "validate" {
		return err
	}
	return yaml.NewEncoder(out).Encode(plugin)
}
