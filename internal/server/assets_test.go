package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"collab/internal/pixellab"
)

type fakeAuth map[string]string // token -> member

func (f fakeAuth) Member(ctx context.Context, token string) (string, error) {
	if m, ok := f[token]; ok {
		return m, nil
	}
	return "", ErrBadToken
}

// fakePixelLab plays the API: jobs finish when the test says so.
type fakePixelLab struct {
	mu     sync.Mutex
	status map[string]string // job id -> status
	calls  []string
	out402 bool
	edits  []map[string]any // edit requests, with the path under "_path"
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func (f *fakePixelLab) handler(base func() string) http.Handler {
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, code int, v string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		w.Write([]byte(v))
	}
	mux.HandleFunc("POST /create-image-pixen", func(w http.ResponseWriter, r *http.Request) {
		if f.out402 {
			reply(w, 402, `{"detail":"Insufficient credits"}`)
			return
		}
		reply(w, 200, `{"image":{"type":"base64","base64":"data:image/png;base64,`+b64("knight")+`"},"usage":{"type":"usd","usd":0.01}}`)
	})
	mux.HandleFunc("POST /create-character-v3", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		if req["description"] != "a knight" || req["n_directions"] != float64(8) {
			reply(w, 422, `{"detail":"unexpected request"}`)
			return
		}
		f.mu.Lock()
		f.status["job-c"] = "processing"
		f.mu.Unlock()
		reply(w, 200, `{"background_job_id":"job-c","character_id":"char-1","status":"processing","usage":{"type":"usd","usd":0.05}}`)
	})
	mux.HandleFunc("POST /animate-with-text-v3", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.status["job-a"] = "processing"
		f.mu.Unlock()
		reply(w, 200, `{"background_job_id":"job-a","status":"processing","usage":{"type":"usd","usd":0.02}}`)
	})
	edit := func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		req["_path"] = r.URL.Path
		f.mu.Lock()
		f.edits = append(f.edits, req)
		f.status["job-e"] = "processing"
		f.mu.Unlock()
		reply(w, 202, `{"background_job_id":"job-e","status":"processing","usage":{"type":"usd","usd":0.02}}`)
	}
	mux.HandleFunc("POST /edit-images-v2", edit)
	mux.HandleFunc("POST /edit-image-pixen", edit)
	mux.HandleFunc("GET /background-jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		f.mu.Lock()
		st, ok := f.status[id]
		f.calls = append(f.calls, "job "+id)
		f.mu.Unlock()
		if !ok {
			reply(w, 404, `{"detail":"Job not found"}`)
			return
		}
		switch {
		case st == "processing":
			reply(w, 200, `{"id":"`+id+`","status":"processing","created_at":"x"}`)
		case st == "failed":
			reply(w, 200, `{"id":"`+id+`","status":"failed","created_at":"x","last_response":{"detail":"could not animate that"}}`)
		case id == "job-c":
			reply(w, 200, `{"id":"job-c","status":"completed","created_at":"x","usage":{"type":"usd","usd":0.06}}`)
		default:
			reply(w, 200, `{"id":"`+id+`","status":"completed","created_at":"x","usage":{"type":"usd","usd":0.03},"last_response":{"images":[{"type":"base64","base64":"`+b64("f0")+`"},{"type":"base64","base64":"`+b64("f1")+`"}]}}`)
		}
	})
	mux.HandleFunc("GET /characters/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, `{"id":"char-1","status":"completed","rotation_urls":{"south":"`+base()+`/files/south.png","north":"`+base()+`/files/north.png"}}`)
	})
	mux.HandleFunc("GET /files/{name}", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("png:" + r.PathValue("name")))
	})
	return mux
}

func (f *fakePixelLab) set(id, status string) {
	f.mu.Lock()
	f.status[id] = status
	f.mu.Unlock()
}

type assetRig struct {
	h      http.Handler
	a      *Assets
	pl     *fakePixelLab
	ledger string
	now    time.Time
}

func newAssetRig(t *testing.T) *assetRig {
	t.Helper()
	pl := &fakePixelLab{status: map[string]string{}}
	var srv *httptest.Server
	srv = httptest.NewServer(pl.handler(func() string { return srv.URL }))
	t.Cleanup(srv.Close)

	client := pixellab.New("studio-key")
	client.BaseURL = srv.URL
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
	rig := &assetRig{pl: pl, ledger: ledgerPath, now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	s.Assets = NewAssets(client, fakeAuth{"tok-sam": "sam", "tok-ana": "ana"}, jobs, ledger)
	s.Assets.clock = func() time.Time { return rig.now }
	rig.a = s.Assets
	rig.h = s.Handler()
	return rig
}

func (r *assetRig) do(t *testing.T, method, path, token, body string) (int, AssetResult, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "token "+token)
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	var res AssetResult
	json.Unmarshal(rec.Body.Bytes(), &res)
	return rec.Code, res, rec.Body.String()
}

func (r *assetRig) spend(t *testing.T) []SpendEntry {
	t.Helper()
	entries, skipped, err := ReadLedger(r.ledger)
	if err != nil || skipped != 0 {
		t.Fatalf("ledger: %v, %d skipped", err, skipped)
	}
	return entries
}

func TestAssetsNeedAMember(t *testing.T) {
	rig := newAssetRig(t)
	for _, tok := range []string{"", "tok-stranger"} {
		code, _, _ := rig.do(t, http.MethodPost, "/api/assets/image", tok, `{"description":"x","width":32,"height":32}`)
		if code != http.StatusUnauthorized {
			t.Fatalf("token %q: status %d", tok, code)
		}
	}
	if len(rig.spend(t)) != 0 {
		t.Fatal("refused requests were charged")
	}
}

func TestAssetStatus(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/assets/status", nil))
	if !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatalf("without a token: %s", rec.Body)
	}
	rig := newAssetRig(t)
	_, _, body := rig.do(t, http.MethodGet, "/api/assets/status", "", "")
	if !strings.Contains(body, `"enabled":true`) {
		t.Fatalf("with a token: %s", body)
	}
}

func TestImageIsRecordedAgainstTheMember(t *testing.T) {
	rig := newAssetRig(t)
	code, res, body := rig.do(t, http.MethodPost, "/api/assets/image", "tok-sam",
		`{"game":"dungeon","description":"a knight","width":32,"height":32}`)
	if code != http.StatusOK || res.Status != "completed" || len(res.Images) != 1 || string(res.Images[0].PNG) != "knight" {
		t.Fatalf("%d %s", code, body)
	}
	got := rig.spend(t)
	if len(got) != 1 || got[0].Member != "sam" || got[0].Game != "dungeon" || got[0].Kind != "image" ||
		got[0].USD == nil || *got[0].USD != 0.01 || got[0].Status != "completed" {
		t.Fatalf("ledger = %+v", got)
	}
}

func TestCharacterJobIsPrivateAndChargedOnce(t *testing.T) {
	rig := newAssetRig(t)
	code, res, body := rig.do(t, http.MethodPost, "/api/assets/character", "tok-sam",
		`{"game":"dungeon","description":"a knight","directions":8,"size":64}`)
	if code != http.StatusAccepted || res.Job != "job-c" {
		t.Fatalf("%d %s", code, body)
	}

	// another member can't read it, and can't tell it exists
	if code, _, _ := rig.do(t, http.MethodGet, "/api/assets/jobs/job-c", "tok-ana", ""); code != http.StatusNotFound {
		t.Fatalf("ana read sam's job: %d", code)
	}
	if code, _, _ := rig.do(t, http.MethodDelete, "/api/assets/jobs/job-c", "tok-ana", ""); code != http.StatusNotFound {
		t.Fatalf("ana cancelled sam's job: %d", code)
	}

	_, res, _ = rig.do(t, http.MethodGet, "/api/assets/jobs/job-c", "tok-sam", "")
	if res.Status != "processing" || len(rig.spend(t)) != 0 {
		t.Fatalf("still running: %+v, ledger %v", res, rig.spend(t))
	}

	rig.pl.set("job-c", "completed")
	for range 2 {
		_, res, body = rig.do(t, http.MethodGet, "/api/assets/jobs/job-c", "tok-sam", "")
		if res.Status != "completed" || len(res.Images) != 2 ||
			res.Images[0].Name != "north" || string(res.Images[1].PNG) != "png:south.png" {
			t.Fatalf("result = %s", body)
		}
	}
	got := rig.spend(t)
	if len(got) != 1 || got[0].Member != "sam" || got[0].JobID != "job-c" || *got[0].USD != 0.06 {
		t.Fatalf("want one charge at the final price, got %+v", got)
	}
}

func TestFailedJobIsReportedAndRecorded(t *testing.T) {
	rig := newAssetRig(t)
	frame := base64.StdEncoding.EncodeToString([]byte("frame"))
	rig.do(t, http.MethodPost, "/api/assets/animate", "tok-sam", `{"description":"walk","first_frame":"`+frame+`","frames":8}`)
	rig.pl.set("job-a", "failed")
	_, res, _ := rig.do(t, http.MethodGet, "/api/assets/jobs/job-a", "tok-sam", "")
	if res.Status != "failed" || res.Error != "could not animate that" {
		t.Fatalf("%+v", res)
	}
	got := rig.spend(t)
	if len(got) != 1 || got[0].Status != "failed" || *got[0].USD != 0.02 {
		t.Fatalf("ledger = %+v", got)
	}
}

func TestAnimationFrames(t *testing.T) {
	rig := newAssetRig(t)
	frame := base64.StdEncoding.EncodeToString([]byte("frame"))
	code, _, body := rig.do(t, http.MethodPost, "/api/assets/animate", "tok-sam", `{"description":"walk","first_frame":"`+frame+`","frames":7}`)
	if code != http.StatusBadRequest {
		t.Fatalf("odd frame count: %d %s", code, body)
	}
	rig.do(t, http.MethodPost, "/api/assets/animate", "tok-sam", `{"description":"walk","first_frame":"`+frame+`","frames":8}`)
	rig.pl.set("job-a", "completed")
	_, res, body := rig.do(t, http.MethodGet, "/api/assets/jobs/job-a", "tok-sam", "")
	if len(res.Images) != 2 || res.Images[0].Name != "images-00" || string(res.Images[1].PNG) != "f1" {
		t.Fatalf("%s", body)
	}
}

func TestSweepSettlesUnpolledJobs(t *testing.T) {
	rig := newAssetRig(t)
	frame := base64.StdEncoding.EncodeToString([]byte("frame"))
	rig.do(t, http.MethodPost, "/api/assets/animate", "tok-sam", `{"description":"walk","first_frame":"`+frame+`"}`)
	rig.do(t, http.MethodPost, "/api/assets/character", "tok-ana", `{"description":"a knight","directions":8}`)

	rig.pl.set("job-a", "completed")
	rig.a.SweepOnce(context.Background())
	if got := rig.spend(t); len(got) != 1 || got[0].JobID != "job-a" || *got[0].USD != 0.03 {
		t.Fatalf("after first sweep: %+v", got)
	}

	// job-c never finishes and then Pixel Lab forgets it: after a day it
	// is recorded at the price quoted when it started
	rig.pl.mu.Lock()
	delete(rig.pl.status, "job-c")
	rig.pl.mu.Unlock()
	rig.a.SweepOnce(context.Background())
	if len(rig.spend(t)) != 1 {
		t.Fatal("settled a young job early")
	}
	rig.now = rig.now.Add(25 * time.Hour)
	rig.a.SweepOnce(context.Background())
	got := rig.spend(t)
	if len(got) != 2 || got[1].Member != "ana" || got[1].Status != "unsettled" || *got[1].USD != 0.05 {
		t.Fatalf("after a day: %+v", got)
	}
	rig.a.SweepOnce(context.Background())
	if len(rig.spend(t)) != 2 {
		t.Fatal("charged twice")
	}
}

func TestOutOfCreditsSaysSo(t *testing.T) {
	rig := newAssetRig(t)
	rig.pl.out402 = true
	code, _, body := rig.do(t, http.MethodPost, "/api/assets/image", "tok-sam", `{"description":"x","width":32,"height":32}`)
	if code != http.StatusPaymentRequired || !strings.Contains(body, "out of Pixel Lab credits") {
		t.Fatalf("%d %s", code, body)
	}
	if len(rig.spend(t)) != 0 {
		t.Fatal("a refused call was charged")
	}
}

func TestSumSpend(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	entries := []SpendEntry{
		{Member: "sam", USD: f(0.5)},
		{Member: "ana", USD: f(1)},
		{Member: "sam", USD: f(0.75)},
		{Member: "sam", Generations: f(2)},
	}
	got := SumSpend(entries, func(e SpendEntry) string { return e.Member })
	if len(got) != 2 || got[0].Key != "sam" || got[0].USD != 1.25 || got[0].Count != 3 || got[0].Generations != 2 ||
		got[1].Key != "ana" {
		t.Fatalf("%+v", got)
	}
}

func testPNG(t *testing.T, w, h int) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestEditPicksTheEndpointBySize(t *testing.T) {
	rig := newAssetRig(t)
	big, small := testPNG(t, 64, 64), testPNG(t, 16, 16)
	post := func(images ...string) (int, string) {
		code, _, body := rig.do(t, http.MethodPost, "/api/assets/edit", "tok-sam",
			`{"description":"make the cape blue","no_background":true,"images":["`+strings.Join(images, `","`)+`"]}`)
		return code, body
	}

	if code, body := post(big, big); code != http.StatusAccepted {
		t.Fatalf("two at 64: %d %s", code, body)
	}
	if code, body := post(small); code != http.StatusAccepted {
		t.Fatalf("one at 16: %d %s", code, body)
	}
	for name, imgs := range map[string][]string{
		"mixed sizes":   {big, small},
		"several small": {small, small},
		"not a PNG":     {base64.StdEncoding.EncodeToString([]byte("nope"))},
	} {
		if code, body := post(imgs...); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}

	if len(rig.pl.edits) != 2 {
		t.Fatalf("%d edits reached Pixel Lab", len(rig.pl.edits))
	}
	v2, pixen := rig.pl.edits[0], rig.pl.edits[1]
	if v2["_path"] != "/edit-images-v2" || v2["method"] != "edit_with_text" || len(v2["edit_images"].([]any)) != 2 ||
		v2["image_size"].(map[string]any)["width"] != float64(64) || v2["no_background"] != true {
		t.Errorf("edit-images-v2 request: %v", v2)
	}
	if pixen["_path"] != "/edit-image-pixen" || pixen["description"] != "make the cape blue" || pixen["image"] == nil {
		t.Errorf("edit-image-pixen request: %v", pixen)
	}

	rig.pl.set("job-e", "completed")
	_, res, body := rig.do(t, http.MethodGet, "/api/assets/jobs/job-e", "tok-sam", "")
	if res.Status != "completed" || len(res.Images) != 2 {
		t.Fatalf("job: %s", body)
	}
	if got := rig.spend(t); len(got) == 0 || got[len(got)-1].Kind != "edit" {
		t.Errorf("ledger: %+v", got)
	}
}
