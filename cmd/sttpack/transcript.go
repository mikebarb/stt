package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mikebarb/stt/internal/corrections"
	"github.com/mikebarb/stt/internal/pack"
)

// cmdApplyCorrections runs a corrections.txt rule file against an existing
// pack's transcript segments. Packs with zero matches are left untouched so
// updated_utc does not advance unnecessarily.
func cmdApplyCorrections(path string, flags map[string]string) error {
	rulesPath := flags["rules"]
	if rulesPath == "" {
		rulesPath = defaultCorrectionsPath()
	}

	corr, err := corrections.Load(rulesPath, true)
	if err != nil {
		return err
	}

	p, err := pack.Load(path)
	if err != nil {
		return err
	}

	if p.IsReviewed() {
		fmt.Println("note: this abstract is marked reviewed - " +
			"summarise.exe will leave it alone, so edit it yourself with fix-abstract")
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

func defaultCorrectionsPath() string {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "corrections.txt")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "corrections.txt"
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
	if find == replace {
		return fmt.Errorf("--find and --replace are identical; nothing would change")
	}
	_, autoYes := flags["yes"]
	_, caseSens := flags["case-sensitive"]
	_, substring := flags["substring"]
	_, dryRun := flags["dry-run"]

	pattern := regexp.QuoteMeta(find)
	if !substring {
		// Anchor on bytes, not runes: Go's \b is ASCII-only, so appending \b
		// after a multi-byte rune such as "é" produces a pattern that can
		// never match.
		if corrections.IsASCIIWordByte(find[0]) {
			pattern = `\b` + pattern
		}
		if corrections.IsASCIIWordByte(find[len(find)-1]) {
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

	if p.IsReviewed() {
		fmt.Println("note: this abstract is marked reviewed - " +
			"summarise.exe will leave it alone, so edit it yourself with fix-abstract")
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

	if dryRun {
		for _, c := range cands {
			fmt.Printf("  seg %d (%s)\n   BEFORE: %s\n   AFTER:  %s\n",
				c.idx, fmtMMSS(p.Transcript.Segments[c.idx].Start), c.before, c.after)
		}
		fmt.Println("dry run: no changes written")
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

// cmdMarkReviewed signs off an abstract that is already correct, re-syncing the
// recorded transcript hash so the pack reads as fresh.
//
// This exists because fix-abstract only writes when the text changes: an
// abstract that needs no edit could not otherwise be marked reviewed, which
// left it permanently stale and permanently unprotected from regeneration.
func cmdMarkReviewed(path string) error {
	p, err := pack.Load(path)
	if err != nil {
		return err
	}
	if p.Summary == nil || p.Summary.Abstract == "" {
		return fmt.Errorf("%s: no abstract to mark reviewed", filepath.Base(path))
	}

	if p.Summary.Reviewed && p.Summary.SourceTextSHA256 == p.Transcript.TextSHA256 {
		fmt.Printf("already reviewed and fresh: %s\n", filepath.Base(path))
		return nil
	}

	p.Summary.Reviewed = true
	p.Summary.SourceTextSHA256 = p.Transcript.TextSHA256

	if err := pack.WriteAtomic(path, p); err != nil {
		return err
	}

	fmt.Printf("reviewed: %s  words=%d  updated_utc=%s\n",
		filepath.Base(path),
		len(strings.Fields(p.Summary.Abstract)),
		p.UpdatedUTC)
	return nil
}
