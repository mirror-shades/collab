package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"collab/internal/art"
	"collab/internal/fal"
	"collab/internal/library"
)

// `collab asset ...` makes pixel art for the assistant (AGENTS.md
// documents it). The studio server holds the Pixel Lab key and pays; the
// app signs in with the member's own forge token, waits for the art and
// saves it under assets/generated/ in the game:
//
//	collab asset status
//	collab asset image     <name> "description" [--size 32x32] [--view side] [--no-bg] [--best] [--seed N]
//	collab asset character <name> "description" [--size 64] [--directions 8] [--view low-top-down] [--ref file.png]
//	collab asset animate   <name> "action" --from file.png [--frames 8]
//	collab asset tileset   <name> "lower" "upper" [--transition "..."] [--tile 16] [--view high-top-down]
//	collab asset unzoom    <in.png> <out.png>
//
// Exit codes: 0 done, 1 failed, 2 art is off or out of credits (no point
// retrying).

const (
	assetPollEvery = 5 * time.Second
	assetMaxWait   = 15 * time.Minute
)

// these are swapped in tests
var (
	assetServer = func() (server, token, member string) {
		cfg := (&App{}).snapshot()
		server = cfg.ServerURL
		if server == "" {
			server = StudioServer
		}
		return server, cfg.Token, personName(cfg)
	}
	assetGameDir = func() (string, error) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		if dir, ok := art.FindGame(wd); ok {
			return dir, nil
		}
		if g := (&App{}).snapshot().GameDir; g != "" {
			return g, nil
		}
		return "", fmt.Errorf("run this inside the game's folder")
	}
	assetPoll = assetPollEvery
)

type assetCmd struct {
	ctx    context.Context
	client *art.Client
	game   string
	member string
	stdout io.Writer
	stderr io.Writer
	args   []string // as typed, for asset.json
	// edit: the server route, and the names the results keep
	endpoint  string
	editNames []string
}

func runAssetCommand(args []string, stdout, stderr io.Writer) int {
	usage := `usage: collab asset status | image | character | animate | tileset | edit | unzoom | sound | music | voice | library (see AGENTS.md)`
	fail := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "collab: "+format+"\n", a...)
		return code
	}
	if len(args) == 0 {
		return fail(1, "%s", usage)
	}

	server, token, member := assetServer()
	client, err := art.NewClient(server, token)
	if err != nil {
		return fail(1, "%v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, assetMaxWait)
	defer cancel()

	if args[0] == "status" {
		on, err := client.Enabled(ctx)
		if err != nil {
			return fail(1, "%v", err)
		}
		if !on {
			fmt.Fprintln(stdout, "Art generation is off on the studio server.")
			return 2
		}
		fmt.Fprintln(stdout, "Art generation is on.")
		return 0
	}

	game, err := assetGameDir()
	if err != nil {
		return fail(1, "%v", err)
	}
	c := &assetCmd{ctx: ctx, client: client, game: game, member: member, stdout: stdout, stderr: stderr, args: args}

	switch args[0] {
	case "image":
		err = c.image(args[1:])
	case "character":
		err = c.character(args[1:])
	case "animate":
		err = c.animate(args[1:])
	case "tileset":
		err = c.tileset(args[1:])
	case "unzoom":
		err = c.unzoom(args[1:])
	case "edit":
		err = c.edit(args[1:])
	case "sound":
		err = c.sound(args[1:])
	case "music":
		err = c.music(args[1:])
	case "voice":
		err = c.voice(args[1:])
	case "library":
		err = c.library(args[1:])
	default:
		return fail(1, "unknown command %q\n%s", args[0], usage)
	}
	switch {
	case err == nil:
		return 0
	case errors.Is(err, art.ErrOff), errors.Is(err, library.ErrOff), art.NoCredits(err):
		return fail(2, "%v", err)
	}
	return fail(1, "%v", err)
}

// parse reads flags anywhere among the arguments and returns the rest.
func parse(fs *flag.FlagSet, args []string, want int, usage string) ([]string, error) {
	fs.SetOutput(io.Discard)
	if fs.Lookup("replace") == nil {
		fs.Bool("replace", false, "make it again over the old one")
	}
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, fmt.Errorf("%v\nusage: %s", err, usage)
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	if len(pos) != want {
		return nil, fmt.Errorf("usage: %s", usage)
	}
	for i := range pos {
		pos[i] = strings.TrimSpace(pos[i])
		if pos[i] == "" {
			return nil, fmt.Errorf("usage: %s", usage)
		}
	}
	return pos, nil
}

// common is what every request sends besides its own fields.
func (c *assetCmd) common(description string, seed int) map[string]any {
	m := map[string]any{"game": filepath.Base(c.game), "description": description}
	if seed >= 0 {
		m["seed"] = seed
	}
	return m
}

func (c *assetCmd) image(args []string) error {
	const usage = `collab asset image <name> "description" [--size 32x32] [--view side|low-top-down|high-top-down] [--no-bg] [--best] [--seed N]`
	fs := flag.NewFlagSet("image", flag.ContinueOnError)
	size := fs.String("size", "32x32", "width x height")
	view := fs.String("view", "", "camera")
	noBG := fs.Bool("no-bg", false, "transparent background")
	best := fs.Bool("best", false, "slower, better model")
	seed := fs.Int("seed", -1, "repeatable result")
	pos, err := parse(fs, args, 2, usage)
	if err != nil {
		return err
	}
	name, desc := pos[0], pos[1]
	if err := c.free("image", name); err != nil {
		return err
	}
	w, h, err := parseSize(*size)
	if err != nil {
		return err
	}
	req := c.common(desc, *seed)
	req["width"], req["height"], req["no_background"] = w, h, *noBG
	if *view != "" {
		req["view"] = art.View(*view)
	}
	if *best {
		req["quality"] = "best"
	}
	settings := map[string]any{"size": fmt.Sprintf("%dx%d", w, h), "view": *view, "no_background": *noBG, "best": *best}
	return c.run("image", name, desc, req, settings)
}

func (c *assetCmd) character(args []string) error {
	const usage = `collab asset character <name> "description" [--size 64] [--directions 4|8] [--view low-top-down|high-top-down|side] [--ref file.png] [--seed N]`
	fs := flag.NewFlagSet("character", flag.ContinueOnError)
	size := fs.Int("size", 64, "sprite size, 32 to 256")
	dirs := fs.Int("directions", 8, "4 or 8")
	view := fs.String("view", "", "camera")
	ref := fs.String("ref", "", "south-facing reference art")
	seed := fs.Int("seed", -1, "repeatable result")
	pos, err := parse(fs, args, 2, usage)
	if err != nil {
		return err
	}
	name, desc := pos[0], pos[1]
	if *dirs == 4 && *ref == "" {
		return fmt.Errorf("--directions 4 needs --ref (your own south-facing sprite); from a description Pixel Lab always draws 8")
	}
	if err := c.free("character", name); err != nil {
		return err
	}
	req := c.common(desc, *seed)
	req["name"], req["size"], req["directions"] = name, *size, *dirs
	if *view != "" {
		req["view"] = art.View(*view)
	}
	if *ref != "" {
		png, err := c.reference(*ref)
		if err != nil {
			return err
		}
		req["reference"] = png
	}
	settings := map[string]any{"size": *size, "directions": *dirs, "view": *view, "ref": c.gamePath(*ref)}
	return c.run("character", name, desc, req, settings)
}

func (c *assetCmd) animate(args []string) error {
	const usage = `collab asset animate <name> "action" --from file.png [--frames 4-16, even] [--seed N]`
	fs := flag.NewFlagSet("animate", flag.ContinueOnError)
	from := fs.String("from", "", "the first frame")
	frames := fs.Int("frames", 8, "frame count")
	seed := fs.Int("seed", -1, "repeatable result")
	pos, err := parse(fs, args, 2, usage)
	if err != nil {
		return err
	}
	if *from == "" {
		return fmt.Errorf("--from is required (for a character: assets/generated/characters/<name>/<direction>.png)\nusage: %s", usage)
	}
	name, action := pos[0], pos[1]
	if err := c.free("animate", name); err != nil {
		return err
	}
	png, err := c.reference(*from)
	if err != nil {
		return err
	}
	req := c.common(action, *seed)
	req["first_frame"], req["frames"] = png, *frames
	settings := map[string]any{"from": c.gamePath(*from), "frames": *frames}
	return c.run("animate", name, action, req, settings)
}

func (c *assetCmd) tileset(args []string) error {
	const usage = `collab asset tileset <name> "lower terrain" "upper terrain" [--transition "..."] [--tile 16|24|32|64] [--view high-top-down|low-top-down] [--seed N]`
	fs := flag.NewFlagSet("tileset", flag.ContinueOnError)
	transition := fs.String("transition", "", "what sits between the two")
	tile := fs.Int("tile", 16, "tile size")
	view := fs.String("view", "", "camera")
	seed := fs.Int("seed", -1, "repeatable result")
	pos, err := parse(fs, args, 3, usage)
	if err != nil {
		return err
	}
	name, lower, upper := pos[0], pos[1], pos[2]
	if err := c.free("tileset", name); err != nil {
		return err
	}
	desc := lower + " / " + upper
	req := c.common(desc, *seed)
	req["lower"], req["upper"], req["transition"], req["tile"] = lower, upper, *transition, *tile
	if *view != "" {
		req["view"] = art.View(*view)
	}
	settings := map[string]any{"lower": lower, "upper": upper, "transition": *transition, "tile": *tile, "view": *view}
	return c.run("tileset", name, desc, req, settings)
}

func (c *assetCmd) unzoom(args []string) error {
	const usage = `collab asset unzoom <in.png> <out.png>`
	fs := flag.NewFlagSet("unzoom", flag.ContinueOnError)
	pos, err := parse(fs, args, 2, usage)
	if err != nil {
		return err
	}
	in, err := os.ReadFile(pos[0])
	if err != nil {
		return err
	}
	out := c.inGame(pos[1])
	if !art.Inside(c.game, out) {
		return fmt.Errorf("%s is outside the game folder", pos[1])
	}
	png, err := c.client.Unzoom(c.ctx, in, filepath.Base(c.game))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(out, png, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "Saved %s\n", filepath.ToSlash(relTo(c.game, out)))
	return nil
}

// run asks for the art, waits, saves it and says where.
func (c *assetCmd) sound(args []string) error {
	const usage = `collab asset sound <name> "description" [--seconds 2]`
	fs := flag.NewFlagSet("sound", flag.ContinueOnError)
	seconds := fs.Float64("seconds", 2, "length, 0.5 to 30")
	pos, err := parse(fs, args, 2, usage)
	if err != nil {
		return err
	}
	name, desc := pos[0], pos[1]
	if err := c.free("sound", name); err != nil {
		return err
	}
	req := c.common(desc, -1)
	req["seconds"] = *seconds
	return c.run("sound", name, desc, req, map[string]any{"seconds": *seconds})
}

func (c *assetCmd) music(args []string) error {
	const usage = `collab asset music <name> "style and mood" [--seconds 60] [--vocals] [--seed N]`
	fs := flag.NewFlagSet("music", flag.ContinueOnError)
	seconds := fs.Float64("seconds", 60, "length, 5 to 180")
	vocals := fs.Bool("vocals", false, "with singing (made-up lyrics)")
	seed := fs.Int("seed", -1, "repeatable result")
	pos, err := parse(fs, args, 2, usage)
	if err != nil {
		return err
	}
	name, desc := pos[0], pos[1]
	if err := c.free("music", name); err != nil {
		return err
	}
	req := c.common(desc, *seed)
	req["seconds"], req["vocals"] = *seconds, *vocals
	return c.run("music", name, desc, req, map[string]any{"seconds": *seconds, "vocals": *vocals})
}

func (c *assetCmd) voice(args []string) error {
	const usage = `collab asset voice <name> "the line to say" [--voice af_heart] [--speed 1]`
	fs := flag.NewFlagSet("voice", flag.ContinueOnError)
	voice := fs.String("voice", "af_heart", "who says it")
	speed := fs.Float64("speed", 1, "0.5 to 2")
	pos, err := parse(fs, args, 2, usage)
	if err != nil {
		return err
	}
	name, line := pos[0], pos[1]
	if !slices.Contains(fal.Voices, *voice) {
		return fmt.Errorf("unknown voice %q; af_ voices are women, am_ men: %s", *voice, strings.Join(fal.Voices, ", "))
	}
	if err := c.free("voice", name); err != nil {
		return err
	}
	req := c.common(line, -1)
	req["voice"], req["speed"] = *voice, *speed
	return c.run("voice", name, line, req, map[string]any{"voice": *voice, "speed": *speed})
}

// library lists the free asset packs on the studio server, or copies one
// into the game with its attribution.
func (c *assetCmd) library(args []string) error {
	server, token, _ := assetServer()
	lc, err := library.NewClient(server, token)
	if err != nil {
		return err
	}
	if len(args) == 0 || args[0] == "list" {
		return c.libraryList(lc, args)
	}
	if args[0] == "get" {
		return c.libraryGet(lc, args[1:])
	}
	return fmt.Errorf("usage: collab asset library [list [query]] [--tag T] | get <pack> [--into folder] [--force]")
}

func (c *assetCmd) libraryList(lc *library.Client, args []string) error {
	if len(args) > 0 && args[0] == "list" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("library list", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tag := fs.String("tag", "", "only packs with this tag")
	q := fs.String("q", "", "search names, descriptions and tags")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%v\nusage: collab asset library [list [query]] [--tag T]", err)
	}
	query := *q
	if fs.NArg() > 0 {
		query = strings.Join(fs.Args(), " ")
	}
	packs, err := lc.List(c.ctx, query, *tag)
	if err != nil {
		return err
	}
	if len(packs) == 0 {
		fmt.Fprintln(c.stdout, "No asset packs match.")
		return nil
	}
	for _, p := range packs {
		line := p.ID + "  " + p.Name
		if p.License != "" {
			line += "  (" + p.License + ")"
		}
		if p.FileCount > 0 {
			line += fmt.Sprintf("  %d files", p.FileCount)
		}
		fmt.Fprintln(c.stdout, line)
	}
	return nil
}

func (c *assetCmd) libraryGet(lc *library.Client, args []string) error {
	const usage = `collab asset library get <pack> [--into folder] [--force]`
	fs := flag.NewFlagSet("library get", flag.ContinueOnError)
	into := fs.String("into", "", "where in the game (default assets/library/<pack>)")
	force := fs.Bool("force", false, "write over files that are already there")
	pos, err := parse(fs, args, 1, usage)
	if err != nil {
		return err
	}
	id := pos[0]
	pack, err := lc.Get(c.ctx, id)
	if err != nil {
		return err
	}
	if len(pack.Files) == 0 {
		return fmt.Errorf("pack %s has no files", id)
	}

	rel := strings.TrimSpace(*into)
	if rel == "" {
		rel = "assets/library/" + id
	}
	dest := filepath.Join(c.game, filepath.FromSlash(rel))
	if !art.Inside(c.game, dest) {
		return fmt.Errorf("%s is outside the game folder", rel)
	}
	if _, err := os.Stat(dest); err == nil && !*force {
		return fmt.Errorf("%s already exists: pass --force to write over it", filepath.ToSlash(rel))
	}

	for _, f := range pack.Files {
		b, err := lc.Download(c.ctx, id, f.Path)
		if err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}
		target := filepath.Join(dest, filepath.FromSlash(f.Path))
		if !art.Inside(dest, target) {
			return fmt.Errorf("%s is outside the pack", f.Path)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, b, 0o644); err != nil {
			return err
		}
	}

	meta := map[string]any{
		"id": pack.ID, "name": pack.Name, "author": pack.Author,
		"license": pack.License, "source": pack.Source, "description": pack.Description,
	}
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dest, "library.json"), append(b, '\n'), 0o644); err != nil {
		return err
	}

	fmt.Fprintf(c.stdout, "Saved %d files from %q to %s/\n", len(pack.Files), pack.Name, filepath.ToSlash(rel))
	fmt.Fprintf(c.stdout, "Credit it in CREDITS.md: %s", pack.Name)
	if pack.Author != "" {
		fmt.Fprintf(c.stdout, " by %s", pack.Author)
	}
	if pack.License != "" {
		fmt.Fprintf(c.stdout, ", %s", pack.License)
	}
	if pack.Source != "" {
		fmt.Fprintf(c.stdout, ", %s", pack.Source)
	}
	fmt.Fprintln(c.stdout)
	return nil
}

// edit changes existing art from a sentence; the result is a new piece of
// the same kind, its pictures named like the originals.
func (c *assetCmd) edit(args []string) error {
	const usage = `collab asset edit <new name> "what to change" --from <file.png or folder> [--seed N]`
	fs := flag.NewFlagSet("edit", flag.ContinueOnError)
	from := fs.String("from", "", "the picture, or a folder of them (a character, an animation)")
	seed := fs.Int("seed", -1, "repeatable result")
	pos, err := parse(fs, args, 2, usage)
	if err != nil {
		return err
	}
	if *from == "" {
		return fmt.Errorf("--from is required\nusage: %s", usage)
	}
	name, change := pos[0], pos[1]
	pics, kind, err := art.LoadPictures(c.inGame(*from))
	if err != nil {
		return err
	}
	if err := c.free(kind, name); err != nil {
		return err
	}
	req := art.EditBody(filepath.Base(c.game), change, pics)
	if *seed >= 0 {
		req["seed"] = *seed
	}
	c.endpoint = "edit"
	for _, p := range pics {
		c.editNames = append(c.editNames, p.Name)
	}
	return c.run(kind, name, change, req, map[string]any{"edit_of": c.gamePath(*from)})
}

func (c *assetCmd) run(kind, name, desc string, req, settings map[string]any) error {
	endpoint := kind
	if c.endpoint != "" {
		endpoint = c.endpoint
	}
	res, err := c.client.Start(c.ctx, endpoint, req)
	if err != nil {
		return err
	}
	if res.Status == "processing" {
		verb := "Drawing"
		if art.Audio(kind) {
			verb = "Making"
		}
		fmt.Fprintf(c.stdout, "%s %s %q; this can take a few minutes.\n", verb, kindWord(kind), name)
	}
	res, err = c.client.Wait(c.ctx, res, assetPoll, func(d time.Duration) {
		fmt.Fprintf(c.stdout, "still working... %ds\n", int(d.Seconds()))
	})
	if err != nil {
		return err
	}
	if c.editNames != nil {
		art.NameEdited(res, c.editNames)
	}
	if art.Audio(kind) && len(res.Images) == 1 {
		res.Images[0].Name = name // sounds/jump/jump.wav
	}
	for k, v := range settings {
		if v == "" || v == false {
			delete(settings, k)
		}
	}
	rec := art.Record{
		Kind: kind, Name: name, Description: desc, Settings: settings,
		Command: append([]string{"asset"}, c.args...), By: c.member,
		Created: time.Now().UTC().Truncate(time.Second), Job: res.Job,
	}
	replace := hasFlag(c.args, "--replace")
	dir, err := art.Save(c.game, rec, res, replace)
	if err != nil {
		return err
	}
	files, _ := os.ReadDir(dir)
	var names []string
	for _, f := range files {
		names = append(names, f.Name())
	}
	fmt.Fprintf(c.stdout, "Saved %d files to %s/: %s\n", len(names),
		filepath.ToSlash(relTo(c.game, dir)), strings.Join(names, ", "))
	return nil
}

// free checks the name, and that it is unused unless --replace was given,
// before anything is spent.
func (c *assetCmd) free(kind, name string) error {
	if err := art.CheckName(name); err != nil {
		return err
	}
	if hasFlag(c.args, "--replace") {
		return nil
	}
	dir := art.Dir(c.game, kind, name)
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s already exists: pick another name, or add --replace to make it again",
			filepath.ToSlash(relTo(c.game, dir)))
	}
	return nil
}

// reference reads art to start from, shrinking upscaled pixel art first.
func (c *assetCmd) reference(path string) ([]byte, error) {
	b, err := os.ReadFile(c.inGame(path))
	if err != nil {
		return nil, err
	}
	out, shrunk, err := c.client.Reference(c.ctx, b, filepath.Base(c.game))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if shrunk {
		fmt.Fprintf(c.stdout, "Shrank %s to true pixel size first.\n", path)
	}
	return out, nil
}

func (c *assetCmd) inGame(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	wd, err := os.Getwd()
	if err != nil || !art.Inside(c.game, wd) && wd != c.game {
		wd = c.game
	}
	return filepath.Join(wd, p)
}

// gamePath is p as asset.json records it: relative to the game, with /.
func (c *assetCmd) gamePath(p string) string {
	if p == "" {
		return ""
	}
	return filepath.ToSlash(relTo(c.game, c.inGame(p)))
}

func parseSize(s string) (int, int, error) {
	ws, hs, ok := strings.Cut(strings.ToLower(s), "x")
	if !ok {
		hs = ws
	}
	w, err1 := strconv.Atoi(ws)
	h, err2 := strconv.Atoi(hs)
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("--size should look like 32x32 or 64")
	}
	return w, h, nil
}

func kindWord(kind string) string {
	switch kind {
	case "animate":
		return "animation"
	case "voice":
		return "voice line"
	}
	return kind
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag || a == flag+"=true" {
			return true
		}
	}
	return false
}

func relTo(base, p string) string {
	if r, err := filepath.Rel(base, p); err == nil {
		return r
	}
	return p
}
