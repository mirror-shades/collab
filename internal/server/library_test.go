package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// libraryServer runs a Library behind httptest, signed in as sam or ana.
func libraryServer(t *testing.T) (*httptest.Server, map[string]string) {
	t.Helper()
	l, err := OpenLibrary(fakeAuth{"tok-sam": "sam", "tok-ana": "ana"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l.clock = func() time.Time { return time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC) }
	mux := http.NewServeMux()
	l.routes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, map[string]string{"sam": "tok-sam", "ana": "tok-ana"}
}

func libraryDo(t *testing.T, srv *httptest.Server, token, method, path string, in any) (int, []byte) {
	t.Helper()
	var body bytes.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		body = *bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, srv.URL+path, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "token "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out bytes.Buffer
	out.ReadFrom(resp.Body)
	return resp.StatusCode, out.Bytes()
}

func TestLibraryShareListGetRemove(t *testing.T) {
	srv, tokens := libraryServer(t)
	png := base64.StdEncoding.EncodeToString([]byte("knight-png"))
	publish := map[string]any{
		"kind": "image", "name": "knight", "description": "a small knight",
		"game": "pong", "by": "Sam", "settings": map[string]any{"size": "32x32"},
		"files": []map[string]any{{"name": "knight.png", "ext": "png", "data": png}},
	}
	code, b := libraryDo(t, srv, tokens["sam"], http.MethodPost, "/api/library", publish)
	if code != http.StatusOK {
		t.Fatalf("publish: %d %s", code, b)
	}
	var got LibraryItem
	if err := json.Unmarshal(b, &got); err != nil || got.ID == "" || got.Member != "sam" || got.By != "Sam" {
		t.Fatalf("published = %+v %v", got, err)
	}
	if len(got.Files) != 1 || got.Files[0].Data != nil {
		t.Fatalf("publish answered the files back: %+v", got.Files)
	}

	// anyone in the studio sees it, with a preview
	code, b = libraryDo(t, srv, tokens["ana"], http.MethodGet, "/api/library", nil)
	var list struct{ Items []LibraryItem }
	if code != http.StatusOK || json.Unmarshal(b, &list) != nil || len(list.Items) != 1 {
		t.Fatalf("list: %d %s", code, b)
	}
	if string(list.Items[0].Thumb) != "knight-png" || list.Items[0].Files[0].Data != nil {
		t.Fatalf("list item = %+v", list.Items[0])
	}

	code, b = libraryDo(t, srv, tokens["ana"], http.MethodGet, "/api/library/"+got.ID, nil)
	var one LibraryItem
	if code != http.StatusOK || json.Unmarshal(b, &one) != nil || string(one.Files[0].Data) != "knight-png" {
		t.Fatalf("get: %d %s", code, b)
	}

	// only the one who shared it may remove it
	if code, _ := libraryDo(t, srv, tokens["ana"], http.MethodDelete, "/api/library/"+got.ID, nil); code != http.StatusForbidden {
		t.Fatalf("ana removed it: %d", code)
	}
	if code, _ := libraryDo(t, srv, tokens["sam"], http.MethodDelete, "/api/library/"+got.ID, nil); code != http.StatusOK {
		t.Fatalf("sam could not remove it: %d", code)
	}
	if code, _ := libraryDo(t, srv, tokens["sam"], http.MethodGet, "/api/library/"+got.ID, nil); code != http.StatusNotFound {
		t.Fatalf("after remove: %d", code)
	}
}

func TestLibraryRejectsBadShares(t *testing.T) {
	srv, tokens := libraryServer(t)
	file := map[string]any{"name": "a.png", "data": base64.StdEncoding.EncodeToString([]byte("x"))}
	for name, body := range map[string]map[string]any{
		"kind":     {"kind": "video", "name": "a", "files": []any{file}},
		"name":     {"kind": "image", "name": "Bad Name", "files": []any{file}},
		"no files": {"kind": "image", "name": "a"},
		"ext":      {"kind": "image", "name": "a", "files": []any{map[string]any{"name": "a.exe", "data": "eA=="}}},
		"dotdot":   {"kind": "image", "name": "a", "files": []any{map[string]any{"name": "../a.png", "data": "eA=="}}},
		"empty":    {"kind": "image", "name": "a", "files": []any{map[string]any{"name": "a.png"}}},
	} {
		if code, b := libraryDo(t, srv, tokens["sam"], http.MethodPost, "/api/library", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}
}

func TestLibraryNeedsAMember(t *testing.T) {
	srv, _ := libraryServer(t)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/library", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: %d", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("Content-Type"), "json") {
		t.Fatalf("content type %q", resp.Header.Get("Content-Type"))
	}
}
