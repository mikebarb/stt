package pack

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

// RefreshTranscript rebuilds all transcript-derived fields after one or more
// segments have been edited in place: Transcript.Text, Transcript.TextSHA256,
// word/character/WPM counts, loop analysis, and Corrections provenance.
//
// Acoustic fields (tokens, confidences, audit) are left untouched as the raw
// record from Whisper. Any attached Summary is left untouched so
// IsSummaryStale() flips to true automatically when the text hash changes.
func (p *Pack) RefreshTranscript(applied []CorrectionApplied, rulesFile, rulesSHA string) error {
	fsegs := p.ToFormatSegments()

	var rendered strings.Builder
	if err := RenderSegments(&rendered, fsegs); err != nil {
		return err
	}
	text := rendered.String()
	sum := sha256.Sum256([]byte(text))

	p.Transcript.Text = text
	p.Transcript.TextSHA256 = hex.EncodeToString(sum[:])
	p.Transcript.SegmentCount = len(p.Transcript.Segments)

	words := len(strings.Fields(text))
	p.Statistics.Words = words
	p.Statistics.Characters = utf8.RuneCountInString(text)
	p.Statistics.Segments = len(p.Transcript.Segments)

	dur := p.Run.AudioSeconds
	if dur <= 0 {
		dur = p.Source.DurationSeconds
	}
	if dur > 0 {
		p.Statistics.WordsPerMinute = round3(float64(words) / (dur / 60.0))
	}

	var prevIncluded, prevExcluded []TimeRange
	if p.Loop != nil {
		prevIncluded = append([]TimeRange(nil), p.Loop.Included...)
		prevExcluded = append([]TimeRange(nil), p.Loop.ManualExcluded...)
	}

	loop := DetectLoops(fsegs, DefaultLoopN, DefaultLoopMinCount, DefaultLoopMinDensity)
	p.Statistics.LoopDensity = loop.Density
	p.Statistics.RepetitionSeconds = loop.RepetitionSeconds
	if loop.IsLoop() || len(loop.Spans) > 0 {
		lp := loop
		lp.Included = prevIncluded
		lp.ManualExcluded = prevExcluded
		p.Loop = &lp
	} else {
		p.Loop = nil
	}

	if len(applied) > 0 {
		if rulesFile != "" {
			p.Corrections.File = rulesFile
			p.Corrections.SHA256 = rulesSHA
		}
		p.Corrections.Applied = append(p.Corrections.Applied, applied...)
		p.Corrections.Total = len(p.Corrections.Applied)
	}
	return nil
}
