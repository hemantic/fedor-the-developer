module github.com/hemantic/fedor-the-developer

go 1.27.5

// The tools of the page bring sources of their own.
ignore ./dashboard/node_modules

tool github.com/evanw/esbuild/cmd/esbuild

require (
	golang.org/x/sys v0.51.0
	golang.org/x/term v0.49.0
)

require github.com/evanw/esbuild v0.28.2 // indirect
