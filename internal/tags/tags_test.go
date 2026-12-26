package tags

import (
	"testing"

	"github.com/mikebarb/stt/internal/pack"
)

func TestParseReplyRequiresAllKeys(t *testing.T) {
	good := `noise {"topics":["calling"],"people":["Kierkegaard"],"works":[],"scripture":[],"genre":{"code":"07d","confidence":0.8,"alternative":"","reason":"salvation"}} tail`
	rr, err := ParseReply(good)
	if err != nil {
		t.Fatal(err)
	}
	if rr.Genre == nil || rr.Genre.Code != "07d" {
		t.Fatalf("unexpected reply: %+v", rr)
	}
	if _, err := ParseReply(`{"topics":[],"people":[]}`); err == nil {
		t.Error("expected missing keys error")
	}
}

func TestValidateReplyGroundsGenreAndTerms(t *testing.T) {
	genres := []Genre{{Code: "07d", Name: "Doctrine - Salvation", Definition: "soteriology"}}
	rr := &RawReply{
		Topics:    []string{"calling", "calling"},
		People:    []string{"Kierkegaard"},
		Works:     []string{},
		Scripture: []string{},
		Genre:     &RawGenre{Code: "99z", Confidence: 0.9, Alternative: "07d", Reason: "guess"},
	}
	ti := validateReply(rr, genres, "The lecture discusses calling and the church.")
	if ti.Genre == nil {
		t.Fatal("genre missing")
	}
	if ti.Genre.Code != "99z" || ti.Genre.Confidence != 0 {
		t.Errorf("unknown code should be kept with confidence 0: %+v", ti.Genre)
	}
	if ti.Genre.Alternative != "07d" {
		t.Errorf("valid alternative should be kept: %q", ti.Genre.Alternative)
	}
	if len(ti.Topics) != 1 {
		t.Errorf("topics not deduplicated: %+v", ti.Topics)
	}
	if len(ti.Ungrounded) != 1 || ti.Ungrounded[0] != "Kierkegaard" {
		t.Errorf("ungrounded terms = %+v, want [Kierkegaard]", ti.Ungrounded)
	}
}

func TestParseReplyToleratesTrailingBrace(t *testing.T) {
	raw := `{"topics":[],"people":[],"works":[],"scripture":[],"genre":{"code":"07d","confidence":0.8,"alternative":"","reason":"r"}}}`
	rr, err := ParseReply(raw)
	if err != nil {
		t.Fatal(err)
	}
	if rr.Genre == nil || rr.Genre.Code != "07d" {
		t.Fatalf("unexpected: %+v", rr)
	}
}

func TestSplitTitleSpeaker(t *testing.T) {
	title, sp := SplitTitleSpeaker("1 John: Holiness & Love - Francis Schaeffer")
	if title != "1 John: Holiness & Love" || sp != "Francis Schaeffer" {
		t.Errorf("got title %q speaker %q", title, sp)
	}
	title, sp = SplitTitleSpeaker("Just a Title")
	if title != "Just a Title" || sp != "" {
		t.Errorf("got title %q speaker %q", title, sp)
	}
}

func TestPostProcessDropsSpeakerAndNormalisesScripture(t *testing.T) {
	ti := &pack.TagInfo{
		Topics:    []string{"holiness"},
		People:    []string{"Francis Schaeffer", "Paul"},
		Works:     []string{},
		Scripture: []string{"1peter", "bible-believing", "westminster confessions", "1 John 3:4"},
	}
	source := "holiness and love in the letter; 1 Peter and 1 John 3:4 are read"
	PostProcess(ti, "Francis Schaeffer", source)
	if len(ti.People) != 1 || ti.People[0] != "Paul" {
		t.Errorf("people = %+v, want [Paul]", ti.People)
	}
	if len(ti.Scripture) != 2 || ti.Scripture[0] != "1 Peter" || ti.Scripture[1] != "1 John 3:4" {
		t.Errorf("scripture = %+v, want [1 Peter, 1 John 3:4]", ti.Scripture)
	}
	if len(ti.Ungrounded) != 1 || ti.Ungrounded[0] != "Paul" {
		t.Errorf("ungrounded = %+v, want [Paul]", ti.Ungrounded)
	}
}

func TestFamiliesGroupsByPrefix(t *testing.T) {
	genres := []Genre{
		{Code: "07a", Name: "Doctrine - General", Definition: "d"},
		{Code: "07e", Name: "Doctrine - The Holy Spirit", Definition: "d"},
		{Code: "11e", Name: "Arts - Literature & theatre", Definition: "d"},
	}
	fams := Families(genres)
	if len(fams) != 2 || fams[0].Code != "07" || fams[1].Code != "11" {
		t.Fatalf("families = %+v", fams)
	}
	if len(fams[0].Genres) != 2 || len(fams[1].Genres) != 1 {
		t.Errorf("sizes = %d, %d", len(fams[0].Genres), len(fams[1].Genres))
	}
	if fams[1].Name != "Christianity and the arts" {
		t.Errorf("name = %q", fams[1].Name)
	}
}
