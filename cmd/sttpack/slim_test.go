package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mikebarb/stt/internal/pack"
)

func slimTestPack(segs []pack.Segment, abstract string, reviewed bool) *pack.Pack {
	p := &pack.Pack{
		Schema: pack.SchemaVersion,
		Source: pack.SourceInfo{File: "Test Lecture___1.mp3", DurationSeconds: 200},
		Transcript: pack.TranscriptInfo{
			Text:       "joined",
			TextSHA256: "text-hash",
			Segments:   segs,
		},
	}
	p.Transcript.SegmentCount = len(segs)
	if abstract != "" || reviewed {
		p.Summary = &pack.SummaryInfo{Abstract: abstract, Reviewed: reviewed, SourceTextSHA256: "text-hash"}
	}
	return p
}

func TestSlimBucketMinuteBoundaries(t *testing.T) {
	segs := []pack.Segment{
		{Start: 0.0, Text: "zero"},
		{Start: 59.5, Text: "fiftynine"}, // still minute 0
		{Start: 60.0, Text: "sixty"},     // minute 1
		{Start: 61.4, Text: "sixtyone"},
		{Start: 179.9, Text: "last"}, // minute 2
	}
	blocks, err := bucketSegments(segs)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 3 {
		t.Fatalf("blocks = %d, want 3", len(blocks))
	}
	if blocks[0].T != 0.0 || blocks[0].Text != "zero fiftynine" {
		t.Errorf("block0 = %+v", blocks[0])
	}
	if blocks[1].T != 60.0 || blocks[1].Text != "sixty sixtyone" {
		t.Errorf("block1 = %+v (T must be the segment start)", blocks[1])
	}
	if blocks[2].T != 179.9 {
		t.Errorf("block2 T = %v, want 179.9", blocks[2].T)
	}
}

func TestSlimBucketSkipsEmptyAndSilentMinutes(t *testing.T) {
	segs := []pack.Segment{
		{Start: 0.0, Text: "  "},
		{Start: 5.0, Text: "a"},
		{Start: 125.0, Text: "b"}, // no block for silent minute 1
	}
	blocks, _ := bucketSegments(segs)
	if len(blocks) != 2 {
		t.Fatalf("blocks = %d, want 2", len(blocks))
	}
	if blocks[0].Text != "a" || blocks[1].Text != "b" || blocks[1].T != 125.0 {
		t.Errorf("blocks = %+v", blocks)
	}
}

func TestSlimEmptyAbstractGivesEmptyHash(t *testing.T) {
	raw, _ := json.Marshal(slimTestPack([]pack.Segment{{Start: 0, Text: "x"}}, "", false))
	s, _, _, err := buildSlimFromBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	if s.Abstract != "" || s.AbstractSHA256 != "" {
		t.Errorf("abstract/hash must both be empty when there is no abstract, got %q / %q", s.Abstract, s.AbstractSHA256)
	}
}

func TestSlimTruncatedRunRejected(t *testing.T) {
	p := slimTestPack([]pack.Segment{{Start: 0, Text: "x"}}, "", false)
	p.Run.Truncated = true
	raw, _ := json.Marshal(p)
	if _, _, _, err := buildSlimFromBytes(raw); err == nil {
		t.Fatal("truncated run should be rejected")
	}
}

func TestSlimNonASCIIRoundTrip(t *testing.T) {
	p := slimTestPack([]pack.Segment{{Start: 0, Text: "Dorothee Sölle — Cézanne"}}, "Abstract with Sölle.", true)
	raw, _ := json.Marshal(p)
	s, out, _, err := buildSlimFromBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.Blocks[0].Text, "Sölle") || !strings.Contains(s.Abstract, "Sölle") {
		t.Error("non-ASCII lost")
	}
	var back Slim
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if back.Blocks[0].Text != s.Blocks[0].Text {
		t.Error("round-trip mismatch")
	}
}

func TestSlimDeterministicBytesAndHashes(t *testing.T) {
	p := slimTestPack([]pack.Segment{
		{Start: 0, Text: "a & b <c>"},
		{Start: 70, Text: "d"},
	}, "abstract & <tag>", true)
	raw, _ := json.Marshal(p)

	s, first, _, err := buildSlimFromBytes(raw)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		_, again, _, err := buildSlimFromBytes(raw)
		if err != nil || string(first) != string(again) {
			t.Fatalf("marshal not deterministic on iteration %d", i)
		}
	}
	if !strings.Contains(string(first), `\u0026`) {
		t.Error("expected Go's default HTML escaping in json.Marshal output")
	}
	if strings.HasSuffix(string(first), "\n") {
		t.Error("json.Marshal must not emit a trailing newline")
	}

	wantSTT := sha256.Sum256(raw)
	if s.STTSHA256 != hex.EncodeToString(wantSTT[:]) {
		t.Error("stt_sha256 is not the hash of the raw pack bytes")
	}
	wantAbs := sha256.Sum256([]byte(s.Abstract))
	if s.AbstractSHA256 != hex.EncodeToString(wantAbs[:]) {
		t.Error("abstract_sha256 is not the hash of the abstract bytes")
	}
}
