package tags

import (
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mikebarb/stt/internal/pack"
)

type Candidate struct {
	Term  string
	Count int
	DF    int
	Score float64
	Cap   bool
}

type token struct {
	Text          string
	Lower         string
	Start         int
	End           int
	Gap           string
	Cap           bool
	Alpha         bool
	SentenceStart bool
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

var stopWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`a about above across after again against all also although am an and any are as at be because been before being below between both but by can could did do does doing down during each few for from further had has have having he her here hers herself him himself his how however i if in into is it its itself just me more most my myself no nor not now of off on once only or other our ours ourselves out over own same shall she should so some such than that the their theirs them themselves then there these they this those though through thus to too under until up upon us very was we were what when where which while who whom why will with within without would you your yours yourself yourselves`) {
		m[w] = true
	}
	return m
}()

func isConnector(w string) bool {
	switch w {
	case "of", "the", "de", "van", "von", "der", "la", "le", "el", "al", "bin", "ibn", "du", "del":
		return true
	}
	return false
}

func tokenize(s string) []token {
	var toks []token
	sentenceStart := true
	lastEnd := 0
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if isWordRune(r) {
			start := i
			var b strings.Builder
			j := i
			for j < len(s) {
				r2, sz := utf8.DecodeRuneInString(s[j:])
				if isWordRune(r2) {
					b.WriteRune(r2)
					j += sz
					continue
				}
				if (r2 == '\'' || r2 == '’' || r2 == '-') && j+sz < len(s) {
					r3, _ := utf8.DecodeRuneInString(s[j+sz:])
					if isWordRune(r3) {
						b.WriteRune(r2)
						j += sz
						continue
					}
				}
				break
			}
			text := b.String()
			first, _ := utf8.DecodeRuneInString(text)
			gap := ""
			if start >= lastEnd {
				gap = s[lastEnd:start]
			}
			toks = append(toks, token{
				Text:          text,
				Lower:         strings.ToLower(text),
				Start:         start,
				End:           j,
				Gap:           gap,
				Cap:           unicode.IsUpper(first),
				Alpha:         unicode.IsLetter(first),
				SentenceStart: sentenceStart,
			})
			sentenceStart = false
			lastEnd = j
			i = j
			continue
		}
		if r == '.' || r == '!' || r == '?' || r == '\n' || r == '\r' || r == '…' {
			sentenceStart = true
		}
		i += size
	}
	return toks
}

func gapBad(g string) bool {
	if len(g) > 8 {
		return true
	}
	return strings.ContainsAny(g, ".!?;:\n\r,")
}

func trimConnectors(run []token) []token {
	for len(run) > 0 && isConnector(run[0].Lower) {
		run = run[1:]
	}
	for len(run) > 0 && isConnector(run[len(run)-1].Lower) {
		run = run[:len(run)-1]
	}
	return run
}

func joinTokens(run []token, lower bool) string {
	parts := make([]string, 0, len(run))
	for _, t := range run {
		if lower {
			parts = append(parts, t.Lower)
		} else {
			parts = append(parts, t.Text)
		}
	}
	return strings.Join(parts, " ")
}

// CandidateTerms extracts ranked candidate terms from one transcript.
// df is the per-folder document frequency of lower-cased single words; nDocs
// is the number of packs in that folder. A term frequent here and rare
// elsewhere ranks above one common everywhere.
func CandidateTerms(sourceText string, df map[string]int, nDocs int) (capTerms, lowerTerms []Candidate) {
	toks := tokenize(sourceText)

	seenMid := map[string]bool{}
	for _, t := range toks {
		if t.Cap && !t.SentenceStart && t.Alpha {
			seenMid[t.Lower] = true
		}
	}
	effCap := func(t token) bool {
		return t.Cap && t.Alpha && (!t.SentenceStart || seenMid[t.Lower])
	}

	capCounts := map[string]int{}
	capDisplay := map[string]string{}
	addCap := func(term string, n int) {
		key := strings.ToLower(strings.TrimSpace(term))
		if key == "" {
			return
		}
		if _, ok := capCounts[key]; !ok {
			capDisplay[key] = term
		}
		capCounts[key] += n
	}

	for i := 0; i < len(toks); {
		if !effCap(toks[i]) {
			i++
			continue
		}
		var run []token
		j := i
		for j < len(toks) {
			if len(run) > 0 && gapBad(toks[j].Gap) {
				break
			}
			if effCap(toks[j]) {
				run = append(run, toks[j])
				j++
				continue
			}
			if isConnector(toks[j].Lower) && j+1 < len(toks) && effCap(toks[j+1]) && !gapBad(toks[j+1].Gap) {
				run = append(run, toks[j])
				j++
				continue
			}
			break
		}
		full := run
		run = trimConnectors(run)
		if len(run) > 3 {
			run = trimConnectors(run[:3])
		}
		if len(run) == 1 {
			addCap(run[0].Text, 1)
		} else if len(run) > 1 {
			addCap(joinTokens(run, false), 1)
		}
		for _, t := range full {
			if effCap(t) {
				addCap(t.Text, 1)
			}
		}
		i = j
	}

	isContent := func(t token) bool {
		if !t.Alpha || stopWords[t.Lower] {
			return false
		}
		return utf8.RuneCountInString(t.Lower) >= 2
	}
	lowerCounts := map[string]int{}
	lowerDisplay := map[string]string{}
	addLower := func(term string) {
		term = strings.ToLower(strings.TrimSpace(term))
		if term == "" {
			return
		}
		if _, ok := capCounts[term]; ok {
			return
		}
		if _, ok := lowerCounts[term]; !ok {
			lowerDisplay[term] = term
		}
		lowerCounts[term]++
	}

	for i := 0; i < len(toks); {
		if !isContent(toks[i]) {
			i++
			continue
		}
		var run []token
		j := i
		for j < len(toks) {
			if len(run) > 0 && gapBad(toks[j].Gap) {
				break
			}
			if isContent(toks[j]) {
				run = append(run, toks[j])
				j++
				continue
			}
			if isConnector(toks[j].Lower) && j+1 < len(toks) && isContent(toks[j+1]) && !gapBad(toks[j+1].Gap) {
				run = append(run, toks[j])
				j++
				continue
			}
			break
		}
		full := run
		run = trimConnectors(run)
		if len(run) > 3 {
			run = trimConnectors(run[:3])
		}
		if len(run) > 1 {
			addLower(joinTokens(run, true))
		}
		for _, t := range full {
			if isContent(t) {
				addLower(t.Lower)
			}
		}
		i = j
	}

	scoreList := func(counts map[string]int, display map[string]string, isCap bool, limit int) []Candidate {
		out := make([]Candidate, 0, len(counts))
		for key, count := range counts {
			term := display[key]
			if term == "" {
				term = key
			}
			words := strings.Fields(strings.ToLower(term))
			dfTerm := 0
			for _, w := range words {
				if isConnector(w) {
					continue
				}
				if d := df[w]; d > dfTerm {
					dfTerm = d
				}
			}
			spec := 1.0
			if nDocs > 1 {
				spec = math.Log((float64(nDocs) + 1) / (float64(dfTerm) + 1))
				if spec < 0 {
					spec = 0
				}
			}
			weight := 1.0 + 0.5*float64(len(words)-1)
			score := float64(count) * weight * spec
			if spec == 0 {
				score = float64(count) * weight * 0.001
			}
			out = append(out, Candidate{Term: term, Count: count, DF: dfTerm, Score: score, Cap: isCap})
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Score != out[j].Score {
				return out[i].Score > out[j].Score
			}
			if out[i].Count != out[j].Count {
				return out[i].Count > out[j].Count
			}
			return out[i].Term < out[j].Term
		})
		if len(out) > limit {
			out = out[:limit]
		}
		return out
	}

	return scoreList(capCounts, capDisplay, true, 35), scoreList(lowerCounts, lowerDisplay, false, 25)
}

// DocumentFrequency returns, for each lower-cased word, the number of
// documents in which it occurs.
func DocumentFrequency(texts []string) map[string]int {
	df := map[string]int{}
	for _, text := range texts {
		seen := map[string]bool{}
		for _, t := range tokenize(text) {
			if !strings.ContainsFunc(t.Lower, unicode.IsLetter) {
				continue
			}
			if seen[t.Lower] {
				continue
			}
			seen[t.Lower] = true
			df[t.Lower]++
		}
	}
	return df
}

// WordSet is the lower-cased token set of a text, used for grounding.
func WordSet(text string) map[string]bool {
	out := map[string]bool{}
	for _, t := range tokenize(text) {
		out[t.Lower] = true
	}
	return out
}

// SourceText joins transcript segments, skipping segments whose midpoint falls
// inside a detected loop/music span. It is the same idea as the summariser's
// cleaned source text.
func SourceText(p *pack.Pack) string {
	if p == nil {
		return ""
	}
	var spans []pack.LoopSpan
	if p.Loop != nil {
		spans = p.Loop.Spans
	}
	var b strings.Builder
	for _, seg := range p.Transcript.Segments {
		if len(spans) > 0 {
			mid := (seg.Start + seg.End) / 2
			skip := false
			for _, s := range spans {
				if s.End > s.Start && mid >= s.Start && mid <= s.End {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(seg.Text)
	}
	if b.Len() == 0 {
		return p.Transcript.Text
	}
	return b.String()
}
