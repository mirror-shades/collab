package pixellab

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeAcceptsDataURI(t *testing.T) {
	raw := base64.StdEncoding.EncodeToString([]byte("png!"))
	for _, s := range []string{raw, "data:image/png;base64," + raw} {
		b, err := Decode(s)
		if err != nil || string(b) != "png!" {
			t.Fatalf("Decode(%q) = %q, %v", s, b, err)
		}
	}
}

func TestExtractFindsImagesAnywhere(t *testing.T) {
	img := func(s string) string {
		return `{"type":"base64","base64":"` + base64.StdEncoding.EncodeToString([]byte(s)) + `"}`
	}
	raw := `{"images":[` + img("a") + `,` + img("b") + `],"tileset":{"tiles":[{"corners":{"NE":"upper"},"image":` + img("c") + `}]},"note":"x"}`
	images, data, err := Extract(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, im := range images {
		names = append(names, im.Name+"="+string(im.PNG))
	}
	if got := strings.Join(names, ","); got != "images-00=a,images-01=b,tileset-tiles-00-image=c" {
		t.Fatalf("images = %s", got)
	}
	if strings.Contains(string(data), "base64") || !strings.Contains(string(data), `"NE":"upper"`) ||
		!strings.Contains(string(data), `{"image":"images-01"}`) {
		t.Fatalf("data = %s", data)
	}
}

func TestRotationURLs(t *testing.T) {
	m := RotationURLs(json.RawMessage(`{"rotation_urls":{"south":"https://x/s.png","east":null}}`))
	if len(m) != 1 || m["south"] != "https://x/s.png" {
		t.Fatalf("map form: %v", m)
	}
	if RotationURLs(json.RawMessage(`{"rotation_urls":null}`)) != nil {
		t.Fatal("pending character should have none")
	}
}

func TestErrorsReadable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"detail":"Invalid API token"}`))
			return
		}
		w.WriteHeader(http.StatusUnprocessableEntity)
		w.Write([]byte(`{"detail":[{"loc":["body","image_size","width"],"msg":"must be divisible by 4","type":"value_error"}]}`))
	}))
	defer srv.Close()

	c := New("k")
	c.BaseURL = srv.URL
	_, err := c.CreateImagePixen(context.Background(), PixenRequest{Description: "x", ImageSize: Size{17, 17}})
	if StatusOf(err) != 422 || !strings.Contains(err.Error(), "image_size.width: must be divisible by 4") {
		t.Fatalf("err = %v", err)
	}
	c.Token = "bad"
	_, err = c.Job(context.Background(), "j")
	if StatusOf(err) != 401 || !strings.Contains(err.Error(), "Invalid API token") {
		t.Fatalf("err = %v", err)
	}
}

func TestDownloadRefusesPlainHTTPElsewhere(t *testing.T) {
	c := New("k")
	if _, err := c.Download(context.Background(), "http://evil.example/x.png"); err == nil {
		t.Fatal("downloaded over http from another host")
	}
}
