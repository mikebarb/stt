package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mikebarb/stt/internal/pack"
)

const slimSchema = "stt-slim/1"

// Slim is the browser working format. Field order and tags are part of the
// hash contract: json.Marshal output is what slim-hash is computed over.
type Slim struct {
	Schema          string      `json:"schema"`
	SourceFile      string      `json:"source_file"`
	STTSHA256       string      `json:"stt_sha256"`
	TextSHA256      string      `json:"text_sha256"`
	Abstract        string      `json:"abstract"`
	AbstractSHA256  string      `json:"abstract_sha256"`
	Reviewed        bool        `json:"reviewed"`
	DurationSeconds float64     `json:"duration_seconds"`
	Blocks          []SlimBlock `json:"blocks"`
}

// SlimBlock is one minute bucket: the seek time of its first segment and the
// joined prose of every segment in the bucket.
type SlimBlock struct {
	T    float64 `json:"t"`
	Text string  `json:"text"`
}

// cmdSlim projects a stt-pack/1 into stt-slim/1 and writes <stem>.slim.json
// beside the pack (or to --out). stt_sha256 is over the raw pack bytes as
// stored, so the pack is read as bytes and parsed from those same bytes.
func cmdSlim(path string, flags map[string]string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s, out, warnings, err := buildSlimFromBytes(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}

	outPath := flags["out"]
	if outPath == "" {
		outPath = strings.TrimSuffix(path, ".stt.json") + ".slim.json"
	}
	if err := os.WriteFile(outPath, out, 0o644); err != nil {
		return err
	}

	sum := sha256.Sum256(out)
	fmt.Printf("wrote %s\n", outPath)
	fmt.Printf("  schema          %s\n", s.Schema)
	fmt.Printf("  source_file     %s\n", s.SourceFile)
	fmt.Printf("  blocks          %d\n", len(s.Blocks))
	fmt.Printf("  duration        %.3fs\n", s.DurationSeconds)
	fmt.Printf("  reviewed        %v\n", s.Reviewed)
	fmt.Printf("  stt_sha256      %s\n", s.STTSHA256)
	fmt.Printf("  text_sha256     %s\n", s.TextSHA256)
	fmt.Printf("  slim_sha256     %s\n", hex.EncodeToString(sum[:]))
	if s.AbstractSHA256 != "" {
		fmt.Printf("  abstract_sha256 %s\n", s.AbstractSHA256)
	} else {
		fmt.Println("  abstract        (none yet - phase 1 upload shape)")
	}
	for _, w := range warnings {
		fmt.Printf("  WARNING: %s\n", w)
	}
	return nil
}

// buildSlimFromBytes validates raw (the exact bytes of <stem>.stt.json) and
// projects it into stt-slim/1. Returns the struct, deterministic JSON bytes,
// non-blocking warnings, and an error.
func buildSlimFromBytes(raw []byte) (*Slim, []byte, []string, error) {
	var p pack.Pack
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, nil, nil, fmt.Errorf("parse pack: %w", err)
	}
	if p.Schema != pack.SchemaVersion {
		return nil, nil, nil, fmt.Errorf("schema %q, want %s", p.Schema, pack.SchemaVersion)
	}
	if strings.TrimSpace(p.Source.File) == "" {
		return nil, nil, nil, fmt.Errorf("source.file is empty")
	}
	if strings.TrimSpace(p.Transcript.Text) == "" || len(p.Transcript.Segments) == 0 {
		return nil, nil, nil, fmt.Errorf("transcript is empty")
	}
	if p.Run.Truncated {
		return nil, nil, nil, fmt.Errorf("partial run (truncated=true); not publishable as a full lecture")
	}

	blocks, err := bucketSegments(p.Transcript.Segments)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(blocks) == 0 {
		return nil, nil, nil, fmt.Errorf("projection produced no non-empty blocks")
	}

	s := &Slim{
		Schema:          slimSchema,
		SourceFile:      p.Source.File,
		STTSHA256:       sha256Hex(raw),
		TextSHA256:      p.Transcript.TextSHA256,
		Reviewed:        p.IsReviewed(),
		DurationSeconds: p.Source.DurationSeconds,
		Blocks:          blocks,
	}

	if p.Summary != nil {
		s.Abstract = strings.TrimSpace(p.Summary.Abstract)
	}
	if s.Abstract != "" {
		s.AbstractSHA256 = sha256Hex([]byte(s.Abstract))
	}

	var warnings []string
	if p.Loop != nil && p.Loop.Flagged {
		warnings = append(warnings, fmt.Sprintf(
			"loop flagged: density %.3f over %.0fs of repetition; transcript is probably damaged and any abstract may describe it inaccurately",
			p.Loop.Density, p.Loop.RepetitionSeconds))
	}
	if s.Abstract != "" && p.IsSummaryStale() {
		warnings = append(warnings, "abstract is stale: source_text_sha256 does not match transcript.text_sha256")
	}
	if s.Abstract == "" {
		warnings = append(warnings, "no abstract yet (phase 1 shape)")
	}

	out, err := json.Marshal(s)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("marshal slim: %w", err)
	}
	return s, out, warnings, nil
}

// bucketSegments groups segments into minute blocks using the same rule as
// the markers format (internal/format): minute := int(start) / 60. The block's
// T is the first accepted segment's exact start, not minute*60.
func bucketSegments(segs []pack.Segment) ([]SlimBlock, error) {
	out := make([]SlimBlock, 0, len(segs)/8+1)
	cur := -1
	for _, seg := range segs {
		text := strings.TrimSpace(seg.Text)
		if text == "" {
			continue
		}
		start := seg.Start
		if start < 0 {
			start = 0
		}
		minute := int(start) / 60
		if minute < 0 {
			minute = 0
		}
		if minute != cur {
			out = append(out, SlimBlock{T: start})
			cur = minute
		}
		b := &out[len(out)-1]
		if b.Text == "" {
			b.Text = text
		} else {
			b.Text += " " + text
		}
	}
	return out, nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
