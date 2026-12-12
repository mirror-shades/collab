// Command collab-server runs the join endpoint and creates invites.
package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"collab/internal/fal"
	"collab/internal/pixellab"
	"collab/internal/server"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		serve(os.Args[2:])
	case "invite":
		invite(os.Args[2:])
	case "assets":
		assets(os.Args[2:])
	case "library":
		libraryCmd(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Print(`collab-server - join endpoint for the collab launcher

Usage:
  collab-server serve    run the join server
  collab-server invite   create an invite code
  collab-server assets   art spending (report) and the Pixel Lab balance
  collab-server library  add, list or remove free asset packs

Environment (flags win):
  COLLAB_ADDR          listen address (default :8080)
  COLLAB_DATA          data folder (default data)
  COLLAB_LIBRARY       free asset packs folder (default $COLLAB_DATA/library)
  COLLAB_PUBLIC_URL    public URL of this server
  COLLAB_FORGE_URL     forge URL (defaults to the public URL)
  COLLAB_ORG           forge organization that holds the games (default games)
  FORGE_ADMIN_TOKEN    forge admin token
  PIXELLAB_TOKEN       the studio's Pixel Lab API token; art is off without it
  FAL_KEY              the studio's fal.ai API key; sound, music and voices are off without it
`)
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func serve(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", env("COLLAB_ADDR", ":8080"), "listen address")
	dataDir := fs.String("data", env("COLLAB_DATA", "data"), "data folder")
	publicURL := fs.String("public-url", env("COLLAB_PUBLIC_URL", "http://127.0.0.1:8080"), "public URL of this server")
	forgeURL := fs.String("forge-url", env("COLLAB_FORGE_URL", ""), "forge URL (defaults to public-url)")
	org := fs.String("org", env("COLLAB_ORG", "games"), "forge organization that holds every game")
	libraryDir := fs.String("library", env("COLLAB_LIBRARY", ""), "free asset packs folder (default data/library)")
	adminToken := fs.String("admin-token", env("FORGE_ADMIN_TOKEN", ""), "forge admin token")
	pixellabToken := fs.String("pixellab-token", env("PIXELLAB_TOKEN", ""), "the studio's Pixel Lab API token")
	falKey := fs.String("fal-key", env("FAL_KEY", ""), "the studio's fal.ai API key")
	fs.Parse(args)

	if *adminToken == "" {
		log.Fatal("admin-token is required")
	}
	if *forgeURL == "" {
		*forgeURL = *publicURL
	}

	invites, err := server.OpenInvites(filepath.Join(*dataDir, "invites.json"))
	if err != nil {
		log.Fatal(err)
	}

	forge := server.NewForgejo(*forgeURL, *adminToken, *org)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	if err := forge.EnsureOrg(ctx); err != nil {
		log.Fatalf("forge setup: %v", err)
	}
	cancel()
	log.Printf("members join the %q team of %s/%s", server.TeamName, *forgeURL, *org)

	s := server.New(
		invites,
		forge,
		server.Config{PublicURL: *publicURL, ForgeURL: *forgeURL, Org: *org},
		server.NewLimiter(10, 10*time.Minute),
	)
	s.Games = server.NewGames(forge)

	libDir := *libraryDir
	if libDir == "" {
		libDir = filepath.Join(*dataDir, "library")
	}
	lib, err := server.OpenLibrary(libDir, forge)
	if err != nil {
		log.Fatal(err)
	}
	s.Library = lib
	log.Printf("%d free asset packs in %s", len(lib.List("", "")), libDir)

	if *pixellabToken != "" || *falKey != "" {
		jobs, err := server.OpenAssetJobs(filepath.Join(*dataDir, "asset-jobs.json"))
		if err != nil {
			log.Fatal(err)
		}
		ledger, err := server.OpenLedger(filepath.Join(*dataDir, "spend.jsonl"))
		if err != nil {
			log.Fatal(err)
		}
		var pl *pixellab.Client
		if *pixellabToken != "" {
			pl = pixellab.New(*pixellabToken)
			log.Printf("art generation on")
		} else {
			log.Printf("art generation off: no PIXELLAB_TOKEN")
		}
		s.Assets = server.NewAssets(pl, forge, jobs, ledger)
		if *falKey != "" {
			s.Assets.Fal = fal.New(*falKey)
			log.Printf("sound, music and voices on")
		} else {
			log.Printf("sound, music and voices off: no FAL_KEY")
		}
		go s.Assets.Sweep(context.Background(), 5*time.Minute)
		log.Printf("spending is recorded in %s", filepath.Join(*dataDir, "spend.jsonl"))
	} else {
		log.Printf("art and sound generation off: no PIXELLAB_TOKEN or FAL_KEY")
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// a join makes several forge calls, each with a 30s timeout
		WriteTimeout:   3 * time.Minute,
		IdleTimeout:    2 * time.Minute,
		MaxHeaderBytes: 1 << 16,
	}
	log.Printf("listening on %s", *addr)
	log.Fatal(srv.ListenAndServe())
}

func invite(args []string) {
	fs := flag.NewFlagSet("invite", flag.ExitOnError)
	dataDir := fs.String("data", env("COLLAB_DATA", "data"), "data folder")
	publicURL := fs.String("public-url", env("COLLAB_PUBLIC_URL", "http://127.0.0.1:8080"), "public URL of this server")
	ttl := fs.Duration("ttl", 7*24*time.Hour, "how long the invite lasts")
	fs.Parse(args)

	invites, err := server.OpenInvites(filepath.Join(*dataDir, "invites.json"))
	if err != nil {
		log.Fatal(err)
	}
	inv, err := invites.Create(*ttl)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("invite:  %s\nexpires: %s\nlink:    %s/join/%s\n",
		inv.Code,
		inv.ExpiresAt.Format(time.RFC1123),
		strings.TrimRight(*publicURL, "/"),
		inv.Code,
	)
}

func assets(args []string) {
	if len(args) == 0 {
		fmt.Print(`Usage:
  collab-server assets report    what each member has spent on art
  collab-server assets balance   the studio's Pixel Lab balance
`)
		os.Exit(2)
	}
	switch args[0] {
	case "report":
		assetsReport(args[1:])
	case "balance":
		assetsBalance(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown assets command %q\n", args[0])
		os.Exit(2)
	}
}

func assetsReport(args []string) {
	fs := flag.NewFlagSet("assets report", flag.ExitOnError)
	dataDir := fs.String("data", env("COLLAB_DATA", "data"), "data folder")
	since := fs.String("since", "", "only charges on or after this date (2006-01-02)")
	member := fs.String("member", "", "only this member")
	by := fs.String("by", "member", "group by member, game or kind")
	asCSV := fs.Bool("csv", false, "print every charge as CSV instead of totals")
	fs.Parse(args)

	entries, skipped, err := server.ReadLedger(filepath.Join(*dataDir, "spend.jsonl"))
	if err != nil {
		log.Fatal(err)
	}
	if skipped > 0 {
		fmt.Fprintf(os.Stderr, "warning: %d damaged lines skipped\n", skipped)
	}

	var from time.Time
	if *since != "" {
		if from, err = time.ParseInLocation("2006-01-02", *since, time.Local); err != nil {
			log.Fatalf("since: %v", err)
		}
	}
	var kept []server.SpendEntry
	for _, e := range entries {
		if !from.IsZero() && e.Time.Before(from) {
			continue
		}
		if *member != "" && !strings.EqualFold(e.Member, *member) {
			continue
		}
		kept = append(kept, e)
	}

	if *asCSV {
		w := csv.NewWriter(os.Stdout)
		w.Write([]string{"time", "member", "game", "kind", "status", "usd", "generations", "job_id", "description"})
		num := func(p *float64) string {
			if p == nil {
				return ""
			}
			return strconv.FormatFloat(*p, 'f', -1, 64)
		}
		for _, e := range kept {
			w.Write([]string{e.Time.Format(time.RFC3339), e.Member, e.Game, e.Kind, e.Status,
				num(e.USD), num(e.Generations), e.JobID, e.Description})
		}
		w.Flush()
		if err := w.Error(); err != nil {
			log.Fatal(err)
		}
		return
	}

	key := map[string]func(server.SpendEntry) string{
		"member": func(e server.SpendEntry) string { return e.Member },
		"game":   func(e server.SpendEntry) string { return e.Game },
		"kind":   func(e server.SpendEntry) string { return e.Kind },
	}[*by]
	if key == nil {
		log.Fatalf("by: want member, game or kind, not %q", *by)
	}

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	after := func(t time.Time) []server.SpendEntry {
		var out []server.SpendEntry
		for _, e := range kept {
			if !e.Time.Before(t) {
				out = append(out, e)
			}
		}
		return out
	}
	lookup := func(totals []server.SpendTotal) map[string]server.SpendTotal {
		m := map[string]server.SpendTotal{}
		for _, t := range totals {
			m[t.Key] = t
		}
		return m
	}
	all := server.SumSpend(kept, key)
	monthT := lookup(server.SumSpend(after(month), key))
	todayT := lookup(server.SumSpend(after(today), key))

	if len(all) == 0 {
		fmt.Println("no art spending recorded")
		return
	}
	cell := func(t server.SpendTotal) string {
		s := fmt.Sprintf("%s (%d)", server.FormatUSD(t.USD), t.Count)
		if t.Generations > 0 {
			s += fmt.Sprintf(" +%g gen", t.Generations)
		}
		return s
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "%s\ttotal\tthis month\ttoday\n", strings.ToUpper(*by))
	var sum server.SpendTotal
	for _, t := range all {
		name := t.Key
		if name == "" {
			name = "(none)"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", name, cell(t), cell(monthT[t.Key]), cell(todayT[t.Key]))
		sum.USD += t.USD
		sum.Count += t.Count
		sum.Generations += t.Generations
	}
	fmt.Fprintf(tw, "ALL\t%s\t\t\n", cell(sum))
	tw.Flush()
	fmt.Println("(n) = number of charges; gen = subscription generations; costs as Pixel Lab reported them")
}

func libraryCmd(args []string) {
	if len(args) == 0 {
		fmt.Print(`Usage:
  collab-server library add <folder> --id ID --name NAME [--author ...] [--license ...] [--source URL]
                                     [--description ...] [--tags a,b] [--replace]
  collab-server library list
  collab-server library remove <id>
`)
		os.Exit(2)
	}
	switch args[0] {
	case "add":
		libraryAdd(args[1:])
	case "list":
		libraryList(args[1:])
	case "remove":
		libraryRemove(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown library command %q\n", args[0])
		os.Exit(2)
	}
}

func openLibrary(dataDir, dir string) *server.Library {
	if dir == "" {
		dir = filepath.Join(dataDir, "library")
	}
	l, err := server.OpenLibrary(dir, nil)
	if err != nil {
		log.Fatal(err)
	}
	return l
}

func libraryAdd(args []string) {
	fs := flag.NewFlagSet("library add", flag.ExitOnError)
	dataDir := fs.String("data", env("COLLAB_DATA", "data"), "data folder")
	libDir := fs.String("library", env("COLLAB_LIBRARY", ""), "asset library folder (default data/library)")
	id := fs.String("id", "", "pack id, like kenney-platformer")
	name := fs.String("name", "", "pack name")
	author := fs.String("author", "", "who made it")
	license := fs.String("license", "", "license, like CC0-1.0 or CC-BY-4.0")
	source := fs.String("source", "", "where it came from (a URL)")
	description := fs.String("description", "", "what is in it")
	tags := fs.String("tags", "", "comma separated, like tiles,platformer")
	replace := fs.Bool("replace", false, "update the pack if the id is already there")
	pos := parseFlags(fs, args)
	if len(pos) != 1 {
		log.Fatal("usage: collab-server library add <folder> --id ID --name NAME")
	}
	src := pos[0]
	if *id == "" {
		*id = packSlug(filepath.Base(filepath.Clean(src)))
	}
	if err := server.CheckPackID(*id); err != nil {
		log.Fatal(err)
	}
	if *name == "" {
		*name = filepath.Base(filepath.Clean(src))
	}
	var tagList []string
	for _, t := range strings.Split(*tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			tagList = append(tagList, t)
		}
	}
	pack := server.Pack{
		ID: *id, Name: *name, Author: *author, License: *license,
		Source: *source, Description: *description, Tags: tagList,
	}
	l := openLibrary(*dataDir, *libDir)
	if err := l.AddPack(src, pack, *replace); err != nil {
		log.Fatal(err)
	}
	p, _ := l.Get(*id)
	fmt.Printf("added %s: %s (%d files, %s)\n", p.ID, p.Name, p.FileCount, humanBytes(p.Bytes))
}

func libraryList(args []string) {
	fs := flag.NewFlagSet("library list", flag.ExitOnError)
	dataDir := fs.String("data", env("COLLAB_DATA", "data"), "data folder")
	libDir := fs.String("library", env("COLLAB_LIBRARY", ""), "asset library folder (default data/library)")
	fs.Parse(args)

	l := openLibrary(*dataDir, *libDir)
	packs := l.List("", "")
	if len(packs) == 0 {
		fmt.Println("no asset packs")
		return
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "ID\tNAME\tLICENSE\tFILES\tSIZE\n")
	for _, p := range packs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\n", p.ID, p.Name, p.License, p.FileCount, humanBytes(p.Bytes))
	}
	tw.Flush()
}

func libraryRemove(args []string) {
	fs := flag.NewFlagSet("library remove", flag.ExitOnError)
	dataDir := fs.String("data", env("COLLAB_DATA", "data"), "data folder")
	libDir := fs.String("library", env("COLLAB_LIBRARY", ""), "asset library folder (default data/library)")
	pos := parseFlags(fs, args)
	if len(pos) != 1 {
		log.Fatal("usage: collab-server library remove <id>")
	}
	l := openLibrary(*dataDir, *libDir)
	if err := l.RemovePack(pos[0]); err != nil {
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

// packSlug turns a folder name into a pack id: "Kenney Platformer!" ->
// "kenney-platformer".
func packSlug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	id := strings.Trim(b.String(), "-")
	if len(id) > 64 {
		id = strings.Trim(id[:64], "-")
	}
	return id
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

func assetsBalance(args []string) {
	fs := flag.NewFlagSet("assets balance", flag.ExitOnError)
	token := fs.String("pixellab-token", env("PIXELLAB_TOKEN", ""), "the studio's Pixel Lab API token")
	fs.Parse(args)
	if *token == "" {
		log.Fatal("no PIXELLAB_TOKEN")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, err := pixellab.New(*token).Balance(ctx)
	if err != nil {
		log.Fatal(err)
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, b, "", "  ") != nil {
		pretty.Write(b)
	}
	fmt.Println(pretty.String())
}
