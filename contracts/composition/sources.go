package composition

import (
	"embed"
	"strings"
)

//go:embed *.go
var sources embed.FS

// RuntimeSources returns standalone package files without tests or the generator's embed hook.
func RuntimeSources() (map[string][]byte, error) {
	entries, err := sources.ReadDir(".")
	if err != nil {
		return nil, err
	}
	files := make(map[string][]byte)
	for _, entry := range entries {
		name := entry.Name()
		if name == "sources.go" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := sources.ReadFile(name)
		if err != nil {
			return nil, err
		}
		files[name] = data
	}
	return files, nil
}
