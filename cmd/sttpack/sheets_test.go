package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sheetTestPack = `{
  "schema": "stt-pack/1",
  "source": {"file": "talk___1.mp3", "duration_seconds": 3600},
  "model": {"name": "small.en-q5_1"},
  "run": {"audio_seconds": 3600, "condition_on_previous_text": true},
  "transcript": {"text": "And so the lecture begins. I think I can play you the whole thing now.", "segments": [
    {"start": 0, "end": 30, "text": "And so the lecture begins."},
    {"start": 1484, "end": 1490, "text": "I think I can play you the whole thing now."}
  ]},
  "statistics": {"segments": 2, "words": 20, "repetition_seconds": 1988,
                  "mean_token_confidence": 0.92, "low_confidence_tokens": 5},
  "loop": {"n": 100, "count": 40, "density": 0.4, "flagged": true,
           "repetition_seconds": 1988,
           "spans": [{"start": 1484.0, "end": 3472.0, "density": 1.0,
                      "words_per_minute": 30.139, "trigger": "unknown"}]},
  "corrections": {"total": 1,
                  "applied": [{"segment": 1, "from": "hole", "to": "whole",
                               "rule": "manual: hole => whole"}]}
}`

// sheetTestPackNoSpans is the same pack after the span dissolved.
const sheetTestPackNoSpans = `{
  "schema": "stt-pack/1",
  "source": {"file": "talk___1.mp3", "duration_seconds": 3600},
  "model": {"name": "small.en-q5_1"},
  "run": {"audio_seconds": 3600, "condition_on_previous_text": true},
  "transcript": {"text": "And so the lecture begins.", "segments": [
    {"start": 0, "end": 30, "text": "And so the lecture begins."}
  ]},
  "statistics": {"segments": 1, "words": 6},
  "loop": {"n": 100, "count": 2, "density": 0.01, "flagged": true},
  "corrections": {"total": 0}
}`

func sheetWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTriageSheetCarriesDecisionsAndFreezesResolved(t *testing.T) {
	dir := t.TempDir()
	sheetWrite(t, filepath.Join(dir, "talk___1.stt.json"), sheetTestPack)
	sheetWrite(t, filepath.Join(dir, "talk___1.mp3"), "")
	flags := map[string]string{"dir": dir}

	if err := cmdTriageSheet(flags); err != nil {
		t.Fatal(err)
	}
	csvPath := filepath.Join(dir, "out", "triage.csv")
	rows, err := readSheet(csvPath)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%d err=%v, want 1", len(rows), err)
	}
	r := rows[0]
	if r["trigger"] != "unknown" || r["audio"] != "present" || r["start"] != "24m 44s" || r["context"] != "True" {
		t.Errorf("unexpected row: trigger=%q audio=%q start=%q context=%q", r["trigger"], r["audio"], r["start"], r["context"])
	}
	if !strings.Contains(r["vlc"], `--start-time=1474`) {
		t.Errorf("vlc padding wrong: %q", r["vlc"])
	}

	// A decision entered in the sheet survives a rebuild.
	r["decision"], r["note"] = "rerun", "music over speech"
	if err := writeSheet(csvPath, triageColumns, rows); err != nil {
		t.Fatal(err)
	}
	if err := cmdTriageSheet(flags); err != nil {
		t.Fatal(err)
	}
	rows, _ = readSheet(csvPath)
	if rows[0]["decision"] != "rerun" || rows[0]["note"] != "music over speech" {
		t.Errorf("decision not carried: %+v", rows[0])
	}

	// The span dissolves: the guard refuses without --allow-empty, then freezes the row.
	sheetWrite(t, filepath.Join(dir, "talk___1.stt.json"), sheetTestPackNoSpans)
	if err := cmdTriageSheet(flags); err == nil {
		t.Fatal("expected refusal to overwrite a populated sheet with no active rows")
	}
	flags["allow-empty"] = ""
	if err := cmdTriageSheet(flags); err != nil {
		t.Fatal(err)
	}
	rows, _ = readSheet(csvPath)
	if len(rows) != 1 || rows[0]["status"] != "resolved" || rows[0]["now_spans"] != "0" || rows[0]["decision"] != "rerun" {
		t.Errorf("frozen row wrong: %+v", rows)
	}
}

func TestCorrectionsSheetBuildsContextAndFreezesRemoved(t *testing.T) {
	dir := t.TempDir()
	sheetWrite(t, filepath.Join(dir, "talk___1.stt.json"), sheetTestPack)
	flags := map[string]string{"dir": dir}

	if err := cmdCorrectionsSheet(flags); err != nil {
		t.Fatal(err)
	}
	csvPath := filepath.Join(dir, "out", "corrections.csv")
	rows, err := readSheet(csvPath)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%d err=%v, want 1", len(rows), err)
	}
	r := rows[0]
	if r["manual"] != "True" || !strings.Contains(r["context"], "whole") || r["from"] != "hole" {
		t.Errorf("unexpected row: %+v", r)
	}

	rows[0]["status"] = "checked"
	if err := writeSheet(csvPath, correctionsColumns, rows); err != nil {
		t.Fatal(err)
	}
	if err := cmdCorrectionsSheet(flags); err != nil {
		t.Fatal(err)
	}
	rows, _ = readSheet(csvPath)
	if rows[0]["status"] != "checked" {
		t.Errorf("status not carried: %+v", rows[0])
	}

	// Ledger emptied: row freezes as removed.
	sheetWrite(t, filepath.Join(dir, "talk___1.stt.json"), sheetTestPackNoSpans)
	flags["allow-empty"] = ""
	if err := cmdCorrectionsSheet(flags); err != nil {
		t.Fatal(err)
	}
	rows, _ = readSheet(csvPath)
	if len(rows) != 1 || rows[0]["status"] != "removed" {
		t.Errorf("frozen row wrong: %+v", rows)
	}
}
