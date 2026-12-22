package summary

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
)

// packView is a minimal read-only view of a pack file. It uses the JSON tags
// observed in the pack schema so this package does not depend on the internal
// Go type names of internal/pack.
type packView struct {
	Source struct {
		File string `json:"file"`
	} `json:"source"`
	Transcript struct {
		Text       string `json:"text"`
		TextSHA256 string `json:"text_sha256"`
		Segments   []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		} `json:"segments"`
	} `json:"transcript"`
	Loop *struct {
		Spans []struct {
			Start   float64 `json:"start"`
			End     float64 `json:"end"`
			Trigger string  `json:"trigger"`
		} `json:"spans"`
		Included []struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
		} `json:"included"`
		ManualExcluded []struct {
			Start  float64 `json:"start"`
			End    float64 `json:"end"`
			Marker string  `json:"marker"`
		} `json:"manual_excluded"`
	} `json:"loop"`
}

// ExcludedSpan records a region removed before the text reached the model.
type ExcludedSpan struct {
	StartSeconds float64 `json:"start_seconds"`
	EndSeconds   float64 `json:"end_seconds"`
	Seconds      float64 `json:"seconds"`
	Trigger      string  `json:"trigger,omitempty"`
	Reason       string  `json:"reason"`
}

// Cleaned is the transcript after the pack's repetition and music spans have
// been removed, with an inline marker left in their place.
type Cleaned struct {
	Sections        []string
	Text            string
	Words           int
	SourceFile      string
	TextSHA256      string
	Excluded        []ExcludedSpan
	ExcludedSeconds float64
}

// Clean reads a pack and removes every span the loop detector recorded.
func Clean(path string) (Cleaned, error) {
	var out Cleaned
	data, err := os.ReadFile(path)
	if err != nil {
		return out, err
	}
	var v packView
	if err := json.Unmarshal(data, &v); err != nil {
		return out, fmt.Errorf("pack %s: %w", path, err)
	}

	out.SourceFile = v.Source.File
	out.TextSHA256 = v.Transcript.TextSHA256

	if v.Loop != nil {
		for _, s := range v.Loop.Spans {
			if s.End <= s.Start {
				continue
			}

			reason := "unintelligible or repeated audio"
			switch s.Trigger {
			case "music":
				reason = "music"
			case "laughter":
				reason = "laughter and audience noise"
			}

			out.Excluded = append(out.Excluded, ExcludedSpan{
				StartSeconds: round3(s.Start),
				EndSeconds:   round3(s.End),
				Seconds:      round3(s.End - s.Start),
				Trigger:      s.Trigger,
				Reason:       reason,
			})
		}
	}

	if v.Loop != nil {
		for _, r := range v.Loop.ManualExcluded {
			if r.End <= r.Start {
				continue
			}
			trigger := ""
			switch r.Marker {
			case "M":
				trigger = "music"
			case "L":
				trigger = "laughter"
			}
			out.Excluded = append(out.Excluded, ExcludedSpan{
				StartSeconds: round3(r.Start),
				EndSeconds:   round3(r.End),
				Seconds:      round3(r.End - r.Start),
				Trigger:      trigger,
				Reason:       "excluded by reviewer",
			})
		}
	}

	sort.Slice(out.Excluded, func(i, j int) bool {
		return out.Excluded[i].StartSeconds < out.Excluded[j].StartSeconds
	})
	for _, s := range out.Excluded {
		out.ExcludedSeconds += s.Seconds
	}

	var included []timeRange
	if v.Loop != nil {
		for _, r := range v.Loop.Included {
			if r.End <= r.Start {
				continue
			}
			included = append(included, timeRange{
				start: round3(r.Start),
				end:   round3(r.End),
			})
		}
	}

	segs := v.Transcript.Segments
	if len(segs) == 0 {
		text := strings.TrimSpace(v.Transcript.Text)
		if text != "" {
			out.Sections = []string{text}
			out.Text = text
			out.Words = countWords(text)
		}
		return out, nil
	}

	var (
		runOpen    bool
		runEnd     float64
		runTrigger string
	)
	flush := func() {
		if !runOpen {
			return
		}
		out.Sections = append(out.Sections, formatMarker(runEnd, runTrigger))
		runOpen = false
	}

	for _, seg := range segs {
		text := strings.TrimSpace(seg.Text)
		if text == "" {
			continue
		}
		sp, inside := spanFor(seg.Start, seg.End, out.Excluded)
		if inside && !inTimeRanges(seg.Start, seg.End, included) {
			if !runOpen {
				runOpen = true
				runEnd = sp.EndSeconds
				runTrigger = sp.Trigger
			} else if sp.EndSeconds > runEnd {
				runEnd = sp.EndSeconds
			}
			continue
		}
		flush()
		out.Sections = append(out.Sections, text)
	}
	flush()

	out.Text = strings.Join(out.Sections, " ")
	for _, sec := range out.Sections {
		if isMarker(sec) {
			continue
		}
		out.Words += countWords(sec)
	}
	return out, nil
}

// spanFor tests the segment midpoint so a segment that merely touches a
// boundary is kept.
func spanFor(start, end float64, spans []ExcludedSpan) (ExcludedSpan, bool) {
	mid := (start + end) / 2
	for _, sp := range spans {
		if mid >= sp.StartSeconds && mid < sp.EndSeconds {
			return sp, true
		}
	}
	return ExcludedSpan{}, false
}

type timeRange struct {
	start float64
	end   float64
}

func inTimeRanges(start, end float64, ranges []timeRange) bool {
	mid := (start + end) / 2
	for _, r := range ranges {
		if mid >= r.start && mid < r.end {
			return true
		}
	}
	return false
}

func isMarker(s string) bool { return strings.HasPrefix(s, "[...") }

func formatMarker(endSeconds float64, trigger string) string {
	d := formatDuration(endSeconds)
	switch trigger {
	case "music":
		return fmt.Sprintf("[... %s of music omitted ...]", d)
	case "laughter":
		return fmt.Sprintf("[... %s of laughter and audience noise omitted ...]", d)
	default:
		return fmt.Sprintf("[... %s of unintelligible or repeated audio omitted ...]", d)
	}
}

func formatDuration(seconds float64) string {
	total := int(math.Round(seconds))
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh%02dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm%02ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}

func countWords(s string) int { return len(strings.Fields(s)) }

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
