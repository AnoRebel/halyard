module github.com/AnoRebel/halyard/server

go 1.27.5

require (
	github.com/AnoRebel/halyard/core v0.0.0
	github.com/pelletier/go-toml/v2 v2.4.3
)

// core lives in this repository (go.work uses it too; the replace lets
// `go mod tidy` and builds without the workspace resolve it).
replace github.com/AnoRebel/halyard/core => ../core
