package summary

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Config controls one summarisation run.
type Config struct {
	Model         string
	PromptVersion string
	ChunkWords    int
	OverlapWords  int
	MaxTokens     int
}

// Report describes what one lecture cost, for the batch log.
type Report struct {
	Direct           bool
	Chunks           int
	CleanedWords     int
	ExcludedSpans    int
	ExcludedSeconds  float64
	Calls            int
	PromptTokens     int
	CompletionTokens int
	Truncated        bool
	Elapsed          time.Duration
}

// Output is the result of summarising one pack.
type Output struct {
	Abstract        string
	Model           string
	PromptVersion   string
	Report          Report
	UngroundedTerms []string
}

// minAbstractWords is the floor below which an abstract is regenerated once.
// Small models cannot count words reliably, so length is enforced here rather
// than asked for in the prompt.
const minAbstractWords = 100

// Summarise builds an abstract for the pack at path.
func Summarise(ctx context.Context, c *Client, path string, cfg Config) (Output, error) {
	started := time.Now()
	var out Output

	if cfg.ChunkWords <= 0 {
		cfg.ChunkWords = DefaultChunkWords
	}
	if cfg.OverlapWords < 0 {
		cfg.OverlapWords = DefaultOverlapWords
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = DefaultMaxTokens
	}
	if cfg.PromptVersion == "" {
		cfg.PromptVersion = fmt.Sprintf("%s@%d", PromptVersion, cfg.ChunkWords)
	}
	if cfg.Model == "" {
		cfg.Model = c.Model
	}

	cleaned, err := Clean(path)
	if err != nil {
		return out, err
	}
	out.Report.CleanedWords = cleaned.Words
	out.Report.ExcludedSpans = len(cleaned.Excluded)
	out.Report.ExcludedSeconds = cleaned.ExcludedSeconds

	if cleaned.Words == 0 {
		return out, fmt.Errorf("no speech to summarise after excluding %d span(s)", len(cleaned.Excluded))
	}

	title, speaker := splitTitleSpeaker(cleaned.SourceFile)
	chunks := Split(cleaned.Sections, cfg.ChunkWords, cfg.OverlapWords)
	out.Report.Chunks = len(chunks)

	var (
		abstract     string
		extendSource string
	)

	if len(chunks) == 1 {
		out.Report.Direct = true
		out.Report.Calls++
		res, err := c.Chat(ctx, directSystem(), directUser(title, speaker, chunks[0].Text), cfg.MaxTokens)
		if err != nil {
			return out, fmt.Errorf("direct pass: %w", err)
		}
		out.Report.add(res)
		abstract = res.Text
		extendSource = chunks[0].Text
	} else {
		notes := make([]string, 0, len(chunks))
		for _, ch := range chunks {
			out.Report.Calls++
			res, err := c.Chat(ctx, mapSystem(), mapUser(ch.Index, len(chunks), ch.Text), cfg.MaxTokens/2+100)
			if err != nil {
				return out, fmt.Errorf("map pass, chunk %d/%d: %w", ch.Index, len(chunks), err)
			}
			out.Report.add(res)
			notes = append(notes, res.Text)
		}
		out.Report.Calls++
		res, err := c.Chat(ctx, reduceSystem(), reduceUser(title, speaker, notes), cfg.MaxTokens)
		if err != nil {
			return out, fmt.Errorf("reduce pass: %w", err)
		}
		out.Report.add(res)
		abstract = res.Text
		extendSource = "Section notes:\n" + strings.Join(notes, "\n\n")
	}

	abstract = strings.TrimSpace(abstract)
	if abstract == "" {
		return out, fmt.Errorf("model returned an empty abstract")
	}

	// One retry if the model stopped short. A second attempt with the notes in
	// hand reliably lands in range; a third would only cost time.
	if n := len(strings.Fields(abstract)); n < minAbstractWords {
		out.Report.Calls++
		res, err := c.Chat(ctx, extendSystem(), extendUser(title, speaker, abstract, extendSource, n), cfg.MaxTokens)
		if err == nil {
			out.Report.add(res)
			if m := len(strings.Fields(res.Text)); m > n {
				abstract = strings.TrimSpace(res.Text)
			}
		}
		// On error keep the short abstract: a usable paragraph beats a failed lecture.
	}

	if len(strings.Fields(abstract)) < minAbstractWords {
		out.Report.Truncated = true
	}

	out.Abstract = strings.TrimSpace(abstract)
	out.Model = cfg.Model
	out.PromptVersion = cfg.PromptVersion

	var sourceText strings.Builder
	for _, ch := range chunks {
		sourceText.WriteString(ch.Text)
		sourceText.WriteByte('\n')
	}
	out.UngroundedTerms = UngroundedTerms(out.Abstract, sourceText.String(), cleaned.SourceFile)

	out.Report.Elapsed = time.Since(started)
	return out, nil
}

func (r *Report) add(res Result) {
	r.PromptTokens += res.PromptTokens
	r.CompletionTokens += res.CompletionTokens
	if res.Truncated() {
		r.Truncated = true
	}
}

// splitTitleSpeaker recovers the catalogue metadata the archive encodes in
// filenames: "<title> - <speaker>___<id>.mp3".
func splitTitleSpeaker(name string) (title, speaker string) {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if i := strings.LastIndex(stem, "___"); i >= 0 {
		stem = stem[:i]
	}
	stem = strings.TrimSpace(stem)
	if i := strings.LastIndex(stem, " - "); i >= 0 {
		return strings.TrimSpace(stem[:i]), strings.TrimSpace(stem[i+3:])
	}
	return stem, ""
}
