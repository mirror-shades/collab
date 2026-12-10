package game

import (
	"archive/zip"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionMatches(t *testing.T) {
	cases := map[string]bool{
		"4.7.2.stable.official.abc1234\n":  true,
		"4.7.2.stable.mono.official.abc\n": true,
		"4.7.1.stable.official.abc1234\n":  false,
		"4.7.2.rc1.official.abc1234\n":     false,
		"4.8.stable.official.abc1234\n":    false,
		"":                                 false,
	}
	for out, want := range cases {
		if got := versionMatches(out); got != want {
			t.Errorf("versionMatches(%q) = %v, want %v", out, got, want)
		}
	}
}

func TestIsPinnedGodotByName(t *testing.T) {
	if !IsPinnedGodot(`C:\x\Godot_v4.7.2-stable_win64.exe`) {
		t.Error("official 4.7.2 file name should count as pinned")
	}
}

func sha512Hex(b []byte) string {
	s := sha512.Sum512(b)
	return hex.EncodeToString(s[:])
}

func TestParseSums(t *testing.T) {
	zipSum := sha512Hex([]byte("zip"))
	otherSum := sha512Hex([]byte("other"))
	sums := otherSum + "  Godot_v4.7.2-stable_linux.x86_64.zip\r\n" +
		strings.ToUpper(zipSum) + " *Godot_v4.7.2-stable_win64.exe.zip\n" +
		"\n" +
		"not a checksum line at all\n"

	got, err := parseSums(sums, "Godot_v4.7.2-stable_win64.exe.zip")
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(got) != zipSum {
		t.Errorf("sum = %x, want %s", got, zipSum)
	}
	if got, err := parseSums(sums, "Godot_v4.7.2-stable_linux.x86_64.zip"); err != nil || hex.EncodeToString(got) != otherSum {
		t.Errorf("linux sum = %x, %v", got, err)
	}

	if _, err := parseSums(sums, "Godot_v4.7.2-stable_macos.universal.zip"); err == nil {
		t.Error("a file missing from the list should be an error")
	}
	if _, err := parseSums("abc123  x.zip\n", "x.zip"); err == nil {
		t.Error("a short checksum should be an error")
	}
	if _, err := parseSums(strings.Repeat("zz", 64)+"  x.zip\n", "x.zip"); err == nil {
		t.Error("a non-hex checksum should be an error")
	}
	// a name that only contains the wanted one does not count
	if _, err := parseSums(zipSum+"  evil-x.zip\n", "x.zip"); err == nil {
		t.Error("a different file's checksum was accepted")
	}
}

func TestPickSums(t *testing.T) {
	rel := &release{TagName: godotTag}
	rel.Assets = append(rel.Assets, struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	}{"Godot_v4.7.2-stable_win64.exe.zip", "https://x/zip"})
	if _, err := pickSums(rel); err == nil {
		t.Fatal("a release without SHA512-SUMS.txt should be an error")
	}
	rel.Assets = append(rel.Assets, struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	}{"SHA512-SUMS.txt", "https://x/sums"})
	if u, err := pickSums(rel); err != nil || u != "https://x/sums" {
		t.Fatalf("pickSums = %q, %v", u, err)
	}
}

func TestDownloadVerifies(t *testing.T) {
	body := []byte("pretend this is a Godot zip")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(body)
	}))
	defer srv.Close()
	good := sha512.Sum512(body)
	bad := sha512.Sum512([]byte("something else"))

	dir := t.TempDir()
	dest := filepath.Join(dir, "godot.zip")
	err := download(srv.URL, dest, bad[:])
	if err == nil || !strings.Contains(err.Error(), "SHA-512") {
		t.Fatalf("err = %v, want a checksum mismatch", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("a failed download left %d file(s) behind", len(entries))
	}

	if err := download(srv.URL, dest, good[:]); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(body) {
		t.Fatalf("downloaded %q, %v", got, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("download left %d files, want just the zip", len(entries))
	}
}

func TestDownloadFailsOnHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	dir := t.TempDir()
	sum := sha512.Sum512(nil)
	if err := download(srv.URL, filepath.Join(dir, "godot.zip"), sum[:]); err == nil {
		t.Fatal("a 404 should be an error")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("a failed download left %d file(s) behind", len(entries))
	}
}

// zipEntry is one file, folder (name ends in /) or symlink (link != "").
type zipEntry struct {
	name, body, link string
}

func writeTestZip(t *testing.T, entries []zipEntry) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "godot.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		content := e.body
		switch {
		case e.link != "":
			h.SetMode(os.ModeSymlink | 0o777)
			content = e.link
		case strings.HasSuffix(e.name, "/"):
			h.SetMode(os.ModeDir | 0o755)
		default:
			h.SetMode(0o755)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

// needSymlinks skips a test where this machine can't make symlinks
// (Windows without developer mode).
func needSymlinks(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	if err := os.Symlink("x", filepath.Join(d, "probe")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

var appEngine = zipEntry{name: "Godot.app/Contents/MacOS/Godot", body: "engine"}

func TestUnzipAppRejectsEscapingSymlinks(t *testing.T) {
	cases := map[string]string{
		"parent escape":    "../../../outside",
		"deep escape":      "../../../../../../../../tmp",
		"absolute":         "/etc",
		"absolute win":     `C:\Windows`,
		"rooted backslash": `\Windows`,
	}
	for name, target := range cases {
		t.Run(name, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "dest")
			zp := writeTestZip(t, []zipEntry{
				appEngine,
				{name: "Godot.app/Contents/evil", link: target},
			})
			if _, err := unzipApp(zp, dest); err == nil {
				t.Fatalf("symlink to %q accepted", target)
			}
			if _, err := os.Lstat(filepath.Join(dest, "Godot.app", "Contents", "evil")); err == nil {
				t.Error("the bad symlink was left on disk")
			}
		})
	}
}

func TestUnzipAppRejectsPathEscape(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "dest")
	zp := writeTestZip(t, []zipEntry{appEngine, {name: "../escaped", body: "x"}})
	if _, err := unzipApp(zp, dest); err == nil {
		t.Fatal("a ../ entry was accepted")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "escaped")); err == nil {
		t.Fatal("a file was written outside dest")
	}
}

// A symlink that looks harmless on its own but leads out through another
// symlink in the archive.
func TestUnzipAppRejectsChainedSymlinkEscape(t *testing.T) {
	needSymlinks(t)
	dest := filepath.Join(t.TempDir(), "dest")
	zp := writeTestZip(t, []zipEntry{
		appEngine,
		{name: "Godot.app/f", link: "a/b/d/../.."}, // reads as Godot.app/a
		{name: "Godot.app/a/b/d", link: "../.."},   // but d is Godot.app
	})
	if _, err := unzipApp(zp, dest); err == nil {
		t.Fatal("a symlink leading out through another was accepted")
	}
	if _, err := os.Lstat(filepath.Join(dest, "Godot.app", "f")); err == nil {
		t.Error("the escaping symlink was left on disk")
	}
}

// The archive puts a symlink at a folder's path and then a file below it:
// the file must not be written through the link.
func TestUnzipAppNeverWritesThroughArchiveSymlink(t *testing.T) {
	needSymlinks(t)
	root := t.TempDir()
	dest := filepath.Join(root, "dest")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	// f reads as Godot.app/a/outside, but through d it is root/outside
	zp := writeTestZip(t, []zipEntry{
		appEngine,
		{name: "Godot.app/a/b/d", link: "../.."},
		{name: "Godot.app/f", link: "a/b/d/../../outside"},
		{name: "Godot.app/f/pwned", body: "x"},
	})
	unzipApp(zp, dest) // fails either way; what matters is where files went
	if _, err := os.Stat(filepath.Join(outside, "pwned")); err == nil {
		t.Fatal("a file was written outside dest through a symlink")
	}
}

// A symlink already in dest (not from this archive) is not written through.
func TestUnzipAppNeverWritesThroughExistingSymlink(t *testing.T) {
	needSymlinks(t)
	root := t.TempDir()
	dest := filepath.Join(root, "dest")
	outside := filepath.Join(root, "outside")
	for _, d := range []string{dest, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(dest, "Other")); err != nil {
		t.Fatal(err)
	}
	zp := writeTestZip(t, []zipEntry{appEngine, {name: "Other/pwned", body: "x"}})
	if _, err := unzipApp(zp, dest); err == nil {
		t.Fatal("writing below an existing symlink was accepted")
	}
	if _, err := os.Stat(filepath.Join(outside, "pwned")); err == nil {
		t.Fatal("a file was written outside dest through a symlink")
	}
}

// A real bundle's relative symlinks inside Frameworks still unpack.
func TestUnzipAppKeepsInternalSymlinks(t *testing.T) {
	needSymlinks(t)
	dest := filepath.Join(t.TempDir(), "dest")
	fw := "Godot.app/Contents/Frameworks/Foo.framework/"
	zp := writeTestZip(t, []zipEntry{
		{name: "Godot.app/"},
		{name: "Godot.app/Contents/"},
		appEngine,
		{name: fw},
		{name: fw + "Foo", link: "Versions/Current/Foo"},
		{name: fw + "Resources", link: "Versions/Current/Resources"},
		{name: fw + "Versions/Current", link: "A"},
		{name: fw + "Versions/A/Foo", body: "lib"},
		{name: fw + "Versions/A/Resources/Info.plist", body: "plist"},
	})
	exe, err := unzipApp(zp, dest)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dest, "Godot.app", "Contents", "MacOS", "Godot"); exe != want {
		t.Errorf("exe = %q, want %q", exe, want)
	}
	b, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(fw), "Foo"))
	if err != nil || string(b) != "lib" {
		t.Errorf("Foo through its symlinks = %q, %v", b, err)
	}
	b, err = os.ReadFile(filepath.Join(dest, filepath.FromSlash(fw), "Resources", "Info.plist"))
	if err != nil || string(b) != "plist" {
		t.Errorf("Info.plist through its symlinks = %q, %v", b, err)
	}
}

func TestEngineNote(t *testing.T) {
	pinned := GodotVersion[:strings.LastIndex(GodotVersion, ".")]
	major, minor, _ := majorMinor(pinned)
	for features, want := range map[string]string{
		`PackedStringArray("` + pinned + `", "Forward Plus")`:                 "",
		fmt.Sprintf(`PackedStringArray("%d.%d", "Mobile")`, major, minor-1):   "made with Godot",
		fmt.Sprintf(`PackedStringArray("%d.%d")`, major, minor+1):             "newer than",
		fmt.Sprintf(`PackedStringArray("Forward Plus", "%d.%d")`, major+1, 0): "newer than",
		`PackedStringArray("Forward Plus")`:                                   "",
	} {
		dir := t.TempDir()
		text := "config_version=5\n\n[application]\n\nconfig/name=\"x\"\nconfig/features=" + features + "\n"
		if err := os.WriteFile(filepath.Join(dir, "project.godot"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		got := EngineNote(dir)
		if want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%s: note %q, want %q", features, got, want)
		}
	}
	if EngineNote(t.TempDir()) != "" {
		t.Error("no project.godot, no note")
	}
}
