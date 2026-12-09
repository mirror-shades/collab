package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.2.0", "v0.1.0", true},
		{"v0.10.0", "v0.9.9", true},
		{"v1.0", "v0.9.9", true},
		{"v0.1.0", "v0.1.0", false},
		{"v0.1.0", "v0.2.0", false},
		{"v0.2.0", "dev", false},
		{"v0.2.0-rc1", "v0.1.0", false},
		{"junk", "v0.1.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
	if Valid("dev") || Valid("6bdaa4f") || !Valid("v1.2.3") {
		t.Error("Valid is wrong")
	}
}

func TestAssetName(t *testing.T) {
	for _, c := range [][3]string{
		{"windows", "amd64", "collab-v1.0.0-windows-x64.exe"},
		{"darwin", "arm64", "collab-v1.0.0-macos-arm64.zip"},
		{"linux", "amd64", "collab-v1.0.0-linux-x64.tar.gz"},
	} {
		if got := AssetName("v1.0.0", Platform(c[0], c[1])); got != c[2] {
			t.Errorf("%s/%s: %s, want %s", c[0], c[1], got, c[2])
		}
	}
	if Platform("darwin", "amd64") != "" {
		t.Error("Intel Macs have no download")
	}
}

// fakeGitHub serves a release with tag holding files (name -> content),
// plus SHA256SUMS for them unless sums is given.
func fakeGitHub(t *testing.T, tag string, files map[string][]byte, sums string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	if sums == "" {
		var b strings.Builder
		for name, data := range files {
			h := sha256.Sum256(data)
			b.WriteString(hex.EncodeToString(h[:]) + "  " + name + "\n")
		}
		sums = b.String()
	}
	files[Sums] = []byte(sums)
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		type asset struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		}
		var assets []asset
		for name := range files {
			assets = append(assets, asset{name, srv.URL + "/dl/" + name})
		}
		json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "html_url": srv.URL + "/page", "assets": assets})
	})
	mux.HandleFunc("/dl/", func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[strings.TrimPrefix(r.URL.Path, "/dl/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	})
	return srv
}

func TestLatest(t *testing.T) {
	srv := fakeGitHub(t, "v0.3.0", map[string][]byte{"collab-v0.3.0-windows-x64.exe": []byte("new")}, "")
	win := Source{Repo: "o/r", API: srv.URL, GOOS: "windows", GOARCH: "amd64"}
	ctx := context.Background()

	rel, err := win.Latest(ctx, "v0.2.0")
	if err != nil || rel == nil || rel.Version != "v0.3.0" || rel.URL != srv.URL+"/page" {
		t.Fatalf("Latest = %+v, %v", rel, err)
	}
	for _, current := range []string{"v0.3.0", "v0.4.0", "dev"} {
		if rel, err := win.Latest(ctx, current); rel != nil || err != nil {
			t.Errorf("from %s: %+v, %v; want nothing", current, rel, err)
		}
	}
	linux := win
	linux.GOOS = "linux"
	if rel, err := linux.Latest(ctx, "v0.2.0"); rel != nil || err != nil {
		t.Errorf("no Linux download, yet got %+v, %v", rel, err)
	}

	none := httptest.NewServer(http.NotFoundHandler())
	defer none.Close()
	if rel, err := (Source{Repo: "o/r", API: none.URL}).Latest(ctx, "v0.1.0"); rel != nil || err != nil {
		t.Errorf("no releases: %+v, %v", rel, err)
	}
}

func TestInstallWindows(t *testing.T) {
	srv := fakeGitHub(t, "v0.3.0", map[string][]byte{"collab-v0.3.0-windows-x64.exe": []byte("new")}, "")
	src := Source{Repo: "o/r", API: srv.URL, GOOS: "windows", GOARCH: "amd64"}
	dir := t.TempDir()
	exe := filepath.Join(dir, "collab.exe")
	os.WriteFile(exe, []byte("old"), 0o755)

	rel, _ := src.Latest(context.Background(), "v0.2.0")
	if err := src.Install(context.Background(), rel, exe); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Errorf("exe holds %q", b)
	}
	if b, _ := os.ReadFile(exe + ".old"); string(b) != "old" {
		t.Errorf("old exe holds %q", b)
	}
	src.Cleanup(exe)
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("left behind: %v", entries)
	}
}

func TestInstallRefusesBadChecksum(t *testing.T) {
	name := "collab-v0.3.0-windows-x64.exe"
	srv := fakeGitHub(t, "v0.3.0", map[string][]byte{name: []byte("tampered")},
		strings.Repeat("0", 64)+"  "+name+"\n")
	src := Source{Repo: "o/r", API: srv.URL, GOOS: "windows", GOARCH: "amd64"}
	dir := t.TempDir()
	exe := filepath.Join(dir, "collab.exe")
	os.WriteFile(exe, []byte("old"), 0o755)

	rel, _ := src.Latest(context.Background(), "v0.2.0")
	err := src.Install(context.Background(), rel, exe)
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Errorf("exe changed to %q", b)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("left behind: %v", entries)
	}
}

func TestInstallLinux(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "collab", Mode: 0o755, Size: 3, Typeflag: tar.TypeReg})
	tw.Write([]byte("new"))
	tw.Close()
	gz.Close()

	srv := fakeGitHub(t, "v0.3.0", map[string][]byte{"collab-v0.3.0-linux-x64.tar.gz": buf.Bytes()}, "")
	src := Source{Repo: "o/r", API: srv.URL, GOOS: "linux", GOARCH: "amd64"}
	exe := filepath.Join(t.TempDir(), "collab")
	os.WriteFile(exe, []byte("old"), 0o755)

	rel, _ := src.Latest(context.Background(), "v0.2.0")
	if err := src.Install(context.Background(), rel, exe); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Errorf("exe holds %q", b)
	}
}

func TestInstallMac(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("collab.app/Contents/MacOS/collab")
	w.Write([]byte("new"))
	w, _ = zw.Create("collab.app/Contents/Info.plist")
	w.Write([]byte("plist"))
	zw.Close()

	srv := fakeGitHub(t, "v0.3.0", map[string][]byte{"collab-v0.3.0-macos-arm64.zip": buf.Bytes()}, "")
	src := Source{Repo: "o/r", API: srv.URL, GOOS: "darwin", GOARCH: "arm64"}
	dir := t.TempDir()
	app := filepath.Join(dir, "collab.app")
	exe := filepath.Join(app, "Contents", "MacOS", "collab")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.WriteFile(exe, []byte("old"), 0o755)
	os.WriteFile(filepath.Join(app, "Contents", "stale"), nil, 0o644)

	rel, _ := src.Latest(context.Background(), "v0.2.0")
	if err := src.Install(context.Background(), rel, exe); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Errorf("exe holds %q", b)
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "stale")); err == nil {
		t.Error("the old bundle's files are still there")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("left behind: %v", entries)
	}
}

func TestUnzipRefusesEscape(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("../evil")
	w.Write([]byte("x"))
	zw.Close()
	dir := t.TempDir()
	archive := filepath.Join(dir, "a.zip")
	os.WriteFile(archive, buf.Bytes(), 0o644)
	out := filepath.Join(dir, "out")
	os.Mkdir(out, 0o755)
	if err := unzip(archive, out); err == nil {
		t.Error("unzipped a path outside the folder")
	}
}
