module github.com/boxer/server

go 1.27

require (
	github.com/boxer/contracts v0.0.0
	github.com/coreos/go-oidc/v3 v3.22.0
	github.com/go-jose/go-jose/v4 v4.1.8
	github.com/lib/pq v1.10.9
	golang.org/x/oauth2 v0.36.0
)

replace github.com/boxer/contracts => ../contracts

require (
	github.com/itchyny/gojq v0.12.17 // indirect
	github.com/itchyny/timefmt-go v0.1.6 // indirect
	gopkg.in/yaml.v3 v3.0.1
)
