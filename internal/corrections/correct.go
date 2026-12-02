// Package corrections implements the phrase- and regex-based transcript
// correction engine shared by transcriber and sttpack.
package corrections

import (
    "bufio"
    "bytes"
    "crypto/sha256"
    "encoding/hex"
    "fmt"
    "io"
    "os"
    "regexp"
    "sort"
    "strings"
    "unicode"

    "github.com/mikebarb/stt/internal/pack"
)

type rule struct {
    from  string
    to    string
    re    *regexp.Regexp
    regex bool
    hits  int
}

// Corrector holds a parsed corrections rule file and per-file hit counts.
type Corrector struct {
    file   string
    sha256 string
    rules  []rule
}

// Load reads a corrections file. When required is false, a missing file
// returns an empty Corrector without error.
func Load(path string, required bool) (*Corrector, error) {
    raw, err := os.ReadFile(path)
    if err != nil {
        if os.IsNotExist(err) && !required {
            return &Corrector{}, nil
        }
        return nil, fmt.Errorf("corrections: %w", err)
    }

    sum := sha256.Sum256(raw)
    c := &Corrector{
        file:   path,
        sha256: hex.EncodeToString(sum[:]),
    }

    // Strip UTF-8 BOM if present.
    raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})

    sc := bufio.NewScanner(bytes.NewReader(raw))
    sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)

    lineNo := 0
    for sc.Scan() {
        lineNo++
        line := strings.TrimSpace(sc.Text())
        if line == "" || strings.HasPrefix(line, "#") {
            continue
        }

        idx := strings.Index(line, "=>")
        if idx < 0 {
            return nil, fmt.Errorf("%s:%d: missing '=>'", path, lineNo)
        }
        left := strings.TrimSpace(line[:idx])
        right := strings.TrimSpace(line[idx+2:])
        if left == "" {
            return nil, fmt.Errorf("%s:%d: empty pattern", path, lineNo)
        }

        r := rule{from: left, to: right}
        if pat, ok := strings.CutPrefix(left, "regex:"); ok {
            pat = strings.TrimSpace(pat)
            re, err := regexp.Compile("(?i)" + pat)
            if err != nil {
                return nil, fmt.Errorf("%s:%d: %w", path, lineNo, err)
            }
            r.re = re
            r.regex = true
            r.from = pat
        } else {
            re, err := regexp.Compile(`(?i)\b` + regexp.QuoteMeta(left) + `\b`)
            if err != nil {
                return nil, fmt.Errorf("%s:%d: %w", path, lineNo, err)
            }
            r.re = re
        }
        c.rules = append(c.rules, r)
    }
    if err := sc.Err(); err != nil {
        return nil, fmt.Errorf("corrections: %w", err)
    }
    return c, nil
}

func (c *Corrector) File() string {
    if c == nil {
        return ""
    }
    return c.file
}

func (c *Corrector) SHA256() string {
    if c == nil {
        return ""
    }
    return c.sha256
}

func (c *Corrector) RuleCount() int {
    if c == nil {
        return 0
    }
    return len(c.rules)
}

// Apply corrects a single string in rule order.
func (c *Corrector) Apply(s string) string {
    if c == nil || s == "" || len(c.rules) == 0 {
        return s
    }
    for i := range c.rules {
        r := &c.rules[i]
        if r.regex {
            matches := r.re.FindAllString(s, -1)
            if len(matches) == 0 {
                continue
            }
            r.hits += len(matches)
            s = r.re.ReplaceAllString(s, r.to)
            continue
        }
        s = r.re.ReplaceAllStringFunc(s, func(m string) string {
            r.hits++
            return adaptCase(m, r.to)
        })
    }
    return s
}

// ApplyToIndexed applies all rules across an indexed sequence of segment texts
// and returns the replacement count and audit records for this call.
func (c *Corrector) ApplyToIndexed(n int, get func(int) string, set func(int, string)) (int, []pack.CorrectionApplied) {
    if c == nil || len(c.rules) == 0 {
        return 0, nil
    }

    var applied []pack.CorrectionApplied
    for i := 0; i < n; i++ {
        s := get(i)
        if s == "" {
            continue
        }

        changed := false
        for ri := range c.rules {
            r := &c.rules[ri]
            label := r.from + " => " + r.to

            if r.regex {
                idxs := r.re.FindAllStringSubmatchIndex(s, -1)
                if len(idxs) == 0 {
                    continue
                }
                for _, ix := range idxs {
                    applied = append(applied, pack.CorrectionApplied{
                        Segment: i,
                        From:    s[ix[0]:ix[1]],
                        To:      string(r.re.ExpandString(nil, r.to, s, ix)),
                        Rule:    label,
                    })
                }
                r.hits += len(idxs)
                s = r.re.ReplaceAllString(s, r.to)
                changed = true
                continue
            }

            matches := r.re.FindAllString(s, -1)
            if len(matches) == 0 {
                continue
            }
            for _, m := range matches {
                applied = append(applied, pack.CorrectionApplied{
                    Segment: i,
                    From:    m,
                    To:      adaptCase(m, r.to),
                    Rule:    label,
                })
            }
            r.hits += len(matches)
            s = r.re.ReplaceAllStringFunc(s, func(m string) string {
                return adaptCase(m, r.to)
            })
            changed = true
        }

        if changed {
            set(i, s)
        }
    }
    return len(applied), applied
}

// ApplyToPackSegments applies all rules to a pack's segments in place.
func (c *Corrector) ApplyToPackSegments(segs []pack.Segment) (int, []pack.CorrectionApplied) {
    return c.ApplyToIndexed(
        len(segs),
        func(i int) string { return segs[i].Text },
        func(i int, s string) { segs[i].Text = s },
    )
}

// Reset clears per-file hit counts.
func (c *Corrector) Reset() {
    if c == nil {
        return
    }
    for i := range c.rules {
        c.rules[i].hits = 0
    }
}

// Report writes rules that fired, most frequent first.
func (c *Corrector) Report(w io.Writer, modelUsed, sourceFile string) {
    if c == nil {
        return
    }
    type hit struct {
        from, to string
        n        int
    }
    var hits []hit
    total := 0
    for _, r := range c.rules {
        if r.hits > 0 {
            hits = append(hits, hit{r.from, r.to, r.hits})
            total += r.hits
        }
    }
    if len(hits) == 0 {
        return
    }
    sort.Slice(hits, func(i, j int) bool {
        if hits[i].n != hits[j].n {
            return hits[i].n > hits[j].n
        }
        return hits[i].from < hits[j].from
    })
    fmt.Fprintf(w, "# corrections %s  model %s  total %d\n", sourceFile, modelUsed, total)
    for _, h := range hits {
        fmt.Fprintf(w, "%s => %s  (%d)\n", h.from, h.to, h.n)
    }
}

func adaptCase(original, replacement string) string {
    if replacement == "" {
        return ""
    }
    if isAllUpper(original) {
        return strings.ToUpper(replacement)
    }
    orig := []rune(original)
    rep := []rune(replacement)
    if len(orig) > 0 && unicode.IsUpper(orig[0]) {
        rep[0] = unicode.ToUpper(rep[0])
    }
    return string(rep)
}

func isAllUpper(s string) bool {
    hasLetter := false
    for _, r := range s {
        if unicode.IsLetter(r) {
            hasLetter = true
            if !unicode.IsUpper(r) {
                return false
            }
        }
    }
    return hasLetter
}