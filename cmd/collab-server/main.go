// Command collab-server runs the join endpoint and creates invites.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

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

Environment (flags win):
  COLLAB_ADDR          listen address (default :8080)
  COLLAB_DATA          data folder (default data)
  COLLAB_PUBLIC_URL    public URL of this server
  COLLAB_FORGE_URL     forge URL (defaults to the public URL)
  COLLAB_REPO_URL      game repository URL
  FORGE_ADMIN_TOKEN    forge admin token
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
	repoURL := fs.String("repo-url", env("COLLAB_REPO_URL", ""), "game repository URL")
	adminToken := fs.String("admin-token", env("FORGE_ADMIN_TOKEN", ""), "forge admin token")
	fs.Parse(args)

	if *repoURL == "" || *adminToken == "" {
		log.Fatal("repo-url and admin-token are required")
	}
	if *forgeURL == "" {
		*forgeURL = *publicURL
	}

	invites, err := server.OpenInvites(filepath.Join(*dataDir, "invites.json"))
	if err != nil {
		log.Fatal(err)
	}

	s := server.New(
		invites,
		server.NewForgejo(*forgeURL, *adminToken),
		server.Config{PublicURL: *publicURL, ForgeURL: *forgeURL, RepoURL: *repoURL},
		server.NewLimiter(10, 10*time.Minute),
	)

	log.Printf("listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, s.Handler()))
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
