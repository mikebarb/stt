package tags

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mikebarb/stt/internal/pack"
)

type Client struct {
	Endpoint string
	Model    string
	HTTP     *http.Client
	Debug    bool
}

func NewClient(endpoint, model string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	return &Client{
		Endpoint: strings.TrimRight(endpoint, "/"),
		Model:    model,
		HTTP:     &http.Client{Timeout: timeout},
	}
}

func IsLoopback(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	Seed        int           `json:"seed"`
	MaxTokens   int           `json:"max_tokens"`
	Stream      bool          `json:"stream"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
}

func (c *Client) Chat(ctx context.Context, system, user string) (string, error) {
	body, err := json.Marshal(chatRequest{
		Model: c.Model,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Temperature: 0,
		Seed:        42,
		MaxTokens:   1000,
		Stream:      false,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 300 {
		s := strings.TrimSpace(string(data))
		if len(s) > 300 {
			s = s[:300]
		}
		return "", fmt.Errorf("server %s: %s", resp.Status, s)
	}
	var cr chatResponse
	if err := json.Unmarshal(data, &cr); err != nil {
		return "", fmt.Errorf("decode response: %w", err)
	}
	if len(cr.Choices) == 0 {
		return "", fmt.Errorf("empty response")
	}

	content := cr.Choices[0].Message.Content
	if c.Debug {
		fmt.Fprintf(os.Stderr, "debug reply: %s\n", clip(content, 2000))
	}
	return content, nil
}

type RawGenre struct {
	Code        string  `json:"code"`
	Confidence  float64 `json:"confidence"`
	Alternative string  `json:"alternative"`
	Reason      string  `json:"reason"`
}

type RawReply struct {
	Topics    []string  `json:"topics"`
	People    []string  `json:"people"`
	Works     []string  `json:"works"`
	Scripture []string  `json:"scripture"`
	Genre     *RawGenre `json:"genre"`
}

// clip collapses whitespace and cuts long strings for log messages.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// decodeFirstObject decodes the first JSON object in raw and ignores whatever
// follows it. Models often add a trailing brace, a note, or a second copy.
func decodeFirstObject(raw string) (map[string]json.RawMessage, error) {
	first := strings.IndexByte(raw, '{')
	if first < 0 {
		return nil, fmt.Errorf("no JSON object in reply")
	}
	dec := json.NewDecoder(strings.NewReader(raw[first:]))
	var m map[string]json.RawMessage
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("reply is not a JSON object: %w", err)
	}
	return m, nil
}

// parseTruncatedObject salvages a JSON object whose generation was cut at
// max_tokens: it tries each position where a top-level value ended and closes
// the object there. Text after the object is ignored.
func parseTruncatedObject(raw string) (map[string]json.RawMessage, error) {
	first := strings.IndexByte(raw, '{')
	if first < 0 {
		return nil, fmt.Errorf("no JSON object in reply")
	}
	s := raw[first:]

	var cuts []int // positions just after a completed top-level value
	depth := 0
	inStr := false
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			if esc {
				esc = false
				continue
			}
			if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
				if depth == 1 {
					cuts = append(cuts, i+1)
				}
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
			if depth == 0 {
				var m map[string]json.RawMessage
				if err := json.Unmarshal([]byte(s[:i+1]), &m); err == nil {
					return m, nil
				}
				break
			}
			if depth == 1 {
				cuts = append(cuts, i+1)
			}
		}
	}

	for i := len(cuts) - 1; i >= 0; i-- {
		cand := strings.TrimRight(s[:cuts[i]], " \t\r\n,") + "}"
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(cand), &m); err == nil {
			return m, nil
		}
	}
	return nil, fmt.Errorf("cannot salvage truncated reply")
}

func ParseReply(raw string) (*RawReply, error) {
	m, err := decodeFirstObject(raw)
	if err != nil {
		m2, err2 := parseTruncatedObject(raw)
		if err2 != nil {
			return nil, err // the original error names the real cause
		}
		m = m2
	}
	for _, k := range []string{"topics", "people", "works", "scripture", "genre"} {
		if _, ok := m[k]; !ok {
			return nil, fmt.Errorf("reply missing key %q", k)
		}
	}
	obj, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var rr RawReply
	if err := json.Unmarshal(obj, &rr); err != nil {
		return nil, fmt.Errorf("reply fields: %w", err)
	}
	if rr.Genre == nil {
		return nil, fmt.Errorf("genre must be an object")
	}
	return &rr, nil
}

type RawFamily struct {
	Family string `json:"family"`
	Reason string `json:"reason"`
}

// ParseFamily reads {"family":"07","reason":"..."}.
func ParseFamily(raw string) (string, error) {
	m, err := decodeFirstObject(raw)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	var rf RawFamily
	if err := json.Unmarshal(b, &rf); err != nil {
		return "", fmt.Errorf("family reply: %w", err)
	}
	code := strings.TrimSpace(rf.Family)
	if code == "" {
		return "", fmt.Errorf("no family in reply")
	}
	return code, nil
}

// SplitTitleSpeaker splits a cleaned filename title at the library convention
// "Title - Speaker". With no separator the whole string is the title.
func SplitTitleSpeaker(title string) (string, string) {
	i := strings.LastIndex(title, " - ")
	if i < 0 {
		return title, ""
	}
	t := strings.TrimSpace(title[:i])
	sp := strings.TrimSpace(title[i+3:])
	if t == "" || sp == "" {
		return title, ""
	}
	return t, sp
}

func cleanTerm(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, "\"'“”‘’()[]{}.,;:")
	return strings.TrimSpace(s)
}

func termGrounded(term string, words map[string]bool) bool {
	best := ""
	for _, tk := range tokenize(term) {
		if utf8.RuneCountInString(tk.Lower) > utf8.RuneCountInString(best) {
			best = tk.Lower
		}
	}
	if best == "" {
		return true
	}
	return words[best]
}

func validateReply(rr *RawReply, genres []Genre, sourceText string) *pack.TagInfo {
	idx := GenreIndex(genres)
	ti := &pack.TagInfo{}
	seen := map[string]bool{}

	add := func(dst *[]string, in []string, forceLower bool) {
		for _, raw := range in {
			t := cleanTerm(raw)
			if t == "" {
				continue
			}
			if forceLower {
				t = strings.ToLower(t)
			}
			k := strings.ToLower(t)
			if seen[k] {
				continue
			}
			seen[k] = true
			*dst = append(*dst, t)
		}
	}
	add(&ti.Topics, rr.Topics, true)
	add(&ti.People, rr.People, false)
	add(&ti.Works, rr.Works, false)
	add(&ti.Scripture, rr.Scripture, false)

	words := WordSet(sourceText)
	var ungrounded []string
	ground := func(list []string) {
		for _, t := range list {
			if !termGrounded(t, words) {
				ungrounded = append(ungrounded, t)
			}
		}
	}
	ground(ti.Topics)
	ground(ti.People)
	ground(ti.Works)
	ground(ti.Scripture)
	ti.Ungrounded = ungrounded

	if rr.Genre != nil {
		g := &pack.GenreTag{
			Code:        strings.TrimSpace(rr.Genre.Code),
			Confidence:  rr.Genre.Confidence,
			Alternative: strings.TrimSpace(rr.Genre.Alternative),
			Reason:      strings.TrimSpace(rr.Genre.Reason),
		}
		if g.Confidence < 0 {
			g.Confidence = 0
		}
		if g.Confidence > 1 {
			g.Confidence = 1
		}
		if _, ok := idx[g.Code]; !ok {
			g.Confidence = 0
		}
		if g.Alternative == g.Code {
			g.Alternative = ""
		}
		if _, ok := idx[g.Alternative]; !ok {
			g.Alternative = ""
		}
		ti.Genre = g
	}
	return ti
}

func stripTrailingIndex(s string) string {
	parts := strings.Split(s, "___")
	if len(parts) < 2 {
		return s
	}
	last := parts[len(parts)-1]
	if last == "" {
		return s
	}
	for _, r := range last {
		if r < '0' || r > '9' {
			return s
		}
	}
	return strings.Join(parts[:len(parts)-1], "___")
}

// CleanTitle turns the library filename into a readable title for the prompt.
func CleanTitle(file string) string {
	base := file
	if i := strings.LastIndexAny(base, `\/`); i >= 0 {
		base = base[i+1:]
	}
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		ext := strings.ToLower(base[i:])
		if ext == ".mp3" || ext == ".wav" || ext == ".m4a" {
			base = base[:i]
		}
	}
	base = stripTrailingIndex(base)
	base = strings.ReplaceAll(base, "__", "'")
	base = strings.ReplaceAll(base, "^", "?")
	base = strings.ReplaceAll(base, "_", " ")
	return strings.Join(strings.Fields(base), " ")
}

// TagPack tags one pack in two calls: first the catalogue section (one of
// eleven), then the code within that section (at most fourteen). One call over
// all seventy codes was unreliable on a 3B model: arts lectures were never
// given an arts code, and every reply came back at confidence 0.95.
func TagPack(ctx context.Context, client *Client, p *pack.Pack, genres []Genre, df map[string]int, nDocs int) (*pack.TagInfo, error) {
	if p == nil || p.Summary == nil || strings.TrimSpace(p.Summary.Abstract) == "" {
		return nil, fmt.Errorf("no abstract")
	}
	source := SourceText(p)
	title, speaker := SplitTitleSpeaker(CleanTitle(p.Source.File))
	capTerms, lowerTerms := CandidateTerms(source, df, nDocs)

	fams := Families(genres)
	famIdx := FamilyIndex(fams)

	// Stage one: the section. A title naming a Bible book or an art form
	// decides it mechanically; otherwise ask the model.
	famSys := familySystemPrompt(fams)
	famUsr := familyUserPrompt(title, speaker, p.Summary.Abstract)

	var (
		fam    Family
		famErr error
	)
	hintFam, hintCode := TitleCodeHint(title)
	if hintFam != "" {
		if f, ok := famIdx[hintFam]; ok {
			fam = f
		}
	}
	if fam.Code == "" {
		for attempt := 0; attempt < 3; attempt++ {
			u := famUsr
			if attempt > 0 {
				u += "\nYour previous reply was not accepted. Reply with one JSON object only; " +
					"\"family\" must be one of the two-digit section codes listed.\n"
			}
			raw, err := client.Chat(ctx, famSys, u)
			if err != nil {
				famErr = err
				continue
			}
			code, err := ParseFamily(raw)
			if err != nil {
				famErr = fmt.Errorf("%w (reply: %s)", err, clip(raw, 200))
				continue
			}
			f, ok := famIdx[code]
			if !ok {
				famErr = fmt.Errorf("unknown section %q (reply: %s)", code, clip(raw, 200))
				continue
			}
			fam = f
			break
		}
		if fam.Code == "" {
			if famErr == nil {
				famErr = fmt.Errorf("no reply")
			}
			return nil, fmt.Errorf("section step failed: %w", famErr)
		}
	}

	// Stage two: the code inside that section.
	idx := GenreIndex(fam.Genres)
	sys := subSystemPrompt(fam)
	usr := userPrompt(title, speaker, p.Summary.Abstract, capTerms, lowerTerms)

	var (
		best    *pack.TagInfo
		lastErr error
	)
	for attempt := 0; attempt < 3; attempt++ {
		u := usr
		if attempt > 0 {
			u += "\nYour previous reply was not accepted. Reply with one JSON object only; " +
				"\"genre\".\"code\" must be exactly one code from the list, for example \"07d\".\n"
		}
		raw, err := client.Chat(ctx, sys, u)
		if err != nil {
			lastErr = err
			continue
		}
		rr, err := ParseReply(raw)
		if err != nil {
			lastErr = fmt.Errorf("%w (reply: %s)", err, clip(raw, 200))
			continue
		}
		cand := validateReply(rr, fam.Genres, source)
		PostProcess(cand, speaker, source)
		if best == nil {
			best = cand
		}
		code := ""
		if cand.Genre != nil {
			code = cand.Genre.Code
		}
		if _, ok := idx[code]; ok && code != "" {
			best = cand
			break
		}
		lastErr = fmt.Errorf("no code from section %s in reply (code %q; reply: %s)", fam.Code, code, clip(raw, 200))
	}
	if best == nil {
		if lastErr == nil {
			lastErr = fmt.Errorf("no reply")
		}
		return nil, fmt.Errorf("tagging failed: %w", lastErr)
	}
	if hintCode != "" && best.Genre != nil {
		best.Genre.Code = hintCode
		best.Genre.Confidence = 1.0
		best.Genre.Alternative = ""
		best.Genre.Reason = "code from the title: the title names the form (" + hintCode + ")"
		best.Genre.Source = "title"
	}
	best.Model = client.Model
	best.PromptVersion = PromptVersion
	best.SourceTextSHA256 = p.Transcript.TextSHA256
	return best, nil
}

// Ping checks the server is up before a long run begins.
func Ping(ctx context.Context, endpoint string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(endpoint, "/")+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("health: %s", resp.Status)
	}
	return nil
}
