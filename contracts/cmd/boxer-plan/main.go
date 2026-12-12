// Command boxer-plan checks a plugin payload on stdin and emits its fixed response.
package main

import (
	"encoding/json"
	"io"
	"os"

	"github.com/boxer/contracts"
)

func main() {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		fail(contracts.InvalidPlugin)
	}
	p, err := contracts.ParsePlugin(data)
	if err == nil {
		err = p.ValidateFixedResponse()
	}
	if err != nil {
		fail(err)
	}
	if json.NewEncoder(os.Stdout).Encode(p.Response) != nil {
		os.Exit(1)
	}
}

func fail(err error) {
	json.NewEncoder(os.Stderr).Encode(map[string]string{"code": err.Error()})
	os.Exit(1)
}
