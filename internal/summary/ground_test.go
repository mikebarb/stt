package summary

import (
	"reflect"
	"testing"
)

func TestUngroundedFindsInventedSurname(t *testing.T) {
	abstract := "The lecture weighs the glory of Bach and Beethoven against their lives, and names Heinrich Bock as a Christian composer."
	source := "weighs the glory of bach and beethoven against their lives and names heinrich's kids as a christian composer"
	title := "Artistic Freedom vs. Obedience to God - Jane Stuart Smith___146.mp3"
	got := UngroundedTerms(abstract, source, title)
	if !reflect.DeepEqual(got, []string{"Bock"}) {
		t.Fatalf("got %v, want [Bock]", got)
	}
}

func TestUngroundedIgnoresGroundedNames(t *testing.T) {
	abstract := "He discusses Bach and Beethoven, and draws on Dorothee Sölle."
	source := "he discusses bach and beethoven and draws on dorothee sölle"
	if got := UngroundedTerms(abstract, source, ""); len(got) != 0 {
		t.Fatalf("got %v, want none", got)
	}
}

func TestUngroundedIgnoresSentenceInitial(t *testing.T) {
	abstract := "Bradshaw opens with an objection. Sölle answers it later."
	source := "and then something else entirely"
	if got := UngroundedTerms(abstract, source, ""); len(got) != 0 {
		t.Fatalf("sentence-initial words should be skipped, got %v", got)
	}
}

func TestUngroundedIgnoresVocabulary(t *testing.T) {
	abstract := "The argument turns on Scripture and the Church, not on Creation."
	source := "the argument turns on the bible and the church not on creation"
	if got := UngroundedTerms(abstract, source, ""); len(got) != 0 {
		t.Fatalf("got %v, want none", got)
	}
}

func TestUngroundedAllowsPossessiveAgainstStem(t *testing.T) {
	abstract := "The lecture examines Bradshaw's objection and Keyes's reply."
	source := "the lecture examines the objection and the reply"
	title := "Are We Better Than God - Wade Bradshaw___128.mp3"
	got := UngroundedTerms(abstract, source, title)
	if len(got) != 1 || got[0] != "Keyes's" {
		t.Fatalf("got %v, want [Keyes's] - Bradshaw is grounded by the title, Keyes is not", got)
	}
}

func TestUngroundedUsesTitleAsCorpus(t *testing.T) {
	abstract := "The talk surveys Solzhenitsyn's memoirs."
	source := "the talk surveys his memoirs"
	title := "Alexander Solzhenitsyn - part 2 - Donald Drew___84.mp3"
	if got := UngroundedTerms(abstract, source, title); len(got) != 0 {
		t.Fatalf("title should ground Solzhenitsyn, got %v", got)
	}
}
