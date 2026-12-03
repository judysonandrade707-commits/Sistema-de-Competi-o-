package main

import "testing"

func TestCalculateStats(t *testing.T) {
	guests := []Guest{{RSVP: Confirmed}, {RSVP: Pending}, {RSVP: Confirmed}, {RSVP: Declined}}
	tasks := []Task{{Done: true}, {Done: false}, {Done: true}, {Done: false}}
	got := calculateStats(guests, tasks)
	if got.Guests != 4 || got.Confirmed != 2 || got.Pending != 1 || got.Declined != 1 {
		t.Fatalf("unexpected guest stats: %+v", got)
	}
	if got.Tasks != 4 || got.TasksDone != 2 || got.Progress != 50 {
		t.Fatalf("unexpected task stats: %+v", got)
	}
}

func TestEventISO(t *testing.T) {
	if got := eventISO(Party{Date: "2027-01-10", Time: "18:30"}); got != "2027-01-10T18:30" {
		t.Fatalf("eventISO() = %q", got)
	}
	if got := eventISO(Party{Date: "invalid"}); got != "" {
		t.Fatalf("eventISO() accepted invalid date: %q", got)
	}
}

func TestCleanText(t *testing.T) {
	if got := cleanText("  Festa   da\nJudyson  ", 80); got != "Festa da Judyson" {
		t.Fatalf("cleanText() = %q", got)
	}
	if got := cleanText("abcdef", 3); got != "abc" {
		t.Fatalf("cleanText() limit = %q", got)
	}
}

func TestInitials(t *testing.T) {
	cases := map[string]string{"Judyson": "JU", "Ana Clara": "AC", " A ": "A", "": "CE"}
	for input, want := range cases {
		if got := initials(input); got != want {
			t.Errorf("initials(%q) = %q; want %q", input, got, want)
		}
	}
}

func TestValidEnums(t *testing.T) {
	if !validGroup(Family) || !validGroup(Friends) || validGroup("Outro") {
		t.Fatal("group validation failed")
	}
	if !validRSVP(Pending) || !validRSVP(Confirmed) || !validRSVP(Declined) || validRSVP("Talvez") {
		t.Fatal("RSVP validation failed")
	}
}
