package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikebarb/stt/internal/pack"
)

func TestAbstractFromBodyJoinsAndSkipsHeader(t *testing.T) {
	in := "# Abstract: x   reviewed: False\r\n#   Term\r\n#\r\nFirst line\r\nsecond line\r\n\r\nthird.\r\n"
	got := abstractFromBody(in)
	if got != "First line second line third." {
		t.Errorf("got %q", got)
	}
}

func TestWriteVimTermsScript(t *testing.T) {
	path, err := writeVimTermsScript(nil)
	if err != nil || path != "" {
		t.Fatalf("empty terms should produce no script: %q %v", path, err)
	}
	path, err = writeVimTermsScript([]string{"Athanasius", "Wittenberg"})
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	data, _ := os.ReadFile(path)
	s := string(data)
	if !strings.Contains(s, `matchadd('STTTerm', '\VAthanasius', 102)`) ||
		!strings.Contains(s, `matchadd('STTTerm', '\VWittenberg', 102)`) {
		t.Errorf("script missing matches:\n%s", s)
	}
}

func TestWriteAbstractDecisionSignsOffAndResyncs(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "talk___1.stt.json")
	if err := os.WriteFile(src, []byte(sheetTestPackNoSpans), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := pack.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	p.SetSummary(pack.SummaryInfo{Abstract: "Old abstract text.", Model: "qwen2.5-3b-instruct"})
	if err := pack.WriteAtomic(src, p); err != nil {
		t.Fatal(err)
	}

	if err := writeAbstractDecision(p, src, "Edited abstract text.", true); err != nil {
		t.Fatal(err)
	}
	q, err := pack.Load(src)
	if err != nil {
		t.Fatal(err)
	}
	if !q.IsReviewed() {
		t.Error("expected reviewed=true after sign-off")
	}
	if q.Summary.SourceTextSHA256 != q.Transcript.TextSHA256 {
		t.Error("source hash not re-synced on sign-off")
	}
	if q.Summary.Abstract != "Edited abstract text." {
		t.Errorf("abstract = %q", q.Summary.Abstract)
	}
	if q.IsSummaryStale() {
		t.Error("summary should be fresh after sign-off")
	}
}

func TestAppendQueueRecordsRegenAndHold(t *testing.T) {
	dir := t.TempDir()
	packPath := filepath.Join(dir, "talk___1.stt.json")
	sheetWrite(t, packPath, sheetTestPackNoSpans)

	if err := appendQueue(packPath, "transcript-edit", "regen"); err != nil {
		t.Fatal(err)
	}
	if err := appendQueue(packPath, "transcript-edit", "hold"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(queuePath(packPath))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 queue lines, got %d:\n%s", len(lines), data)
	}
	f := strings.Fields(lines[0])
	// <utc> <stem> <reason> <action>
	if len(f) != 4 || f[1] != "talk___1" || f[2] != "transcript-edit" || f[3] != "regen" {
		t.Errorf("bad regen line: %q", lines[0])
	}
	if !strings.HasSuffix(lines[1], " hold") {
		t.Errorf("bad hold line: %q", lines[1])
	}
}
