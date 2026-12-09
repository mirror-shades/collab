package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/png" // edit checks picture sizes
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"collab/internal/fal"
	"collab/internal/pixellab"
)

// MemberAuth says which member a forge token belongs to, or ErrBadToken.
type MemberAuth interface {
	Member(ctx context.Context, token string) (string, error)
}

// Assets generates pixel art with the studio's Pixel Lab account on
// behalf of members. The Pixel Lab token stays here; members prove who
// they are with the forge token the app already has.
type Assets struct {
	PL     *pixellab.Client // nil: no art
	Fal    *fal.Client      // nil: no sound, music or voices
	Auth   MemberAuth
	Jobs   *AssetJobStore
	Ledger *Ledger

	// UnsettledAfter is how long a job may go without finishing before the
	// sweep records it at the price quoted when it started.
	UnsettledAfter time.Duration

	mu    sync.Mutex
	seen  map[string]authHit // sha256(token) -> member
	clock func() time.Time
}

type authHit struct {
	member  string
	expires time.Time
}

const (
	authCacheFor     = 5 * time.Minute
	maxAssetBody     = 8 << 20 // reference images arrive as base64
	maxDescription   = 2000
	defaultUnsettled = 24 * time.Hour
)

// NewAssets wires up asset generation.
func NewAssets(pl *pixellab.Client, auth MemberAuth, jobs *AssetJobStore, ledger *Ledger) *Assets {
	return &Assets{
		PL: pl, Auth: auth, Jobs: jobs, Ledger: ledger,
		UnsettledAfter: defaultUnsettled,
		seen:           map[string]authHit{},
		clock:          time.Now,
	}
}

func (a *Assets) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/assets/jobs/{id}", a.member(a.handleJob))
	mux.HandleFunc("DELETE /api/assets/jobs/{id}", a.member(a.handleCancel))
	mux.HandleFunc("GET /api/assets/mine", a.member(a.handleMine))
	if a.Fal != nil {
		a.soundRoutes(mux)
	}
	if a.PL == nil {
		return
	}
	mux.HandleFunc("POST /api/assets/image", a.member(a.handleImage))
	mux.HandleFunc("POST /api/assets/character", a.member(a.handleCharacter))
	mux.HandleFunc("POST /api/assets/animate", a.member(a.handleAnimate))
	mux.HandleFunc("POST /api/assets/tileset", a.member(a.handleTileset))
	mux.HandleFunc("POST /api/assets/unzoom", a.member(a.handleUnzoom))
	mux.HandleFunc("POST /api/assets/edit", a.member(a.handleEdit))
}

type memberHandler func(w http.ResponseWriter, r *http.Request, member string)

// member checks the forge token in "Authorization: token <t>".
func (a *Assets) member(h memberHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "token ")
		token = strings.TrimSpace(token)
		if !ok || token == "" {
			writeError(w, http.StatusUnauthorized, "sign in first")
			return
		}
		sum := sha256.Sum256([]byte(token))
		key := hex.EncodeToString(sum[:])

		a.mu.Lock()
		hit, cached := a.seen[key]
		a.mu.Unlock()
		if !cached || a.clock().After(hit.expires) {
			m, err := a.Auth.Member(r.Context(), token)
			if err != nil {
				if errors.Is(err, ErrBadToken) {
					writeError(w, http.StatusUnauthorized, "token not recognized")
					return
				}
				log.Printf("assets: checking a token: %v", err)
				writeError(w, http.StatusBadGateway, "could not reach the forge")
				return
			}
			hit = authHit{member: m, expires: a.clock().Add(authCacheFor)}
			a.mu.Lock()
			for k, v := range a.seen {
				if a.clock().After(v.expires) {
					delete(a.seen, k)
				}
			}
			a.seen[key] = hit
			a.mu.Unlock()
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxAssetBody)
		h(w, r, hit.member)
	}
}

// common is in every generate request.
type common struct {
	Game        string `json:"game"`
	Description string `json:"description"`
	Seed        *int   `json:"seed"`
}

func (c *common) check(needDescription bool) string {
	c.Game = strings.TrimSpace(c.Game)
	if len(c.Game) > 100 {
		c.Game = c.Game[:100]
	}
	c.Description = strings.TrimSpace(c.Description)
	if needDescription && c.Description == "" {
		return "description is required"
	}
	if len(c.Description) > maxDescription {
		return fmt.Sprintf("description is longer than %d characters", maxDescription)
	}
	return ""
}

// AssetImage is one generated file in a response; PNG is base64 in JSON.
type AssetImage struct {
	Name string `json:"name"`
	PNG  []byte `json:"png"`           // the file: a PNG unless Ext says otherwise
	Ext  string `json:"ext,omitempty"` // wav, mp3, ...
}

// AssetResult is what every endpoint and job poll answers.
type AssetResult struct {
	Job    string          `json:"job,omitempty"`
	Status string          `json:"status"` // processing, completed, failed
	Images []AssetImage    `json:"images,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"` // the response, images replaced by {"image": name}
	Error  string          `json:"error,omitempty"`
}

func (a *Assets) handleImage(w http.ResponseWriter, r *http.Request, member string) {
	var req struct {
		common
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		View         string `json:"view"`
		NoBackground bool   `json:"no_background"`
		Quality      string `json:"quality"` // fast (default) or best
	}
	if !decode(w, r, &req) {
		return
	}
	if msg := req.check(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if req.Width < 16 || req.Height < 16 || req.Width > 768 || req.Height > 768 {
		writeError(w, http.StatusBadRequest, "width and height must be 16 to 768")
		return
	}
	size := pixellab.Size{Width: req.Width, Height: req.Height}
	if req.Quality == "best" {
		noBG := req.NoBackground
		st, err := a.PL.GenerateImageV2(r.Context(), pixellab.ImageV2Request{
			Description: req.Description, ImageSize: size, NoBackground: &noBG, Seed: req.Seed,
		})
		a.started(w, member, "image", req.common, st, err)
		return
	}
	res, err := a.PL.CreateImagePixen(r.Context(), pixellab.PixenRequest{
		Description: req.Description, ImageSize: size, View: req.View,
		NoBackground: req.NoBackground, Seed: req.Seed,
	})
	a.finishedNow(w, member, "image", req.common, res, err)
}

func (a *Assets) handleCharacter(w http.ResponseWriter, r *http.Request, member string) {
	var req struct {
		common
		Name       string `json:"name"`
		Size       int    `json:"size"`
		Directions int    `json:"directions"`
		View       string `json:"view"`
		Reference  []byte `json:"reference"` // PNG, south-facing
	}
	if !decode(w, r, &req) {
		return
	}
	if msg := req.check(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if req.Directions != 0 && req.Directions != 4 && req.Directions != 8 {
		writeError(w, http.StatusBadRequest, "directions must be 4 or 8")
		return
	}
	pr := pixellab.CharacterRequest{
		Description: req.Description, Name: req.Name, NDirections: req.Directions,
		View: req.View, Seed: req.Seed,
	}
	if req.Size != 0 {
		if req.Size < 32 || req.Size > 256 {
			writeError(w, http.StatusBadRequest, "size must be 32 to 256")
			return
		}
		pr.ImageSize = &pixellab.Size{Width: req.Size, Height: req.Size}
	}
	if len(req.Reference) > 0 {
		pr.ReferenceImage = pixellab.PNG(req.Reference)
	} else if req.Directions == 4 {
		// Pixel Lab draws 8 from a description; 4 only around your own sprite
		writeError(w, http.StatusBadRequest, "4 directions needs a reference sprite; without one Pixel Lab draws 8")
		return
	}
	st, err := a.PL.CreateCharacter(r.Context(), pr)
	a.started(w, member, "character", req.common, st, err)
}

func (a *Assets) handleAnimate(w http.ResponseWriter, r *http.Request, member string) {
	var req struct {
		common
		FirstFrame []byte `json:"first_frame"` // PNG
		Frames     int    `json:"frames"`
	}
	if !decode(w, r, &req) {
		return
	}
	if msg := req.check(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if len(req.FirstFrame) == 0 {
		writeError(w, http.StatusBadRequest, "first_frame is required")
		return
	}
	if req.Frames != 0 && (req.Frames < 4 || req.Frames > 16 || req.Frames%2 != 0) {
		writeError(w, http.StatusBadRequest, "frames must be an even number from 4 to 16")
		return
	}
	st, err := a.PL.Animate(r.Context(), pixellab.AnimateRequest{
		FirstFrame: *pixellab.PNG(req.FirstFrame), Action: req.Description,
		FrameCount: req.Frames, Seed: req.Seed,
	})
	a.started(w, member, "animate", req.common, st, err)
}

func (a *Assets) handleTileset(w http.ResponseWriter, r *http.Request, member string) {
	var req struct {
		common
		Lower      string `json:"lower"`
		Upper      string `json:"upper"`
		Transition string `json:"transition"`
		Tile       int    `json:"tile"`
		View       string `json:"view"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Lower, req.Upper = strings.TrimSpace(req.Lower), strings.TrimSpace(req.Upper)
	if req.Description == "" {
		req.Description = req.Lower + " / " + req.Upper
	}
	if msg := req.check(false); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if req.Lower == "" || req.Upper == "" {
		writeError(w, http.StatusBadRequest, "lower and upper are required")
		return
	}
	pr := pixellab.TilesetRequest{
		LowerDescription: req.Lower, UpperDescription: req.Upper,
		TransitionDescription: strings.TrimSpace(req.Transition), View: req.View, Seed: req.Seed,
	}
	if req.Tile != 0 {
		switch req.Tile {
		case 16, 24, 32, 64:
		default:
			writeError(w, http.StatusBadRequest, "tile must be 16, 24, 32 or 64")
			return
		}
		pr.TileSize = &pixellab.Size{Width: req.Tile, Height: req.Tile}
	}
	st, err := a.PL.CreateTileset(r.Context(), pr)
	a.started(w, member, "tileset", req.common, st, err)
}

// handleEdit applies one text change to existing pictures, all the same
// size: up to 16 at once from 32 px (Pixel Lab's edit-images-v2), or a
// single smaller one (edit-image-pixen).
func (a *Assets) handleEdit(w http.ResponseWriter, r *http.Request, member string) {
	var req struct {
		common
		Images       [][]byte `json:"images"` // PNGs
		NoBackground *bool    `json:"no_background"`
	}
	if !decode(w, r, &req) {
		return
	}
	if msg := req.check(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if len(req.Description) > 500 {
		writeError(w, http.StatusBadRequest, "say what to change in at most 500 characters")
		return
	}
	if len(req.Images) == 0 {
		writeError(w, http.StatusBadRequest, "images are required")
		return
	}
	width, height := 0, 0
	for i, b := range req.Images {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("picture %d is not a PNG", i+1))
			return
		}
		if i == 0 {
			width, height = cfg.Width, cfg.Height
		} else if cfg.Width != width || cfg.Height != height {
			writeError(w, http.StatusBadRequest, "the pictures must all be the same size")
			return
		}
	}
	side := max(width, height)
	if side > 512 {
		writeError(w, http.StatusBadRequest, "pictures can be at most 512 pixels a side")
		return
	}

	if width < 32 || height < 32 {
		if len(req.Images) > 1 {
			writeError(w, http.StatusBadRequest, "pictures under 32 pixels can only be edited one at a time")
			return
		}
		if width%4 != 0 || height%4 != 0 || width < 16 || height < 16 {
			writeError(w, http.StatusBadRequest, "a picture under 32 pixels must be at least 16 and a multiple of 4 on each side")
			return
		}
		st, err := a.PL.EditPixen(r.Context(), pixellab.EditPixenRequest{
			Image: *pixellab.PNG(req.Images[0]), Description: req.Description,
			NoBackground: req.NoBackground, Seed: req.Seed,
		})
		a.started(w, member, "edit", req.common, st, err)
		return
	}
	if n := pixellab.MaxEditImages(side); len(req.Images) > n {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("at %d pixels Pixel Lab edits at most %d pictures at once", side, n))
		return
	}
	er := pixellab.EditImagesRequest{
		ImageSize: pixellab.Size{Width: width, Height: height}, Description: req.Description,
		NoBackground: req.NoBackground, Seed: req.Seed,
	}
	for _, b := range req.Images {
		er.EditImages = append(er.EditImages, pixellab.EditImage{Image: *pixellab.PNG(b), Width: width, Height: height})
	}
	st, err := a.PL.EditImages(r.Context(), er)
	a.started(w, member, "edit", req.common, st, err)
}

func (a *Assets) handleUnzoom(w http.ResponseWriter, r *http.Request, member string) {
	var req struct {
		common
		Image    []byte `json:"image"` // PNG or JPEG
		Quantize int    `json:"quantize"`
	}
	if !decode(w, r, &req) {
		return
	}
	if msg := req.check(false); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if len(req.Image) == 0 {
		writeError(w, http.StatusBadRequest, "image is required")
		return
	}
	res, err := a.PL.Unzoom(r.Context(), pixellab.UnzoomRequest{Image: *pixellab.PNG(req.Image), Quantize: req.Quantize})
	a.finishedNow(w, member, "unzoom", req.common, res, err)
}

// finishedNow answers a synchronous call and records its charge.
func (a *Assets) finishedNow(w http.ResponseWriter, member, kind string, c common, res *pixellab.ImageResult, err error) {
	if err != nil {
		writePixelLabError(w, kind, err)
		return
	}
	a.record(SpendEntry{Member: member, Kind: kind, Game: c.Game, Description: c.Description, Status: "completed"}, res.Usage)
	b, err := pixellab.Decode(res.Image.Base64)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Pixel Lab sent an image that could not be read")
		return
	}
	writeJSON(w, http.StatusOK, AssetResult{Status: "completed", Images: []AssetImage{{Name: kind, PNG: b}}})
}

// started remembers a background job for its member and answers its id.
func (a *Assets) started(w http.ResponseWriter, member, kind string, c common, st *pixellab.Started, err error) {
	if err != nil {
		writePixelLabError(w, kind, err)
		return
	}
	if st.JobID == "" {
		writeError(w, http.StatusBadGateway, "Pixel Lab did not return a job")
		return
	}
	job := AssetJob{
		ID: st.JobID, Member: member, Kind: kind, Game: c.Game, Description: c.Description,
		Started: a.clock().UTC(), CharacterID: st.CharacterID, TilesetID: st.TilesetID, Usage: st.Usage,
	}
	if err := a.Jobs.Add(job); err != nil {
		// The job runs and costs either way; without the record nobody can
		// collect it, so say so rather than hand out an id that 404s.
		log.Printf("assets: saving job %s for %q: %v", st.JobID, member, err)
		a.record(SpendEntry{Member: member, Kind: kind, JobID: st.JobID, Game: c.Game, Description: c.Description, Status: "unsettled"}, st.Usage)
		writeError(w, http.StatusInternalServerError, "could not save the job")
		return
	}
	writeJSON(w, http.StatusAccepted, AssetResult{Job: st.JobID, Status: "processing"})
}

func (a *Assets) ownJob(w http.ResponseWriter, r *http.Request, member string) (AssetJob, bool) {
	job, ok := a.Jobs.Get(r.PathValue("id"))
	if !ok || job.Member != member {
		// the same answer for someone else's job: no telling which ids exist
		writeError(w, http.StatusNotFound, "no such job")
		return AssetJob{}, false
	}
	return job, true
}

func (a *Assets) handleJob(w http.ResponseWriter, r *http.Request, member string) {
	job, ok := a.ownJob(w, r, member)
	if !ok {
		return
	}
	if job.Model != "" {
		if a.Fal == nil {
			writeError(w, http.StatusNotFound, "sound is off on this server")
			return
		}
		a.falJob(w, r, job)
		return
	}
	if a.PL == nil {
		writeError(w, http.StatusNotFound, "art is off on this server")
		return
	}
	pj, err := a.PL.Job(r.Context(), job.ID)
	if err != nil {
		writePixelLabError(w, job.Kind, err)
		return
	}
	if !pj.Done() {
		writeJSON(w, http.StatusOK, AssetResult{Job: job.ID, Status: "processing"})
		return
	}
	a.settle(job, pj)
	if pj.Status == "failed" {
		msg := pj.FailureDetail()
		if msg == "" {
			msg = "Pixel Lab could not make it"
		}
		writeJSON(w, http.StatusOK, AssetResult{Job: job.ID, Status: "failed", Error: msg})
		return
	}
	res, err := a.collect(r.Context(), job, pj)
	if err != nil {
		log.Printf("assets: collecting job %s: %v", job.ID, err)
		writePixelLabError(w, job.Kind, err)
		return
	}
	res.Job, res.Status = job.ID, "completed"
	writeJSON(w, http.StatusOK, res)
}

func (a *Assets) handleCancel(w http.ResponseWriter, r *http.Request, member string) {
	job, ok := a.ownJob(w, r, member)
	if !ok {
		return
	}
	if job.Model != "" && a.Fal != nil {
		// fal stops only queued requests; a running one finishes and is
		// settled by the sweep
		if err := a.Fal.Cancel(r.Context(), job.Model, job.ID); err != nil && fal.StatusOf(err) != http.StatusBadRequest {
			log.Printf("assets: cancelling fal job %s: %v", job.ID, err)
		}
		writeJSON(w, http.StatusOK, AssetResult{Job: job.ID, Status: "cancelled"})
		return
	}
	if a.PL == nil {
		writeError(w, http.StatusNotFound, "art is off on this server")
		return
	}
	if err := a.PL.CancelJob(r.Context(), job.ID); err != nil && pixellab.StatusOf(err) != http.StatusConflict {
		writePixelLabError(w, job.Kind, err)
		return
	}
	// what it cost so far is settled by the next poll or the sweep
	writeJSON(w, http.StatusOK, AssetResult{Job: job.ID, Status: "cancelled"})
}

// collect gathers a finished job's images.
func (a *Assets) collect(ctx context.Context, job AssetJob, pj *pixellab.Job) (AssetResult, error) {
	if job.Kind == "character" && job.CharacterID != "" {
		ch, err := a.PL.Character(ctx, job.CharacterID)
		if err != nil {
			return AssetResult{}, err
		}
		if urls := pixellab.RotationURLs(ch); len(urls) > 0 {
			dirs := make([]string, 0, len(urls))
			for d := range urls {
				dirs = append(dirs, d)
			}
			sort.Strings(dirs)
			var res AssetResult
			for _, d := range dirs {
				b, err := a.PL.Download(ctx, urls[d])
				if err != nil {
					return AssetResult{}, fmt.Errorf("%s: %w", d, err)
				}
				res.Images = append(res.Images, AssetImage{Name: d, PNG: b})
			}
			_, res.Data, _ = pixellab.Extract(ch)
			return res, nil
		}
	}

	raw := pj.LastResponse
	images, data, err := pixellab.Extract(raw)
	if err != nil {
		return AssetResult{}, err
	}
	if len(images) == 0 && job.Kind == "tileset" && job.TilesetID != "" {
		ts, err := a.PL.Tileset(ctx, job.TilesetID)
		if err != nil {
			return AssetResult{}, err
		}
		if images, data, err = pixellab.Extract(ts); err != nil {
			return AssetResult{}, err
		}
	}
	res := AssetResult{Data: data}
	for _, im := range images {
		res.Images = append(res.Images, AssetImage{Name: im.Name, PNG: im.PNG})
	}
	return res, nil
}

// settle puts a finished job's charge in the ledger, once.
func (a *Assets) settle(job AssetJob, pj *pixellab.Job) {
	first, err := a.Jobs.Settle(job.ID)
	if err != nil {
		log.Printf("assets: settling job %s: %v", job.ID, err)
	}
	if !first {
		return
	}
	usage := job.Usage
	if pj != nil && pj.Usage != nil && (pj.Usage.USD != nil || pj.Usage.Generations != nil) {
		usage = pj.Usage
	}
	status := "unsettled"
	if pj != nil && pj.Done() {
		status = pj.Status
	}
	a.record(SpendEntry{
		Member: job.Member, Kind: job.Kind, JobID: job.ID, Game: job.Game,
		Description: job.Description, Status: status,
	}, usage)
}

func (a *Assets) record(e SpendEntry, u *pixellab.Usage) {
	e.Time = a.clock().UTC()
	if err := a.Ledger.Add(usageEntry(e, u)); err != nil {
		log.Printf("assets: SPEND NOT RECORDED %+v: %v", e, err)
	}
}

// Sweep settles jobs nobody polled to the end, so every charge reaches
// the ledger. Run it in the background; it returns when ctx ends.
func (a *Assets) Sweep(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		a.SweepOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// SweepOnce checks every unsettled job once.
func (a *Assets) SweepOnce(ctx context.Context) {
	for _, job := range a.Jobs.Unsettled() {
		if job.Model != "" {
			a.sweepFal(ctx, job)
			continue
		}
		if a.PL == nil {
			continue
		}
		pj, err := a.PL.Job(ctx, job.ID)
		switch {
		case err == nil && pj.Done():
			a.settle(job, pj)
		case a.clock().Sub(job.Started) > a.UnsettledAfter:
			// gone (404) or stuck: record the price it was quoted
			a.settle(job, pj)
		case err != nil:
			log.Printf("assets: sweep: job %s: %v", job.ID, err)
		}
	}
}

// sweepFal settles a fal job nobody polled to the end.
func (a *Assets) sweepFal(ctx context.Context, job AssetJob) {
	if a.Fal == nil {
		return
	}
	st, err := a.Fal.Status(ctx, job.Model, job.ID)
	switch {
	case err == nil && st.Done():
		a.settleFal(job, st.Status, st.Error)
	case a.clock().Sub(job.Started) > a.UnsettledAfter:
		a.settleFal(job, "", "")
	case err != nil:
		log.Printf("assets: sweep: fal job %s: %v", job.ID, err)
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "request too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	return true
}

// writePixelLabError turns an API failure into words for the person.
func writePixelLabError(w http.ResponseWriter, kind string, err error) {
	var e *pixellab.Error
	if !errors.As(err, &e) {
		log.Printf("assets: %s: %v", kind, err)
		writeError(w, http.StatusBadGateway, "could not reach Pixel Lab")
		return
	}
	log.Printf("assets: %s: %v", kind, err)
	switch e.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		writeError(w, http.StatusBadGateway, "the studio's Pixel Lab key was refused; tell the server admin")
	case http.StatusPaymentRequired:
		writeError(w, http.StatusPaymentRequired, "the studio is out of Pixel Lab credits")
	case http.StatusNotFound:
		writeError(w, http.StatusNotFound, "Pixel Lab no longer has that job")
	case http.StatusUnprocessableEntity, http.StatusBadRequest:
		writeError(w, http.StatusBadRequest, "Pixel Lab refused the request: "+e.Message)
	case http.StatusTooManyRequests, 529, http.StatusLocked:
		writeError(w, http.StatusServiceUnavailable, "Pixel Lab is busy; try again in a minute")
	default:
		writeError(w, http.StatusBadGateway, "Pixel Lab failed: "+e.Message)
	}
}
