package pack

import "testing"

// TestSummaryStateHonoursReviewed pins the rule that a person's approval of an
// abstract outranks an automatic regeneration.
//
// A reviewed abstract whose transcript later changes is SummaryReviewed, not
// SummaryStale. The distinction is what stops summarise.exe silently replacing
// hand-written text when a correction to the transcript makes it out of date.
func TestSummaryStateHonoursReviewed(t *testing.T) {
	p := &Pack{
		Transcript: TranscriptInfo{TextSHA256: "hash-1"},
	}

	// No summary at all.
	if got := p.SummaryState(); got != SummaryMissing {
		t.Fatalf("no summary: got %s, want %s", got, SummaryMissing)
	}

	// Reviewed and in step with the transcript.
	p.SetSummary(SummaryInfo{Abstract: "An abstract.", Reviewed: true})
	if p.Summary.SourceTextSHA256 != "hash-1" {
		t.Fatalf("SetSummary did not adopt the transcript hash: %q", p.Summary.SourceTextSHA256)
	}
	if got := p.SummaryState(); got != SummaryFresh {
		t.Fatalf("fresh reviewed: got %s, want %s", got, SummaryFresh)
	}

	// The transcript is corrected after the abstract was approved.
	p.Transcript.TextSHA256 = "hash-2"
	if got := p.SummaryState(); got != SummaryReviewed {
		t.Fatalf("stale reviewed: got %s, want %s", got, SummaryReviewed)
	}

	// The same pack without the review flag is ordinary stale, and may be
	// regenerated automatically.
	p.Summary.Reviewed = false
	if got := p.SummaryState(); got != SummaryStale {
		t.Fatalf("stale unreviewed: got %s, want %s", got, SummaryStale)
	}

	// The convergence path: fix-abstract re-syncs the hash, and the pack
	// returns to fresh without an LLM call.
	p.Summary.Reviewed = true
	p.Summary.SourceTextSHA256 = p.Transcript.TextSHA256
	if got := p.SummaryState(); got != SummaryFresh {
		t.Fatalf("re-synced reviewed: got %s, want %s", got, SummaryFresh)
	}
}
