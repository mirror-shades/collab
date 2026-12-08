package main

import (
	"embed"
	"io/fs"
)

//go:embed all:frontend/dist
var embedded embed.FS

// assets is the built Svelte app, served by the Wails asset server.
var assets fs.FS

func init() {
	sub, err := fs.Sub(embedded, "frontend/dist")
	if err != nil {
		panic(err)
	}
	assets = sub
}
