package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// `collab asset library ...` is the studio's shared asset library for the
// assistant: what other games shared, and getting it into this one.
//
//	collab asset library list [--kind K] [--search "words"]
//	collab asset library show <id>
//	collab asset library add <id> <folder> [name] [--replace]
//	collab asset library publish <draft> [--name N]
//	collab asset library remove <id>
//
// `drafts` (agentcmd.go) lists what this game made; publish shares one of
// those. Everything takes --json.

const libraryUsage = `usage: collab asset library list [--kind K] [--search "words"] | show <id> | add <id> <folder> [name] [--replace] | publish <draft> [--name N] | remove <id>`

// AgentLibraryItem is one shared asset as the commands print it.
type AgentLibraryItem struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	By          string   `json:"by,omitempty"`
	Game        string   `json:"game,omitempty"`
	Created     string   `json:"created,omitempty"`
	Files       []string `json:"files"`
}

func agentLibraryItem(it LibraryItem) AgentLibraryItem {
	out := AgentLibraryItem{
		ID: it.ID, Kind: it.Kind, Name: it.Name, Description: it.Description,
		By: it.By, Game: it.Game, Files: []string{},
	}
	if !it.Created.IsZero() {
		out.Created = it.Created.Local().Format("2006-01-02 15:04")
	}
	for _, f := range it.Files {
		out.Files = append(out.Files, f.Name)
	}
	return out
}

func runLibraryCommand(args []string, stdout, stderr io.Writer) int {
	args, asJSON := takeFlag(args, "--json")
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "collab: "+format+"\n", a...)
		return 1
	}
	printJSON := func(v any) int {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(v); err != nil {
			return fail("%v", err)
		}
		return 0
	}
	if len(args) == 0 {
		return fail("%s", libraryUsage)
	}
	c, err := libraryClient()
	if err != nil {
		return fail("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	sub, rest := args[0], args[1:]
	switch sub {
	case "list":
		rest, kinds, err := takeValue(rest, "--kind")
		if err != nil {
			return fail("%v", err)
		}
		rest, searches, err := takeValue(rest, "--search")
		if err != nil {
			return fail("%v", err)
		}
		if len(rest) != 0 {
			return fail("usage: collab asset library list [--kind K] [--search \"words\"]")
		}
		kind, search := last(kinds), strings.ToLower(last(searches))
		items, err := c.Library(ctx)
		if err != nil {
			return fail("%v", err)
		}
		list := []AgentLibraryItem{}
		for _, it := range items {
			if kind != "" && it.Kind != kind {
				continue
			}
			if search != "" && !strings.Contains(strings.ToLower(it.Name+" "+it.Description+" "+it.By), search) {
				continue
			}
			list = append(list, agentLibraryItem(fromLibrary(it)))
		}
		return outJSONOr(asJSON, printJSON, list, func() {
			if len(list) == 0 {
				fmt.Fprintln(stdout, "The studio library has nothing like that yet.")
				return
			}
			for _, it := range list {
				fmt.Fprintf(stdout, "- %s  %s %q", it.ID, it.Kind, it.Name)
				if it.By != "" {
					fmt.Fprintf(stdout, ", by %s", it.By)
				}
				fmt.Fprintln(stdout)
				if it.Description != "" {
					fmt.Fprintf(stdout, "    %s\n", it.Description)
				}
			}
		})
	case "show":
		if len(rest) != 1 {
			return fail("usage: collab asset library show <id>")
		}
		it, err := c.LibraryGet(ctx, rest[0])
		if err != nil {
			return fail("%v", err)
		}
		shown := agentLibraryItem(fromLibrary(it))
		return outJSONOr(asJSON, printJSON, shown, func() {
			fmt.Fprintf(stdout, "%s %q (%s)\n", shown.Kind, shown.Name, shown.ID)
			if shown.Description != "" {
				fmt.Fprintf(stdout, "Description: %s\n", shown.Description)
			}
			if shown.By != "" {
				fmt.Fprintf(stdout, "Shared by: %s\n", shown.By)
			}
			fmt.Fprintf(stdout, "Files: %s\n", strings.Join(shown.Files, ", "))
		})
	case "add":
		rest, replace := takeFlag(rest, "--replace")
		if len(rest) < 2 || len(rest) > 3 {
			return fail("usage: collab asset library add <id> <folder> [name] [--replace]")
		}
		game, err := assetGameDir()
		if err != nil {
			return fail("%v", err)
		}
		it, err := c.LibraryGet(ctx, rest[0])
		if err != nil {
			return fail("%v", err)
		}
		name := ""
		if len(rest) == 3 {
			name = rest[2]
		}
		where, err := addLibraryFiles(game, it, rest[1], name, replace)
		if err != nil {
			return fail("%v", err)
		}
		fmt.Fprintf(stdout, "Added to the game as %s\n", where)
		return 0
	case "publish":
		rest, names, err := takeValue(rest, "--name")
		if err != nil {
			return fail("%v", err)
		}
		if len(rest) != 1 {
			return fail("usage: collab asset library publish <draft> [--name N]")
		}
		game, err := assetGameDir()
		if err != nil {
			return fail("%v", err)
		}
		it, err := publishDraft(c, game, rest[0], last(names))
		if err != nil {
			return fail("%v", err)
		}
		fmt.Fprintf(stdout, "Shared with the studio as %s (%s).\n", it.ID, it.Name)
		return 0
	case "remove":
		if len(rest) != 1 {
			return fail("usage: collab asset library remove <id>")
		}
		if err := c.LibraryRemove(ctx, rest[0]); err != nil {
			return fail("%v", err)
		}
		fmt.Fprintln(stdout, "Removed from the studio library.")
		return 0
	}
	return fail("unknown library command %q\n%s", sub, libraryUsage)
}

// outJSONOr prints v as JSON when json is set, else runs text.
func outJSONOr(asJSON bool, printJSON func(any) int, v any, text func()) int {
	if asJSON {
		return printJSON(v)
	}
	text()
	return 0
}
