package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"text/tabwriter"

	"collab/internal/server"
)

// Third-party asset packs: the studio's catalog of free art and sound. A
// catalog entry is JSON with the archive link and file manifest; the server
// downloads and caches the files when someone first adds the pack.

func packsCmd(args []string) {
	if len(args) == 0 {
		fmt.Print(`Usage:
  collab-server packs add <pack.json> [--replace]
  collab-server packs inspect <pack.zip> --id ID --name NAME --kind KIND
                                   --author ... --license ... --source URL
                                   --archive URL [--prefix FOLDER]
                                   [--preview file.png] [--preview-entry path/in.zip]
  collab-server packs list
  collab-server packs warm <id>
  collab-server packs remove <id>

A pack.json is a catalog entry: name, kind, author, license, source page,
archive URL, sha256, and the files to take from the archive. See
docs/third-party-assets.md. "packs add -" reads stdin.
`)
		os.Exit(2)
	}
	switch args[0] {
	case "add":
		packsAdd(args[1:])
	case "inspect":
		packsInspect(args[1:])
	case "list":
		packsList(args[1:])
	case "warm":
		packsWarm(args[1:])
	case "remove":
		packsRemove(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown packs command %q\n", args[0])
		os.Exit(2)
	}
}

func openPacks(dataDir, dir string) *server.Packs {
	if dir == "" {
		dir = filepath.Join(dataDir, "packs")
	}
	p, err := server.OpenPacks(nil, dir)
	if err != nil {
		log.Fatal(err)
	}
	return p
}

func packsAdd(args []string) {
	fs := flag.NewFlagSet("packs add", flag.ExitOnError)
	dataDir := fs.String("data", env("COLLAB_DATA", "data"), "data folder")
	packsDir := fs.String("packs", env("COLLAB_PACKS", ""), "pack folder (default data/packs)")
	replace := fs.Bool("replace", false, "update the entry if the id is already there")
	pos := parseFlags(fs, args)
	if len(pos) != 1 {
		log.Fatal("usage: collab-server packs add <pack.json> [--replace]")
	}
	var b []byte
	var err error
	if pos[0] == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(pos[0])
	}
	if err != nil {
		log.Fatal(err)
	}
	var pack server.Pack
	if err := json.Unmarshal(b, &pack); err != nil {
		log.Fatalf("%s: %v", pos[0], err)
	}
	packs := openPacks(*dataDir, *packsDir)
	if err := packs.AddCatalog(pack, *replace); err != nil {
		log.Fatal(err)
	}
	added, _ := packs.Get(pack.ID)
	fmt.Printf("added %s: %s (%d files, %s) from %s\n",
		added.ID, added.Name, added.FileCount, humanBytes(added.Bytes), added.Archive)
	if packs.Cached(added.ID) {
		fmt.Println("its files are already cached on this server")
	} else {
		fmt.Println("its files will be downloaded from the source when someone first adds it; run `packs warm` to do it now")
	}
}

func packsList(args []string) {
	fs := flag.NewFlagSet("packs list", flag.ExitOnError)
	dataDir := fs.String("data", env("COLLAB_DATA", "data"), "data folder")
	packsDir := fs.String("packs", env("COLLAB_PACKS", ""), "pack folder (default data/packs)")
	fs.Parse(args)

	packs := openPacks(*dataDir, *packsDir)
	list := packs.List("", "")
	if len(list) == 0 {
		fmt.Println("no asset packs")
		return
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "ID\tKIND\tLICENSE\tAUTHOR\tFILES\tSIZE\tCACHED\tNAME\n")
	for _, p := range list {
		cached := "no"
		if packs.Cached(p.ID) {
			cached = "yes"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\t%s\t%s\n",
			p.ID, p.Kind, p.License, p.Author, p.FileCount, humanBytes(p.Bytes), cached, p.Name)
	}
	tw.Flush()
}

func packsWarm(args []string) {
	fs := flag.NewFlagSet("packs warm", flag.ExitOnError)
	dataDir := fs.String("data", env("COLLAB_DATA", "data"), "data folder")
	packsDir := fs.String("packs", env("COLLAB_PACKS", ""), "pack folder (default data/packs)")
	pos := parseFlags(fs, args)
	if len(pos) != 1 {
		log.Fatal("usage: collab-server packs warm <id>")
	}
	packs := openPacks(*dataDir, *packsDir)
	pack, err := packs.Warm(pos[0])
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("cached %s: %d files, %s\n", pack.ID, pack.FileCount, humanBytes(pack.Bytes))
}

func packsRemove(args []string) {
	fs := flag.NewFlagSet("packs remove", flag.ExitOnError)
	dataDir := fs.String("data", env("COLLAB_DATA", "data"), "data folder")
	packsDir := fs.String("packs", env("COLLAB_PACKS", ""), "pack folder (default data/packs)")
	pos := parseFlags(fs, args)
	if len(pos) != 1 {
		log.Fatal("usage: collab-server packs remove <id>")
	}
	if err := openPacks(*dataDir, *packsDir).RemovePack(pos[0]); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("removed %s\n", pos[0])
}

// parseFlags reads flags anywhere among args (Go's flag package stops at
// the first plain argument) and returns the plain arguments.
func parseFlags(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			log.Fatal(err)
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
