package fal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQueueRoundTrip(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Key studio" && r.URL.Path != "/files/coin.wav" { // CDN links are public: no key
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /sonilo/v1.1/text-to-sound-effects":
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			if in["prompt"] != "coin" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				w.Write([]byte(`{"detail":[{"loc":["body","prompt"],"msg":"field required","type":"missing"}]}`))
				return
			}
			w.Write([]byte(`{"request_id":"r1","status_url":"x"}`))
		case "GET /sonilo/v1.1/requests/r1/status": // owner/app only
			w.Write([]byte(`{"status":"COMPLETED"}`))
		case "GET /sonilo/v1.1/requests/r1":
			w.Write([]byte(`{"audio":{"url":"` + srv.URL + `/files/coin.wav"}}`))
		case "GET /files/coin.wav":
			w.Write([]byte("RIFF"))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := New("studio")
	c.BaseURL = srv.URL
	ctx := context.Background()

	if _, err := c.Submit(ctx, ModelSound, map[string]any{"prompt": ""}); StatusOf(err) != 422 || err.Error() != "fal.ai 422: prompt: field required" {
		t.Fatalf("bad request: %v", err)
	}
	id, err := c.Submit(ctx, ModelSound, map[string]any{"prompt": "coin"})
	if err != nil || id != "r1" {
		t.Fatalf("submit: %q %v", id, err)
	}
	st, err := c.Status(ctx, ModelSound, id)
	if err != nil || !st.Done() {
		t.Fatalf("status: %+v %v", st, err)
	}
	raw, err := c.Result(ctx, ModelSound, id)
	if err != nil {
		t.Fatal(err)
	}
	link, err := FileURL(raw, "audio")
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Download(ctx, link)
	if err != nil || string(b) != "RIFF" {
		t.Fatalf("download: %q %v", b, err)
	}
	if _, err := c.Download(ctx, "http://elsewhere.example/x.wav"); err == nil {
		t.Error("followed a plain http link elsewhere")
	}
}

func TestErrorMessage(t *testing.T) {
	for in, want := range map[string]string{
		`{"detail":"Not enough credits"}`:                           "Not enough credits",
		`{"detail":[{"loc":["body","duration"],"msg":"too long"}]}`: "duration: too long",
		``: "no details",
	} {
		if got := errorMessage([]byte(in)); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// The key never goes to a download link.
func TestDownloadSendsNoKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the key was sent with a download")
		}
	}))
	defer srv.Close()
	c := New("studio")
	c.BaseURL = srv.URL
	if _, err := c.Download(context.Background(), srv.URL+"/f.wav"); err != nil {
		t.Fatal(err)
	}
}
