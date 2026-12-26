package pack

// TagInfo is the tags block written by `sttpack tags`.
type TagInfo struct {
	Topics           []string  `json:"topics,omitempty"`
	People           []string  `json:"people,omitempty"`
	Works            []string  `json:"works,omitempty"`
	Scripture        []string  `json:"scripture,omitempty"`
	Genre            *GenreTag `json:"genre,omitempty"`
	Ungrounded       []string  `json:"ungrounded,omitempty"`
	Model            string    `json:"model,omitempty"`
	PromptVersion    string    `json:"prompt_version,omitempty"`
	SourceTextSHA256 string    `json:"source_text_sha256,omitempty"`
	Reviewed         bool      `json:"reviewed,omitempty"`
	ReviewedUTC      string    `json:"reviewed_utc,omitempty"`
}

type GenreTag struct {
	Code        string  `json:"code"`
	Confidence  float64 `json:"confidence"`
	Alternative string  `json:"alternative,omitempty"`
	Reason      string  `json:"reason,omitempty"`
	Source      string  `json:"source,omitempty"` // "library", "title" or "model"
}

type TagState int

const (
	TagsMissing TagState = iota
	TagsFresh
	TagsStale
	TagsReviewed
)

// TagsState mirrors SummaryState: Reviewed means reviewed and the transcript
// has changed since. A reviewed assignment whose transcript is unchanged is
// Fresh.
func (p *Pack) TagsState() TagState {
	if p == nil || p.Tags == nil {
		return TagsMissing
	}
	stale := p.Tags.SourceTextSHA256 != p.Transcript.TextSHA256
	if p.Tags.Reviewed && stale {
		return TagsReviewed
	}
	if stale {
		return TagsStale
	}
	return TagsFresh
}

func (p *Pack) IsTagsReviewed() bool {
	return p != nil && p.Tags != nil && p.Tags.Reviewed
}
