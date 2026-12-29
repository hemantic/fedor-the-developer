module github.com/hemantic/fedor-the-developer

go 1.27.5

// The tools of the page bring sources of their own.
ignore ./dashboard/node_modules

tool github.com/evanw/esbuild/cmd/esbuild

require (
	github.com/evanw/esbuild v0.28.2 // indirect
	golang.org/x/sys v0.0.0-20220715151400-c0bba94af5f8 // indirect
)
