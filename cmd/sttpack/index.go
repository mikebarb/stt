package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mikebarb/stt/internal/pack"
)

// indexLine mirrors the transcriber's runStats record, field for field and in
// the same order. Do not reorder: the index is compared and diffed as text.
type indexLine struct {
	SourceFile            string  `json:"source_file"`
	ModelUsed             string  `json:"model_used"`
	AudioSeconds          float64 `json:"audio_seconds"`
	WallSeconds           float64 `json:"wall_seconds"`
	RealtimeFactor        float64 `json:"realtime_factor"`
	Segments              int     `json:"segments"`
	Words                 int     `json:"words"`
	Characters            int     `json:"characters"`
	Tokens                int     `json:"tokens"`
	WordsPerMinute        float64 `json:"words_per_minute"`
	SegmentsPerMinute     float64 `json:"segments_per_minute"`
	MeanSegmentSeconds    float64 `json:"mean_segment_seconds"`
	LongestSegmentSeconds float64 `json:"longest_segment_seconds"`
	MeanTokenConfidence   float64 `json:"mean_token_confidence"`
	MinTokenConfidence    float64 `json:"min_token_confidence"`
	LowConfidenceTokens   int     `json:"low_confidence_tokens"`
	ConfidenceThreshold   float64 `json:"confidence_threshold"`
	StartSeconds          float64 `json:"start_seconds"`
	EndSeconds            float64 `json:"end_seconds"`
	Truncated             bool    `json:"truncated"`
}

// runElapsedSeconds returns the run's wall time, derived from the run's start
// and finish timestamps. The pack stores timestamps rather than a duration,
// so the result is precise to the second.
func runElapsedSeconds(p *pack.Pack) float64 {
	a, err1 := time.Parse(time.RFC3339, p.Run.StartedUTC)
	b, err2 := time.Parse(time.RFC3339, p.Run.FinishedUTC)
	if err1 != nil || err2 != nil {
		return 0
	}
	return b.Sub(a).Seconds()
}

func indexLineFromPack(p *pack.Pack) indexLine {
	return indexLine{
		SourceFile:            p.Source.File,
		ModelUsed:             p.Model.Name,
		AudioSeconds:          p.Run.AudioSeconds,
		WallSeconds:           runElapsedSeconds(p),
		RealtimeFactor:        p.Run.RealtimeRatio,
		Segments:              p.Statistics.Segments,
		Words:                 p.Statistics.Words,
		Characters:            p.Statistics.Characters,
		Tokens:                p.Statistics.Tokens,
		WordsPerMinute:        p.Statistics.WordsPerMinute,
		SegmentsPerMinute:     p.Statistics.SegmentsPerMinute,
		MeanSegmentSeconds:    p.Statistics.MeanSegmentSeconds,
		LongestSegmentSeconds: p.Statistics.LongestSegmentSeconds,
		MeanTokenConfidence:   p.Statistics.MeanTokenConfidence,
		MinTokenConfidence:    p.Statistics.MinTokenConfidence,
		LowConfidenceTokens:   p.Statistics.LowConfidenceTokens,
		ConfidenceThreshold:   p.Statistics.ConfidenceThreshold,
		StartSeconds:          p.Run.StartOffsetSeconds,
		EndSeconds:            p.Run.EndOffsetSeconds,
		Truncated:             p.Run.Truncated,
	}
}

// cmdIndex rebuilds transcripts.index.jsonl from every pack in --dir, one line
// per pack, sorted by file name. The transcriber's index is append-only, so a
// re-transcription or a removed pack leaves extra lines behind; this command
// replaces it with a clean projection of the packs currently on disk.
func cmdIndex(flags map[string]string) error {
	dir := flags["dir"]
	if dir == "" {
		return fmt.Errorf("--dir DIR is required")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	var paths []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".stt.json") {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return fmt.Errorf("no .stt.json packs in %s", dir)
	}

	out := flags["out"]
	if out == "" {
		out = filepath.Join(dir, "out", "transcripts.index.jsonl")
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}

	var b strings.Builder
	for _, path := range paths {
		p, err := pack.Load(path)
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		line, err := json.Marshal(indexLineFromPack(p))
		if err != nil {
			return err
		}
		b.Write(line)
		b.WriteByte('\n')
	}

	if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s: %d line(s)\n", out, len(paths))
	return nil
}
