# Build a customer overview API

[繁體中文](quickstart.md) · [Documentation](../README.en.md)

Use a working copy under `$HOME/workspace/`. Start the editor and CLI instructions from the repository root in separate terminals. The browser and CLI use the same [flow](../composition/examples/composition.yaml), [service mappings](../composition/examples/environment.yaml) and [mock suite](../composition/examples/tests.yaml). Both work without Kong or the management service.

## Start the editor

Use Go 1.23, Node.js 22.23.1, npm and Python 3. Allow dependency downloads for the first build. Keep `contracts/` beside `frontend/` for the WASM build.

```sh
cd frontend/b1
npm ci && npm run build:editor && python3 -m http.server 8787 --bind 127.0.0.1 --directory editor/dist
```

Open [the local editor](http://127.0.0.1:8787/) over HTTP. Follow the [illustrated steps](editor.en.md) to import the three files, change a filter and run the suite. Stop the server with Ctrl+C. The default `npm run build` produces the Manager integration.

## Validate and test

Run these commands in one shell with Go 1.23. To check an exported project, point `d` at the directory containing the three files and adjust filenames as needed.

```sh
cd contracts
d=../docs/composition/examples
flow="$d/composition.yaml"
envfile="$d/environment.yaml"
suite="$d/tests.yaml"
mkdir -p "$HOME/workspace/tests/boxer"
run=$(mktemp -d "$HOME/workspace/tests/boxer/cli.XXXXXX")
export TMPDIR="$run" GOCACHE="$run/cache"
go build -o "$run/boxer" ./cmd/boxer

"$run/boxer" validate "$flow" --env "$envfile" --target go
"$run/boxer" validate "$flow" --env "$envfile" --target kong
"$run/boxer" simulate "$flow" --env "$envfile" --suite "$suite" --case active-only
"$run/boxer" test "$flow" --env "$envfile" --suite "$suite"
```

Each target should report `static validation passed`. External dependencies remain unverified. Simulation prints call counts to stderr and a response to stdout.

```json
{"body":{"activePolicies":["P001"],"id":"C001","name":"Alice"},"headers":{"Content-Type":"application/json"},"status":200}
```

Expect `1 mock cases passed`. The suite checks each GET path and count as well as the response. For validation failures, check [target limits](../requirements/capabilities.en.md) before changing the source.

## Generate a deployment

Continue in the same shell. Choose a fresh output path without symlinks for every run.

```sh
"$run/boxer" generate go "$flow" --env "$envfile" --module example.org/overview --out "$run/out/go"
"$run/boxer" generate kong "$flow" --env "$envfile" --out "$run/out/kong"
"$run/boxer" build "$flow" --env "$envfile" --suite "$suite" --out "$run/out/build"
```

- `generate go` writes a package, `go.mod` and `cmd/server`. `build` regenerates from YAML, checks the supplied suite, runs Go tests, compiles and prints the binary path and SHA-256. Use `--platform linux/amd64` for a different target.
- `generate kong` writes DB-less `kong.yaml` and `dependencies.yaml`. Review the [installation steps](installation.en.md) before deploying. Customer Overview requires `boxer` and two services. The jq node stays in the graph. Use [HTTP body delegation](jq-delegation.en.md) for separate Route transformations.
- For multiple endpoints, list flow files before options or group `flows`, `env`, `suites` and `module` in `boxer.yaml`.

## Call real test services

Copy the environment to `local.yaml` in the isolated `contracts/` directory. Replace both `.example.invalid` origins with approved test services. Requests to the running server reach those services even when a suite was supplied.

```sh
"$run/boxer" serve "$flow" --env local.yaml --suite "$suite" --addr 127.0.0.1:8080
```

In another shell, run `curl -i http://127.0.0.1:8080/customers/C001/overview`. Compare the response with real upstream data. Stop the server with Ctrl+C.
