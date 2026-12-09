package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestMineListsOnlyYourOwnCharges(t *testing.T) {
	rig := newAssetRig(t)
	for _, tok := range []string{"tok-sam", "tok-ana", "tok-sam"} {
		if code, _, body := rig.do(t, http.MethodPost, "/api/assets/image", tok,
			`{"game":"dungeon","description":"a knight","width":32,"height":32}`); code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
	}

	code, _, body := rig.do(t, http.MethodGet, "/api/assets/mine", "tok-sam", "")
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	var out struct {
		Charges []Charge `json:"charges"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Charges) != 2 {
		t.Fatalf("sam sees %d charges: %s", len(out.Charges), body)
	}
	c := out.Charges[0]
	if c.Kind != "image" || c.Game != "dungeon" || c.USD == nil || *c.USD != 0.01 || c.Time.IsZero() {
		t.Fatalf("charge = %+v", c)
	}
	if strings.Contains(body, "ana") || strings.Contains(body, `"member"`) {
		t.Fatalf("leaks who else spent: %s", body)
	}

	if code, _, _ := rig.do(t, http.MethodGet, "/api/assets/mine", "", ""); code != http.StatusUnauthorized {
		t.Fatalf("without a token: %d", code)
	}
	_, _, body = rig.do(t, http.MethodGet, "/api/assets/mine", "tok-nobody-yet", "")
	if !strings.Contains(body, "error") {
		t.Fatalf("a stranger: %s", body)
	}
}

func TestMineIsEmptyNotNull(t *testing.T) {
	rig := newAssetRig(t)
	_, _, body := rig.do(t, http.MethodGet, "/api/assets/mine", "tok-ana", "")
	if strings.TrimSpace(body) != `{"charges":[]}` {
		t.Fatalf("body = %s", body)
	}
}
