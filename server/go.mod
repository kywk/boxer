module github.com/boxer/server

go 1.27

require (
	github.com/boxer/contracts v0.0.0
	github.com/lib/pq v1.10.9
)

replace github.com/boxer/contracts => ../contracts
