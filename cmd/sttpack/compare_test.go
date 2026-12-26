package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikebarb/stt/internal/pack"
)

func makeComparePack(density, conf float64, words, spans int, reviewed bool) *pack.Pack {
	p := &pack.Pack{
		Model: pack.ModelInfo{Name: "small.en-q5_1"},
		Statistics: pack.StatisticsInfo{
			Words:               words,
			MeanTokenConfidence: conf,
			LoopDensity:         density,
		},
	}
	if spans > 0 || density > 0 {
		sp := make([]pack.LoopSpan, spans)
		for i := range sp {
			sp[i] = pack.LoopSpan{Start: float64(100 + i*200), End: float64(200 + i*200), Trigger: "unknown"}
		}
		p.Loop = &pack.LoopInfo{Density: density, Spans: sp}
	}
	if reviewed {
		p.Summary = &pack.SummaryInfo{Abstract: "Approved.", Reviewed: true}
	}
	return p
}

func TestCompareVerdictAdvisoryRules(t *testing.T) {
	inc := makeComparePack(0.428, 0.860, 9812, 2, true)
	better := makeComparePack(0.014, 0.945, 10041, 1, false)
	same := makeComparePack(0.428, 0.860, 9812, 2, false)
	worseConf := makeComparePack(0.100, 0.800, 9500, 1, false)
	noGain := makeComparePack(0.425, 0.862, 9820, 2, false)

	if v := compareVerdict(inc, better); v != "promote?" {
		t.Errorf("better = %q, want promote?", v)
	}
	if v := compareVerdict(inc, same); v != "identical" {
		t.Errorf("same = %q, want identical", v)
	}
	if v := compareVerdict(inc, worseConf); v != "no gain" {
		t.Errorf("worseConf = %q, want no gain", v)
	}
	if v := compareVerdict(inc, noGain); v != "no gain" {
		t.Errorf("noGain = %q, want no gain", v)
	}
	if w := incumbentWarnings(inc); !strings.Contains(w, "incumbent reviewed") {
		t.Errorf("missing reviewed warning: %q", w)
	}
}

func TestRenderCompareFileUsesTimestampPrefixAndMarkers(t *testing.T) {
	p := &pack.Pack{
		Model: pack.ModelInfo{Name: "small.en-q5_1"},
		Loop: &pack.LoopInfo{Spans: []pack.LoopSpan{
			{Start: 60, End: 120, Trigger: "music"},
		}},
		Transcript: pack.TranscriptInfo{Segments: []pack.Segment{
			{Start: 5, End: 10, Text: "Opening remarks."},
			{Start: 70, End: 80, Text: "[Music]"},
		}},
	}
	body, hdr := renderCompareFile("CANDIDATE", "x.stt.json", p)
	if hdr != 4 {
		t.Errorf("header lines = %d, want 4", hdr)
	}
	if !strings.Contains(body, "[00:05] Opening remarks.") {
		t.Errorf("missing timestamped plain line:\n%s", body)
	}
	if !strings.Contains(body, "-M[01:10] [Music]") {
		t.Errorf("missing timestamped music line:\n%s", body)
	}
	if strings.Contains(body, "[0000 ") {
		t.Errorf("compare file should not include segment indices:\n%s", body)
	}
}

func TestResolveStemQueryAndReportPending(t *testing.T) {
	incDir := t.TempDir()
	candDir := t.TempDir()
	sheetWrite(t, filepath.Join(incDir, "Talk One___100.stt.json"), sheetTestPack)
	sheetWrite(t, filepath.Join(candDir, "Talk One___100.stt.json"), sheetTestPackNoSpans)
	sheetWrite(t, filepath.Join(candDir, "Talk Two___200.mp3"), "")

	rows, err := buildCompareRows(incDir, candDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	if rows[0].verdict != "no gain" {
		t.Errorf("rows[0] verdict = %q, want no gain (candidate has no confidence recorded)", rows[0].verdict)
	}
	if rows[1].verdict != "pending" {
		t.Errorf("rows[1] verdict = %q, want pending", rows[1].verdict)
	}

	packs, _ := scanPacksByStem(candDir)
	got, err := resolveStemQuery(packs, "___100")
	if err != nil || got != "Talk One___100" {
		t.Errorf("resolveStemQuery(___100) = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(candDir, "Talk One___100.stt.json")); err != nil {
		t.Fatal(err)
	}
}
