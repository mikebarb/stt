package pack

import (
    "strings"
    "testing"
)

func TestRefreshTranscriptUpdatesHashAndMarksSummaryStale(t *testing.T) {
    p := Build(BuildInput{
        SourcePath:   "talk.mp3",
        ModelName:    "small.en-q5_1",
        AudioSeconds: 60,
        Segments:     sampleSegments(),
    })
    p.SetSummary(SummaryInfo{Abstract: "Existing abstract.", Model: "qwen2.5-3b-instruct"})
    if p.IsSummaryStale() {
        t.Fatal("summary should be fresh before edit")
    }

    origSHA := p.Transcript.TextSHA256
    p.Transcript.Segments[0].Text = "Edited opening segment text."
    applied := []CorrectionApplied{{Segment: 0, From: "old", To: "Edited", Rule: "manual"}}

    if err := p.RefreshTranscript(applied, "dist/corrections.txt", "abc123"); err != nil {
        t.Fatal(err)
    }

    if p.Transcript.TextSHA256 == origSHA {
        t.Fatal("TextSHA256 did not change after transcript edit")
    }
    if !p.IsSummaryStale() {
        t.Fatal("expected summary to be marked stale after transcript edit")
    }
    if p.Corrections.Total != 1 || len(p.Corrections.Applied) != 1 {
        t.Fatalf("Corrections.Total = %d, want 1", p.Corrections.Total)
    }

    var rendered strings.Builder
    if err := RenderSegments(&rendered, p.ToFormatSegments()); err != nil {
        t.Fatal(err)
    }
    if rendered.String() != p.Transcript.Text {
        t.Fatal("rendered segments do not match stored Transcript.Text")
    }
}