package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"collab/internal/packs"
)

// `collab asset packs ...` is the third-party catalog for the assistant:
// free packs the studio curated, and adding one to this game.
//
//	collab asset packs [query] [--tag T]
//	collab asset packs show <id>
//	collab asset packs add <id> [--into folder] [--name n] [--force]
//
// Everything takes --json.

const packsUsage = `usage: collab asset packs [list [query] [--tag T]] | show <id> | add <id> [--into folder] [--name n] [--force]`

func packsCmdClient() (*packs.Client, error) {
	server, token, _ := assetServer()
	return packs.NewClient(server, token)
}

func runPacksCommand(args []string, stdout, stderr io.Writer) int {
	args, asJSON := takeFlag(args, "--json")
	failCode := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "collab: "+format+"\n", a...)
		return code
	}
	fail := func(format string, a ...any) int { return failCode(1, format, a...) }
	packsFail := func(err error) int {
		if errors.Is(err, packs.ErrOff) {
			return failCode(2, "%v", err)
		}
		return fail("%v", err)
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
		args = []string{"list"}
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "list", "show", "add":
	default:
		// `asset packs knight` is the common case: search.
		sub, rest = "list", args
	}

	c, err := packsCmdClient()
	if err != nil {
		return fail("%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	switch sub {
	case "list":
		rest, tagArgs, err := takeValue(rest, "--tag")
		if err != nil {
			return fail("%v", err)
		}
		q := strings.ToLower(strings.Join(rest, " "))
		tag := strings.ToLower(last(tagArgs))
		idx, err := c.List(ctx, "")
		if err != nil {
			return packsFail(err)
		}
		found := []packs.Pack{}
		for _, p := range idx.Packs {
			if tag != "" && !hasPackTag(p, tag) {
				continue
			}
			if q != "" {
				hay := strings.ToLower(strings.Join([]string{p.ID, p.Name, p.Author, p.Description, strings.Join(p.Tags, " ")}, " "))
				if !strings.Contains(hay, q) {
					continue
				}
			}
			found = append(found, p)
		}
		if asJSON {
			return printJSON(found)
		}
		if len(found) == 0 {
			fmt.Fprintln(stdout, "No third-party asset packs match.")
			return 0
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintf(tw, "ID\tKIND\tNAME\tAUTHOR\tLICENSE\tFILES\tSIZE\n")
		for _, p := range found {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%s\n",
				p.ID, p.Kind, p.Name, p.Author, p.License, p.FileCount, packBytes(p.Bytes))
		}
		tw.Flush()
		return 0

	case "show":
		if len(rest) != 1 {
			return fail("%s", packsUsage)
		}
		p, err := c.Get(ctx, rest[0])
		if err != nil {
			return packsFail(err)
		}
		if asJSON {
			return printJSON(p)
		}
		fmt.Fprintf(stdout, "%s — %s\n%s · %s · %s · %d files\nFrom %s\n",
			p.Name, p.ID, p.Kind, p.Author, p.License, len(p.Files), p.Source)
		if p.Description != "" {
			fmt.Fprintln(stdout, p.Description)
		}
		if len(p.Tags) > 0 {
			fmt.Fprintf(stdout, "Tags: %s\n", strings.Join(p.Tags, ", "))
		}
		fmt.Fprintln(stdout, "Files:")
		for _, f := range p.Files {
			fmt.Fprintf(stdout, "  %s (%s)\n", f.Path, packBytes(f.Size))
		}
		return 0

	case "add":
		rest, into, err := takeValue(rest, "--into")
		if err != nil {
			return fail("%v", err)
		}
		rest, names, err := takeValue(rest, "--name")
		if err != nil {
			return fail("%v", err)
		}
		rest, force := takeFlag(rest, "--force")
		if len(rest) != 1 {
			return fail("%s", packsUsage)
		}
		game, err := assetGameDir()
		if err != nil {
			return fail("%v", err)
		}
		where, err := addPackToGame(game, c, rest[0], last(into), last(names), force)
		if err != nil {
			return packsFail(err)
		}
		if asJSON {
			return printJSON(map[string]string{"path": where})
		}
		fmt.Fprintf(stdout, "Added the pack at %s. Its credit is in CREDITS.md; commit it with your work.\n", where)
		return 0
	}
	return fail("unknown packs command %q\n%s", sub, packsUsage)
}

func hasPackTag(p packs.Pack, tag string) bool {
	for _, t := range p.Tags {
		if strings.ToLower(t) == tag {
			return true
		}
	}
	return false
}

func packBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
