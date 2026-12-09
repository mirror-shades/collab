package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"collab/internal/fal"
)

// fakeFal plays fal.ai's queue: requests finish when the test says so.
type fakeFal struct {
	mu     sync.Mutex
	inputs map[string]map[string]any // model -> last input
	status map[string]string         // request id -> status
	failed map[string]string         // request id -> error
	n      int
}

func (f *fakeFal) handler(base func() string) http.Handler {
	mux := http.NewServeMux()
	submit := func(model string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			f.mu.Lock()
			f.n++
			id := "req-" + string(rune('0'+f.n))
			f.inputs[model] = in
			f.status[id] = "IN_QUEUE"
			f.mu.Unlock()
			w.Write([]byte(`{"request_id":"` + id + `"}`))
		}
	}
	for _, m := range []string{fal.ModelSound, fal.ModelMusic, fal.ModelVoice} {
		mux.HandleFunc("POST /"+m, submit(m))
	}
	mux.HandleFunc("GET /{owner}/{app}/requests/{id}/status", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		id := r.PathValue("id")
		out := map[string]string{"status": f.status[id]}
		if e := f.failed[id]; e != "" {
			out["error"] = e
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("GET /{owner}/{app}/requests/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"audio":{"url":"` + base() + `/cdn/` + r.PathValue("id") + `.wav"}}`))
	})
	mux.HandleFunc("GET /cdn/{file}", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("RIFF....WAVEfmt " + r.PathValue("file")))
	})
	return mux
}

func (f *fakeFal) set(id, status, failure string) {
	f.mu.Lock()
	f.status[id] = status
	if failure != "" {
		f.failed[id] = failure
	}
	f.mu.Unlock()
}

// a server with sound on and art off
func newSoundRig(t *testing.T) (*assetRig, *fakeFal) {
	t.Helper()
	ff := &fakeFal{inputs: map[string]map[string]any{}, status: map[string]string{}, failed: map[string]string{}}
	var srv *httptest.Server
	srv = httptest.NewServer(ff.handler(func() string { return srv.URL }))
	t.Cleanup(srv.Close)
	fc := fal.New("fal-key")
	fc.BaseURL = srv.URL

	dir := t.TempDir()
	jobs, err := OpenAssetJobs(filepath.Join(dir, "asset-jobs.json"))
	if err != nil {
		t.Fatal(err)
	}
	ledgerPath := filepath.Join(dir, "spend.jsonl")
	ledger, err := OpenLedger(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	s, _, _ := newTestServer(t, nil)
	rig := &assetRig{ledger: ledgerPath, now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	s.Assets = NewAssets(nil, fakeAuth{"tok-sam": "sam", "tok-ana": "ana"}, jobs, ledger)
	s.Assets.Fal = fc
	s.Assets.clock = func() time.Time { return rig.now }
	rig.a = s.Assets
	rig.h = s.Handler()
	return rig, ff
}

func TestSoundIsMadeAndCharged(t *testing.T) {
	rig, ff := newSoundRig(t)

	_, _, body := rig.do(t, http.MethodGet, "/api/assets/status", "", "")
	if !strings.Contains(body, `"sound":true`) || !strings.Contains(body, `"enabled":false`) {
		t.Fatalf("status: %s", body)
	}
	if code, _, _ := rig.do(t, http.MethodPost, "/api/assets/image", "tok-sam", `{"description":"x"}`); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
		t.Errorf("art route with no Pixel Lab key: %d", code)
	}

	code, res, body := rig.do(t, http.MethodPost, "/api/assets/sound", "tok-sam", `{"game":"pong","description":"coin pickup","seconds":2}`)
	if code != http.StatusAccepted || res.Job == "" {
		t.Fatalf("sound: %d %s", code, body)
	}
	in := ff.inputs[fal.ModelSound]
	if in["prompt"] != "coin pickup" || in["duration"] != float64(2) || in["audio_format"] != "wav" {
		t.Errorf("fal input: %v", in)
	}

	if code, _, _ := rig.do(t, http.MethodGet, "/api/assets/jobs/"+res.Job, "tok-ana", ""); code != http.StatusNotFound {
		t.Errorf("someone else's job: %d", code)
	}
	_, poll, _ := rig.do(t, http.MethodGet, "/api/assets/jobs/"+res.Job, "tok-sam", "")
	if poll.Status != "processing" {
		t.Fatalf("queued: %+v", poll)
	}
	ff.set(res.Job, "COMPLETED", "")
	_, poll, body = rig.do(t, http.MethodGet, "/api/assets/jobs/"+res.Job, "tok-sam", "")
	if poll.Status != "completed" || len(poll.Images) != 1 || poll.Images[0].Ext != "wav" || !strings.HasPrefix(string(poll.Images[0].PNG), "RIFF") {
		t.Fatalf("done: %s", body)
	}
	rig.do(t, http.MethodGet, "/api/assets/jobs/"+res.Job, "tok-sam", "") // collected twice, charged once

	spend := rig.spend(t)
	if len(spend) != 1 || spend[0].Member != "sam" || spend[0].Kind != "sound" || spend[0].USD == nil || *spend[0].USD < 0.0035 || *spend[0].USD > 0.0037 {
		t.Fatalf("ledger: %+v", spend)
	}
}

func TestMusicAndVoiceRequests(t *testing.T) {
	rig, ff := newSoundRig(t)
	code, _, body := rig.do(t, http.MethodPost, "/api/assets/music", "tok-sam", `{"description":"calm chiptune","seconds":30}`)
	if code != http.StatusAccepted {
		t.Fatalf("music: %d %s", code, body)
	}
	if in := ff.inputs[fal.ModelMusic]; in["instrumental"] != true || in["duration"] != float64(30) {
		t.Errorf("music input: %v", in)
	}
	code, _, body = rig.do(t, http.MethodPost, "/api/assets/voice", "tok-sam", `{"description":"Halt!","voice":"am_onyx"}`)
	if code != http.StatusAccepted {
		t.Fatalf("voice: %d %s", code, body)
	}
	if in := ff.inputs[fal.ModelVoice]; in["voice"] != "am_onyx" || in["prompt"] != "Halt!" || in["speed"] != float64(1) {
		t.Errorf("voice input: %v", in)
	}

	for path, req := range map[string]string{
		"/api/assets/sound": `{"description":"boom","seconds":99}`,
		"/api/assets/music": `{"description":"song","seconds":2}`,
		"/api/assets/voice": `{"description":"hi","voice":"darth"}`,
	} {
		if code, _, body := rig.do(t, http.MethodPost, path, "tok-sam", req); code != http.StatusBadRequest {
			t.Errorf("%s %s: %d %s", path, req, code, body)
		}
	}
}

func TestFailedSoundIsReported(t *testing.T) {
	rig, ff := newSoundRig(t)
	_, res, _ := rig.do(t, http.MethodPost, "/api/assets/sound", "tok-sam", `{"description":"scream"}`)
	ff.set(res.Job, "COMPLETED", "content policy violation")
	_, poll, body := rig.do(t, http.MethodGet, "/api/assets/jobs/"+res.Job, "tok-sam", "")
	if poll.Status != "failed" || poll.Error != "content policy violation" {
		t.Fatalf("%s", body)
	}
	if spend := rig.spend(t); len(spend) != 1 || spend[0].Status != "failed" {
		t.Fatalf("ledger: %+v", spend)
	}
}

func TestSweepSettlesSound(t *testing.T) {
	rig, ff := newSoundRig(t)
	_, res, _ := rig.do(t, http.MethodPost, "/api/assets/music", "tok-sam", `{"description":"theme"}`)
	rig.a.SweepOnce(t.Context())
	if len(rig.spend(t)) != 0 {
		t.Fatal("settled while queued")
	}
	ff.set(res.Job, "COMPLETED", "")
	rig.a.SweepOnce(t.Context())
	if spend := rig.spend(t); len(spend) != 1 || spend[0].Kind != "music" {
		t.Fatalf("ledger: %+v", spend)
	}
}

func TestAudioExt(t *testing.T) {
	for _, c := range []struct{ link, head, want string }{
		{"https://v3.fal.media/files/a/b.mp3", "", "mp3"},
		{"https://v3.fal.media/files/a/b.wav?x=1", "", "wav"},
		{"https://v3.fal.media/files/a/b", "OggS", "ogg"},
		{"https://v3.fal.media/files/a/b", "RIFF\x00\x00\x00\x00WAVEfmt ", "wav"},
	} {
		if got := audioExt(c.link, []byte(c.head)); got != c.want {
			t.Errorf("%s: %s, want %s", c.link, got, c.want)
		}
	}
}

// Sound charges reach the member's own record, which the Profile shows,
// and only theirs; this works on a server with art off.
func TestSoundShowsInMine(t *testing.T) {
	rig, ff := newSoundRig(t)
	_, res, _ := rig.do(t, http.MethodPost, "/api/assets/voice", "tok-sam", `{"game":"pong","description":"Halt! Who goes there?"}`)
	ff.set(res.Job, "COMPLETED", "")
	rig.do(t, http.MethodGet, "/api/assets/jobs/"+res.Job, "tok-sam", "")

	code, _, body := rig.do(t, http.MethodGet, "/api/assets/mine", "tok-sam", "")
	var mine struct {
		Charges []struct {
			Kind, Game, Description, Status string
			USD                             *float64
		}
	}
	json.Unmarshal([]byte(body), &mine)
	if code != http.StatusOK || len(mine.Charges) != 1 {
		t.Fatalf("%d %s", code, body)
	}
	c := mine.Charges[0]
	if c.Kind != "voice" || c.Game != "pong" || c.Status != "completed" || c.USD == nil || *c.USD <= 0 {
		t.Fatalf("charge: %+v", c)
	}
	if _, _, body := rig.do(t, http.MethodGet, "/api/assets/mine", "tok-ana", ""); strings.Contains(body, "Halt") {
		t.Fatalf("ana sees sam's spending: %s", body)
	}
}
