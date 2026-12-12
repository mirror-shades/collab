// Command collab is the app: a window for making games together.
package main

import (
	"log"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

func main() {
	// `collab task ...` is for the assistant BUILD opens (see assistant.go);
	// it never opens the window.
	if len(os.Args) > 1 && os.Args[1] == "task" {
		os.Exit(runTaskCommand(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	// `collab asset ...` makes art and sound for it (see assetcmd.go).
	if len(os.Args) > 1 && os.Args[1] == "asset" {
		os.Exit(runAssetCommand(os.Args[2:], os.Stdout, os.Stderr))
	}
	// everything else the window does, for the assistant (see agentcmd.go)
	if len(os.Args) > 1 && agentCommands[os.Args[1]] {
		os.Exit(runAgentCommand(os.Args[1], os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}

	app := &App{}
	err := wails.Run(&options.App{
		Title:            "collab",
		Width:            1180,
		Height:           760,
		MinWidth:         860,
		MinHeight:        560,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 15, G: 43, B: 42, A: 1},
		OnStartup:        app.startup,
		Bind:             []any{app},
	})
	if err != nil {
		log.Fatal(err)
	}
}
