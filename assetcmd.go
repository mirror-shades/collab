package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	_ "image/jpeg" // reference art may be a JPEG
	"image/png"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"collab/internal/art"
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
	// Pixel Lab takes reference art up to 256 px a side; bigger is
	// usually upscaled pixel art, which unzoom shrinks back first.
	maxReferenceSide = 256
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
}

func runAssetCommand(args []string, stdout, stderr io.Writer) int {
	usage := `usage: collab asset status | image | character | animate | tileset | unzoom (see AGENTS.md)`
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
	default:
		return fail(1, "unknown command %q\n%s", args[0], usage)
	}
	switch {
	case err == nil:
		return 0
	case errors.Is(err, art.ErrOff), errors.Is(err, art.ErrNoCredits):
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
		req["view"] = pixelLabView(*view)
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
	if err := c.free("character", name); err != nil {
		return err
	}
	req := c.common(desc, *seed)
	req["name"], req["size"], req["directions"] = name, *size, *dirs
	if *view != "" {
		req["view"] = pixelLabView(*view)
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
		req["view"] = pixelLabView(*view)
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
	png, err := c.unzoomBytes(in)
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
func (c *assetCmd) run(kind, name, desc string, req, settings map[string]any) error {
	res, err := c.client.Start(c.ctx, kind, req)
	if err != nil {
		return err
	}
	if res.Status == "processing" {
		fmt.Fprintf(c.stdout, "Drawing %s %q; this can take a few minutes.\n", kindWord(kind), name)
	}
	res, err = c.client.Wait(c.ctx, res, assetPoll, func(d time.Duration) {
		fmt.Fprintf(c.stdout, "still drawing... %ds\n", int(d.Seconds()))
	})
	if err != nil {
		return err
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
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("%s is not a PNG or JPEG: %v", path, err)
	}
	if cfg.Width <= maxReferenceSide && cfg.Height <= maxReferenceSide {
		if format == "png" {
			return b, nil
		}
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %v", path, err)
		}
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	fmt.Fprintf(c.stdout, "%s is %dx%d; shrinking it to true pixel size first.\n", path, cfg.Width, cfg.Height)
	b, err = c.unzoomBytes(b)
	if err != nil {
		return nil, err
	}
	if cfg, _, err = image.DecodeConfig(bytes.NewReader(b)); err == nil &&
		(cfg.Width > maxReferenceSide || cfg.Height > maxReferenceSide) {
		return nil, fmt.Errorf("%s is still %dx%d after shrinking; use art at most %d pixels a side",
			path, cfg.Width, cfg.Height, maxReferenceSide)
	}
	return b, nil
}

func (c *assetCmd) unzoomBytes(in []byte) ([]byte, error) {
	req := c.common("", -1)
	req["image"] = in
	res, err := c.client.Start(c.ctx, "unzoom", req)
	if err != nil {
		return nil, err
	}
	if len(res.Images) != 1 {
		return nil, fmt.Errorf("unzoom sent %d images, want 1", len(res.Images))
	}
	return res.Images[0].PNG, nil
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

// pixelLabView accepts low-top-down for Pixel Lab's "low top-down".
func pixelLabView(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "low-top-down", "high-top-down":
		return strings.Replace(v, "-", " ", 1)
	}
	return v
}

func kindWord(kind string) string {
	if kind == "animate" {
		return "animation"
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
