// Used by conformance.py under the contracts module. All traffic goes to the
// disposable fixture server, never a target selected by the input plan.
package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"

	"github.com/boxer/contracts"
)

func main() {
	var p contracts.Plan
	if err := json.NewDecoder(os.Stdin).Decode(&p); err != nil {
		panic(err)
	}
	for i := range p.Steps {
		step := &p.Steps[i]
		path, ok := strings.CutPrefix(step.URL, "http://a:8000/")
		if !ok {
			panic("unexpected lab gateway")
		}
		step.URL = os.Getenv("BOXER_GATEWAY_URL") + "/" + path
	}
	handler, err := contracts.NewHandler(p)
	if err != nil {
		panic(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/customers/C001/overview", nil))
	if response.Code != 200 || response.Header().Get("X-Boxer-Test") != "overview" {
		panic(fmt.Sprintf("unexpected result %d %s", response.Code, response.Body))
	}
	fmt.Print(response.Body.String())
}
