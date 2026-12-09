package game

import "testing"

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
