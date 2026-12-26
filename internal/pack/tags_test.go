package pack

import "testing"

func TestTagsStateTransitions(t *testing.T) {
	p := &Pack{Transcript: TranscriptInfo{TextSHA256: "aaa"}}
	if p.TagsState() != TagsMissing {
		t.Errorf("nil tags = %v, want TagsMissing", p.TagsState())
	}
	p.Tags = &TagInfo{SourceTextSHA256: "aaa"}
	if p.TagsState() != TagsFresh {
		t.Errorf("fresh = %v", p.TagsState())
	}
	p.Tags.SourceTextSHA256 = "bbb"
	if p.TagsState() != TagsStale {
		t.Errorf("stale = %v", p.TagsState())
	}
	p.Tags.Reviewed = true
	if p.TagsState() != TagsReviewed {
		t.Errorf("reviewed+stale = %v", p.TagsState())
	}
	p.Tags.SourceTextSHA256 = "aaa"
	if p.TagsState() != TagsFresh {
		t.Errorf("reviewed+fresh should be Fresh, got %v", p.TagsState())
	}
}
