package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"

	"collab/internal/fal"
	"collab/internal/pixellab"
)

// Sound effects, music and voices, made with the studio's fal.ai key the
// same way as art: the key stays here, the member's forge token says who
// asked, and each job's price goes in the spend ledger.
//
// fal does not report what a request cost, so the ledger records the
// price from each model's page for what was asked (seconds, characters).

// Prices per unit, from fal.ai's model pages.
const (
	soundPerSecond  = 0.0018
	musicPerSecond  = 0.0002
	voicePerKChars  = 0.02
	maxVoiceChars   = 2000
	maxSoundSeconds = 30
	maxMusicSeconds = 180
)

func (a *Assets) soundRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/assets/sound", a.member(a.handleSound))
	mux.HandleFunc("POST /api/assets/music", a.member(a.handleMusic))
	mux.HandleFunc("POST /api/assets/voice", a.member(a.handleVoice))
}

func usd(v float64) *pixellab.Usage { return &pixellab.Usage{Type: "usd", USD: &v} }

// handleSound makes a sound effect: a jump, a hit, a door.
func (a *Assets) handleSound(w http.ResponseWriter, r *http.Request, member string) {
	var req struct {
		common
		Seconds float64 `json:"seconds"`
	}
	if !decode(w, r, &req) {
		return
	}
	if msg := req.check(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if req.Seconds == 0 {
		req.Seconds = 2
	}
	if req.Seconds < 0.5 || req.Seconds > maxSoundSeconds {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("a sound effect is 0.5 to %d seconds", maxSoundSeconds))
		return
	}
	a.submit(w, r, member, "sound", fal.ModelSound, req.common, usd(soundPerSecond*req.Seconds), map[string]any{
		"prompt": req.Description, "duration": req.Seconds, "audio_format": "wav",
	})
}

// handleMusic makes a piece of music, instrumental unless asked.
func (a *Assets) handleMusic(w http.ResponseWriter, r *http.Request, member string) {
	var req struct {
		common
		Seconds float64 `json:"seconds"`
		Vocals  bool    `json:"vocals"`
	}
	if !decode(w, r, &req) {
		return
	}
	if msg := req.check(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if req.Seconds == 0 {
		req.Seconds = 60
	}
	if req.Seconds < 5 || req.Seconds > maxMusicSeconds {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("music is 5 to %d seconds", maxMusicSeconds))
		return
	}
	in := map[string]any{"prompt": req.Description, "duration": req.Seconds, "instrumental": !req.Vocals}
	if req.Seed != nil {
		in["seed"] = *req.Seed
	}
	a.submit(w, r, member, "music", fal.ModelMusic, req.common, usd(musicPerSecond*req.Seconds), in)
}

// handleVoice reads a line aloud.
func (a *Assets) handleVoice(w http.ResponseWriter, r *http.Request, member string) {
	var req struct {
		common
		Voice string  `json:"voice"`
		Speed float64 `json:"speed"`
	}
	if !decode(w, r, &req) {
		return
	}
	if msg := req.check(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if n := len([]rune(req.Description)); n > maxVoiceChars {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("a voice line is at most %d characters", maxVoiceChars))
		return
	}
	if req.Voice == "" {
		req.Voice = fal.Voices[0]
	}
	if !slices.Contains(fal.Voices, req.Voice) {
		writeError(w, http.StatusBadRequest, "unknown voice; pick one of "+strings.Join(fal.Voices, ", "))
		return
	}
	if req.Speed == 0 {
		req.Speed = 1
	}
	if req.Speed < 0.5 || req.Speed > 2 {
		writeError(w, http.StatusBadRequest, "speed is 0.5 to 2")
		return
	}
	price := voicePerKChars * float64(len([]rune(req.Description))) / 1000
	a.submit(w, r, member, "voice", fal.ModelVoice, req.common, usd(price), map[string]any{
		"prompt": req.Description, "voice": req.Voice, "speed": req.Speed,
	})
}

// submit queues a fal request and remembers it as the member's job.
func (a *Assets) submit(w http.ResponseWriter, r *http.Request, member, kind, model string, c common, price *pixellab.Usage, input map[string]any) {
	id, err := a.Fal.Submit(r.Context(), model, input)
	if err != nil {
		writeFalError(w, kind, err)
		return
	}
	job := AssetJob{
		ID: id, Member: member, Kind: kind, Game: c.Game, Description: c.Description,
		Started: a.clock().UTC(), Usage: price, Model: model,
	}
	if err := a.Jobs.Add(job); err != nil {
		log.Printf("assets: saving fal job %s for %q: %v", id, member, err)
		a.record(SpendEntry{Member: member, Kind: kind, JobID: id, Game: c.Game, Description: c.Description, Status: "unsettled"}, price)
		writeError(w, http.StatusInternalServerError, "could not save the job")
		return
	}
	writeJSON(w, http.StatusAccepted, AssetResult{Job: id, Status: "processing"})
}

// falJob answers a poll of a fal job, fetching its file once done.
func (a *Assets) falJob(w http.ResponseWriter, r *http.Request, job AssetJob) {
	st, err := a.Fal.Status(r.Context(), job.Model, job.ID)
	if err != nil {
		writeFalError(w, job.Kind, err)
		return
	}
	if !st.Done() {
		writeJSON(w, http.StatusOK, AssetResult{Job: job.ID, Status: "processing"})
		return
	}
	a.settleFal(job, st.Status, st.Error)
	if st.Error != "" {
		writeJSON(w, http.StatusOK, AssetResult{Job: job.ID, Status: "failed", Error: st.Error})
		return
	}
	file, err := a.falFile(r.Context(), job)
	if err != nil {
		var fe *fal.Error
		if errors.As(err, &fe) && fe.Status >= 400 && fe.Status < 500 && fe.Status != http.StatusNotFound {
			// the result itself is the failure (refused by the safety
			// check, nothing made)
			writeJSON(w, http.StatusOK, AssetResult{Job: job.ID, Status: "failed", Error: fe.Message})
			return
		}
		log.Printf("assets: collecting fal job %s: %v", job.ID, err)
		writeFalError(w, job.Kind, err)
		return
	}
	writeJSON(w, http.StatusOK, AssetResult{Job: job.ID, Status: "completed", Images: []AssetImage{file}})
}

// falFile downloads a finished job's audio.
func (a *Assets) falFile(ctx context.Context, job AssetJob) (AssetImage, error) {
	raw, err := a.Fal.Result(ctx, job.Model, job.ID)
	if err != nil {
		return AssetImage{}, err
	}
	link, err := fal.FileURL(raw, "audio")
	if err != nil {
		return AssetImage{}, err
	}
	b, err := a.Fal.Download(ctx, link)
	if err != nil {
		return AssetImage{}, err
	}
	return AssetImage{Name: job.Kind, PNG: b, Ext: audioExt(link, b)}, nil
}

// audioExt names the file by what it is: the link's extension, or the
// file's first bytes.
func audioExt(link string, b []byte) string {
	file := strings.SplitN(link, "?", 2)[0]
	file = file[strings.LastIndex(file, "/")+1:]
	if i := strings.LastIndex(file, "."); i >= 0 {
		switch ext := strings.ToLower(file[i+1:]); ext {
		case "wav", "mp3", "ogg", "flac", "aac", "m4a":
			return ext
		}
	}
	switch {
	case len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WAVE":
		return "wav"
	case len(b) >= 4 && string(b[:4]) == "OggS":
		return "ogg"
	case len(b) >= 4 && string(b[:4]) == "fLaC":
		return "flac"
	case len(b) > 3 && (string(b[:3]) == "ID3" || b[0] == 0xff && b[1]&0xe0 == 0xe0):
		return "mp3"
	}
	return "wav"
}

// settleFal records a finished fal job's price, once.
func (a *Assets) settleFal(job AssetJob, status, failure string) {
	first, err := a.Jobs.Settle(job.ID)
	if err != nil {
		log.Printf("assets: settling job %s: %v", job.ID, err)
	}
	if !first {
		return
	}
	s := "completed"
	switch {
	case failure != "":
		s = "failed"
	case status != "COMPLETED":
		s = "unsettled"
	}
	a.record(SpendEntry{
		Member: job.Member, Kind: job.Kind, JobID: job.ID, Game: job.Game,
		Description: job.Description, Status: s,
	}, job.Usage)
}

// writeFalError turns a fal failure into words for the person.
func writeFalError(w http.ResponseWriter, kind string, err error) {
	log.Printf("assets: %s: %v", kind, err)
	var e *fal.Error
	if !errors.As(err, &e) {
		writeError(w, http.StatusBadGateway, "could not reach fal.ai")
		return
	}
	switch e.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		writeError(w, http.StatusBadGateway, "the studio's fal.ai key was refused; tell the server admin")
	case http.StatusPaymentRequired:
		writeError(w, http.StatusPaymentRequired, "the studio is out of fal.ai credits")
	case http.StatusNotFound:
		writeError(w, http.StatusNotFound, "fal.ai no longer has that job")
	case http.StatusUnprocessableEntity, http.StatusBadRequest:
		writeError(w, http.StatusBadRequest, "fal.ai refused the request: "+e.Message)
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		writeError(w, http.StatusServiceUnavailable, "fal.ai is busy; try again in a minute")
	default:
		writeError(w, http.StatusBadGateway, "fal.ai failed: "+e.Message)
	}
}
