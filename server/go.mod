module github.com/AnoRebel/halyard/server

go 1.27.5

require (
	github.com/AnoRebel/halyard/core v0.0.0
	github.com/pelletier/go-toml/v2 v2.4.3
	modernc.org/sqlite v1.64.0
)

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/sys v0.51.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

// core lives in this repository (go.work uses it too; the replace lets
// `go mod tidy` and builds without the workspace resolve it).
replace github.com/AnoRebel/halyard/core => ../core
