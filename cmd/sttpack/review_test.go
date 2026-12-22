package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikebarb/stt/internal/pack"
)

func TestRenderAndParseEditFileRoundTrip(t *testing.T) {
	p := &pack.Pack{
		Source: pack.SourceInfo{File: "Lecture___12.mp3"},
		Transcript: pack.TranscriptInfo{
			Segments: []pack.Segment{
				{Index: 0, Start: 0, End: 5, Text: "Opening with Dorothee Sölle."},
				{Index: 1, Start: 5, End: 10, Text: ""},
				{Index: 2, Start: 4072, End: 4080, Text: "Past an hour at 67:52."},
			},
		},
	}

	content, headerLines := renderEditFile(p, "Lecture___12.stt.json", 2)
	if headerLines < 8 {
		t.Fatalf("headerLines = %d, want at least 8", headerLines)
	}
	if !strings.Contains(content, "[0002 67:52] Past an hour at 67:52.") {
		t.Errorf("expected 67:52 timestamp line in:\n%s", content)
	}

	got, badLine, err := parseEditFile(content, len(p.Transcript.Segments))
	if err != nil {
		t.Fatalf("parseEditFile failed at line %d: %v", badLine, err)
	}
	for i, seg := range p.Transcript.Segments {
		if got[i] != seg.Text {
			t.Errorf("seg %d = %q, want %q", i, got[i], seg.Text)
		}
	}
}

func TestParseEditFileRejectsCorruption(t *testing.T) {
	cases := map[string]string{
		"deleted middle": "[0000 00:00] a\n[0002 00:10] c\n",
		"reordered":      "[0001 00:05] b\n[0000 00:00] a\n",
		"deleted last":   "[0000 00:00] a\n[0001 00:05] b\n",
		"broken prefix":  "[0000 00:00] a\nplain line\n[0002 00:10] c\n",
	}
	for name, body := range cases {
		if _, _, err := parseEditFile(body, 3); err == nil {
			t.Errorf("%s: expected parse error", name)
		}
	}
}

func TestDiffWords(t *testing.T) {
	cases := []struct {
		oldText, newText string
		wantFrom, wantTo string
	}{
		{"Now we heard from Dr. Rookmacher this week", "Now we heard from Dr. Rookmaaker this week", "Rookmacher", "Rookmaaker"},
		{"following uh jasper's start and high digger Karl", "following uh Jaspers, Sartre, and Heidegger, Karl", "jasper's start and high digger", "Jaspers, Sartre, and Heidegger,"},
		{"god is good", "God is good", "god", "God"},
		{"the cat", "the big cat", "the", "the big"},
		{"the very big cat", "the big cat", "very", ""},
		{"", "[Music]", "", "[Music]"},
	}
	for _, tc := range cases {
		from, to := diffWords(tc.oldText, tc.newText)
		if from != tc.wantFrom || to != tc.wantTo {
			t.Errorf("diffWords(%q, %q) = (%q, %q), want (%q, %q)",
				tc.oldText, tc.newText, from, to, tc.wantFrom, tc.wantTo)
		}
	}
}

func TestResolveFromCSVWithBOM(t *testing.T) {
	dir := t.TempDir()

	// PowerShell 5.1 Export-Csv -Encoding UTF8 always prefixes a UTF-8 BOM.
	triageCSV := filepath.Join(dir, "triage.csv")
	triageBody := "\uFEFF" +
		"\"row\",\"pack\",\"span\",\"start_s\",\"end_s\",\"wpm\",\"trigger\",\"density\",\"status\",\"note\"\r\n" +
		"\"1\",\"Talk___1\",\"1\",\"102.0\",\"239.4\",\"87.3\",\"music\",\"0.55\",\"\",\"check hymn\"\r\n" +
		"\"\",\"Talk___2\",\"1\",\"10.0\",\"50.0\",\"60.0\",\"unknown\",\"1.0\",\"resolved\",\"done\"\r\n"
	if err := os.WriteFile(triageCSV, []byte(triageBody), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := resolveFromCSV(triageCSV, 1, 20, false)
	if err != nil {
		t.Fatalf("triage row 1: %v", err)
	}
	if got.packPath != filepath.Join(dir, "Talk___1.stt.json") {
		t.Errorf("packPath = %q", got.packPath)
	}
	if got.startSec != 102.0 || got.stopSec != 259.4 || !got.hasStop {
		t.Errorf("window = %.1f..%.1f (hasStop=%v)", got.startSec, got.stopSec, got.hasStop)
	}
	if _, err := resolveFromCSV(triageCSV, 2, 20, false); err == nil {
		t.Errorf("expected frozen row 2 to be rejected")
	}

	corrCSV := filepath.Join(dir, "corrections.csv")
	corrBody := "\uFEFF" +
		"\"row\",\"pack\",\"segment\",\"start_s\",\"from\",\"to\",\"rule\",\"status\",\"note\"\r\n" +
		"\"3\",\"Art___12\",\"102\",\"353.0\",\"Rookmacher\",\"Rookmaaker\",\"Rookmacher => Rookmaaker\",\"\",\"\"\r\n"
	if err := os.WriteFile(corrCSV, []byte(corrBody), 0o644); err != nil {
		t.Fatal(err)
	}

	got2, err := resolveFromCSV(corrCSV, 3, 20, false)
	if err != nil {
		t.Fatalf("corrections row 3: %v", err)
	}
	if got2.segIdx != 102 || got2.startSec != 353.0 || got2.stopSec != 393.0 {
		t.Errorf("corrections target = %+v", got2)
	}
}

func TestParseTimestamp(t *testing.T) {
	cases := map[string]float64{
		"353":     353,
		"5m53s":   353,
		"5m 53s":  353,
		"05:53":   353,
		"67:52":   4072,
		"1:07:52": 4072,
	}
	for in, want := range cases {
		got, err := parseTimestamp(in)
		if err != nil || got != want {
			t.Errorf("parseTimestamp(%q) = (%v, %v), want %v", in, got, err, want)
		}
	}
}

func TestRenderEditFileMarksSpansAndParseStrips(t *testing.T) {
	p := &pack.Pack{
		Loop: &pack.LoopInfo{Spans: []pack.LoopSpan{
			{Start: 5, End: 10, Trigger: "music"},
			{Start: 40, End: 50, Trigger: "unknown"},
		}},
		Transcript: pack.TranscriptInfo{Segments: []pack.Segment{
			{Start: 0, End: 1, Text: "plain"},
			{Start: 5, End: 9, Text: "a hymn"},
			{Start: 9.5, End: 20, Text: "kept"},
			{Start: 45, End: 50, Text: "looped"},
		}},
	}
	content, _ := renderEditFile(p, "x.stt.json", 0)
	for _, want := range []string{
		"[0000 00:00] plain",
		"-M[0001 00:05] a hymn",
		"[0002 00:09] kept",
		"-![0003 00:45] looped",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("missing %q in:\n%s", want, content)
		}
	}

	got, _, err := parseEditFile(content, 4)
	if err != nil {
		t.Fatal(err)
	}
	if got[1] != "a hymn" || got[2] != "kept" || got[3] != "looped" {
		t.Errorf("prefix not stripped: %q", got)
	}
}

func TestReviewMarkerRemovalUpdatesIncludedAndStalesSummary(t *testing.T) {
	p := &pack.Pack{
		Loop: &pack.LoopInfo{Spans: []pack.LoopSpan{
			{Start: 10, End: 50, Trigger: "music"},
		}},
		Transcript: pack.TranscriptInfo{
			TextSHA256: "abc123",
			Segments: []pack.Segment{
				{Start: 10, End: 20, Text: "intro before song"},
				{Start: 20, End: 40, Text: "[Music]"},
				{Start: 40, End: 50, Text: "commentary after song"},
			},
		},
		Summary: &pack.SummaryInfo{Abstract: "Old.", SourceTextSHA256: "abc123"},
	}

	content, _ := renderEditFile(p, "x.stt.json", 0)
	// Reviewer deletes -M from seg 0 and seg 2, leaving seg 1 excluded.
	edited := strings.Replace(content, "-M[0000 00:10]", "[0000 00:10]", 1)
	edited = strings.Replace(edited, "-M[0002 00:40]", "[0002 00:40]", 1)

	_, marked, _, err := parseEditFileWithMarks(edited, 3)
	if err != nil {
		t.Fatal(err)
	}
	mc := computeMarkChanges(p, marked)
	if !mc.changed() || len(mc.newIncluded) != 2 {
		t.Fatalf("unexpected markChange: %+v", mc)
	}

	trial, _, err := applyReviewChanges(p, nil, mc)
	if err != nil {
		t.Fatal(err)
	}
	if !trial.IsSummaryStale() {
		t.Error("expected summary to be marked stale")
	}
	marks := segmentMarkers(trial)
	if marks[0] != 0 || marks[1] != 'M' || marks[2] != 0 {
		t.Errorf("post-save marks = %v, want [0 'M' 0]", marks)
	}
}
