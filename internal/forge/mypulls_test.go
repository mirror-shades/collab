package forge

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMyPulls(t *testing.T) {
	since := time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/v1/repos/issues/search" || q.Get("type") != "pulls" || q.Get("created") != "true" ||
			q.Get("state") != "all" || q.Get("owner") != "studio" || q.Get("since") != "2025-12-01T00:00:00Z" {
			t.Errorf("request %s", r.URL)
		}
		// the older one was updated lately, so the search finds it
		w.Write([]byte(`[
			{"number":3,"title":"Old","html_url":"u3","state":"closed","created_at":"2025-11-20T10:00:00Z","pull_request":{"merged":true},"repository":{"name":"dungeon"}},
			{"number":4,"title":"Jump","html_url":"u4","state":"closed","created_at":"2026-03-02T10:00:00Z","pull_request":{"merged":true},"repository":{"name":"dungeon"}},
			{"number":7,"title":"Fix","html_url":"u7","state":"open","created_at":"2026-05-01T10:00:00Z","pull_request":{"merged":false},"repository":{"name":"racer"}}
		]`))
	}))
	defer srv.Close()

	got, err := New(srv.URL, "tok").MyPulls("studio", since)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Title != "Fix" || got[1].Title != "Jump" {
		t.Fatalf("got %+v", got)
	}
	if got[0].PullRequest.Merged || !got[1].PullRequest.Merged || got[0].Repository.Name != "racer" {
		t.Fatalf("got %+v", got)
	}
}
