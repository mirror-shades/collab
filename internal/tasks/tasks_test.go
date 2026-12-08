package tasks

import "testing"

func TestParseComments(t *testing.T) {
	got := parseComments("Bobthebuilder: gate it behind a perk\n\nSammy: let's test the boss fight\njust a note")
	if len(got) != 3 {
		t.Fatalf("comments = %+v", got)
	}
	if got[0].By != "Bobthebuilder" || got[0].Text != "gate it behind a perk" {
		t.Fatalf("first = %+v", got[0])
	}
	if got[2].By != "" || got[2].Text != "just a note" {
		t.Fatalf("third = %+v", got[2])
	}
}
