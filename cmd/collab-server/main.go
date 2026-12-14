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
	case "packs":
		packsCmd(os.Args[2:])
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
  collab-server packs    third-party asset packs (add, list, remove)

Environment (flags win):
  COLLAB_ADDR          listen address (default :8080)
  COLLAB_DATA          data folder (default data)
  COLLAB_PACKS         third-party pack folder (default data/packs)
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
	adminToken := fs.String("admin-token", env("FORGE_ADMIN_TOKEN", ""), "forge admin token")
	pixellabToken := fs.String("pixellab-token", env("PIXELLAB_TOKEN", ""), "the studio's Pixel Lab API token")
	falKey := fs.String("fal-key", env("FAL_KEY", ""), "the studio's fal.ai API key")
	packsDir := fs.String("packs", env("COLLAB_PACKS", ""), "third-party pack folder (default data/packs)")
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

	library, err := server.OpenLibrary(forge, filepath.Join(*dataDir, "library"))
	if err != nil {
		log.Fatal(err)
	}
	s.Library = library
	log.Printf("shared asset library in %s", filepath.Join(*dataDir, "library"))

	if *packsDir == "" {
		*packsDir = filepath.Join(*dataDir, "packs")
	}
	packs, err := server.OpenPacks(forge, *packsDir)
	if err != nil {
		log.Fatal(err)
	}
	s.Packs = packs
	log.Printf("third-party asset packs in %s", *packsDir)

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
