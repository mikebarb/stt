package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mikebarb/stt/internal/corrections"
	"github.com/mikebarb/stt/internal/pack"
)

// cmdApplyCorrections runs a corrections.txt rule file against an existing
// pack's transcript segments. Packs with zero matches are left untouched so
// updated_utc does not advance unnecessarily.
func cmdApplyCorrections(path string, flags map[string]string) error {
	rulesPath := flags["rules"]
	if rulesPath == "" {
		rulesPath = filepath.Join("dist", "corrections.txt")
	}

	corr, err := corrections.Load(rulesPath, true)
	if err != nil {
		return err
	}

	p, err := pack.Load(path)
	if err != nil {
		return err
	}

	n, applied := corr.ApplyToPackSegments(p.Transcript.Segments)
	if n == 0 {
		fmt.Printf("ok (0 hits)  %s\n", filepath.Base(path))
		return nil
	}

	if err := p.RefreshTranscript(applied, corr.File(), corr.SHA256()); err != nil {
		return err
	}
	if err := pack.WriteAtomic(path, p); err != nil {
		return err
	}

	stale := ""
	if p.IsSummaryStale() {
		stale = "  [summary now stale]"
	}
	fmt.Printf("FIXED (%d)    %s  updated_utc=%s%s\n",
		n, filepath.Base(path), p.UpdatedUTC, stale)
	for _, a := range applied {
		fmt.Printf("  seg %4d: %q => %q  (%s)\n", a.Segment, a.From, a.To, a.Rule)
	}
	return nil
}

// cmdFixTranscript interactively replaces occurrences of --find with --replace
// inside a single pack's transcript segments. Pass --yes to apply all matches
// without prompting, or --case-sensitive for exact case matching.
func cmdFixTranscript(path string, flags map[string]string) error {
	find := flags["find"]
	if find == "" {
		return fmt.Errorf("--find TEXT is required")
	}
	replace, hasReplace := flags["replace"]
	if !hasReplace {
		return fmt.Errorf("--replace TEXT is required")
	}
	_, autoYes := flags["yes"]
	_, caseSens := flags["case-sensitive"]
	_, substring := flags["substring"]

	pattern := regexp.QuoteMeta(find)
	if !substring {
		first, _ := utf8.DecodeRuneInString(find)
		last, _ := utf8.DecodeLastRuneInString(find)
		if isWordRune(first) {
			pattern = `\b` + pattern
		}
		if isWordRune(last) {
			pattern = pattern + `\b`
		}
	}
	if !caseSens {
		pattern = "(?i)" + pattern
	}

	re, err := regexp.Compile(pattern)
	if err != nil {
		return err
	}

	p, err := pack.Load(path)
	if err != nil {
		return err
	}

	type candidate struct {
		idx     int
		before  string
		after   string
		matches []string
	}
	var cands []candidate
	for i, seg := range p.Transcript.Segments {
		matches := re.FindAllString(seg.Text, -1)
		if len(matches) == 0 {
			continue
		}
		after := re.ReplaceAllLiteralString(seg.Text, replace)
		if after == seg.Text {
			continue
		}
		cands = append(cands, candidate{
			idx:     i,
			before:  seg.Text,
			after:   after,
			matches: matches,
		})
	}

	if len(cands) == 0 {
		fmt.Printf("no matches for %q in %s\n", find, filepath.Base(path))
		return nil
	}

	fmt.Printf("%s: %d matching segment(s)\n", filepath.Base(path), len(cands))
	reader := bufio.NewReader(os.Stdin)
	ruleLabel := fmt.Sprintf("manual: %s => %s", find, replace)

	var applied []pack.CorrectionApplied
	applyAll := autoYes

	for n, c := range cands {
		seg := &p.Transcript.Segments[c.idx]
		fmt.Printf("\n[%d/%d] seg %d (%s)\n  BEFORE: %s\n  AFTER:  %s\n",
			n+1, len(cands), c.idx, fmtMMSS(seg.Start), c.before, c.after)

		accept := applyAll
		if !applyAll {
			fmt.Print("Apply? [y]es / [n]o / [a]ll / [q]uit (default n): ")
			line, _ := reader.ReadString('\n')
			ans := strings.ToLower(strings.TrimSpace(line))
			switch ans {
			case "y", "yes":
				accept = true
			case "a", "all":
				accept = true
				applyAll = true
			case "q", "quit":
				fmt.Println("stopped; saving any earlier accepted changes")
				goto finish
			}
		}

		if accept {
			seg.Text = c.after
			for _, m := range c.matches {
				applied = append(applied, pack.CorrectionApplied{
					Segment: c.idx,
					From:    m,
					To:      replace,
					Rule:    ruleLabel,
				})
			}
		}
	}

finish:
	if len(applied) == 0 {
		fmt.Println("no changes; pack unchanged")
		return nil
	}

	if err := p.RefreshTranscript(applied, "", ""); err != nil {
		return err
	}
	if err := pack.WriteAtomic(path, p); err != nil {
		return err
	}

	stale := ""
	if p.IsSummaryStale() {
		stale = "  [summary now stale - run summarise.exe or sttpack fix-abstract]"
	}
	fmt.Printf("transcript updated (%d replacement(s), updated_utc=%s)%s\n",
		len(applied), p.UpdatedUTC, stale)
	return nil
}

func fmtMMSS(seconds float64) string {
	t := int(seconds)
	h := t / 3600
	m := (t % 3600) / 60
	s := t % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}
