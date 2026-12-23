package main

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/mikebarb/stt/internal/pack"
)

type compareRow struct {
	stem      string
	incPath   string
	candPath  string
	inc       *pack.Pack
	cand      *pack.Pack
	verdict   string // "promote?", "no gain", "identical", "pending", "no incumbent"
	densDelta float64
	notes     string
}

// cmdCompare pairs incumbent packs in --dir against candidate packs in --against.
// Without --stem, prints an advisory comparison table.
// With --stem, opens VLC (on the candidate MP3) and a read-only side-by-side
// gVim diff (incumbent left, candidate right) using [mm:ss] timestamp prefixes.
func cmdCompare(flags map[string]string) error {
	incDir := flags["dir"]
	candDir := flags["against"]
	if incDir == "" || candDir == "" {
		return fmt.Errorf("--dir DIR and --against DIR are required")
	}
	if stem := strings.TrimSpace(flags["stem"]); stem != "" {
		return cmdCompareStem(incDir, candDir, stem, flags)
	}
	return cmdCompareReport(incDir, candDir)
}

func cmdCompareReport(incDir, candDir string) error {
	rows, err := buildCompareRows(incDir, candDir)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		fmt.Printf("no candidate packs or MP3s found in %s\n", candDir)
		return nil
	}

	tw := tabwriter.NewWriter(os.Stdout, 2, 8, 2, ' ', 0)
	fmt.Fprintln(tw, "stem\tdensity\tconf\twords\tspans\tverdict\tnotes")
	for _, r := range rows {
		label := shortenStem(r.stem, 60)
		if r.inc == nil || r.cand == nil {
			fmt.Fprintf(tw, "%s\t-\t-\t-\t-\t%s\t%s\n", label, r.verdict, r.notes)
			continue
		}
		fmt.Fprintf(tw, "%s\t%.3f -> %.3f\t%.3f -> %.3f\t%d -> %d\t%d -> %d\t%s\t%s\n",
			label,
			packDensity(r.inc), packDensity(r.cand),
			r.inc.Statistics.MeanTokenConfidence, r.cand.Statistics.MeanTokenConfidence,
			r.inc.Statistics.Words, r.cand.Statistics.Words,
			packSpanCount(r.inc), packSpanCount(r.cand),
			r.verdict, r.notes,
		)
	}
	tw.Flush()

	promotes, pending := 0, 0
	for _, r := range rows {
		switch r.verdict {
		case "promote?":
			promotes++
		case "pending":
			pending++
		}
	}
	fmt.Printf("\ncompare: %d candidate(s) (%d promote?, %d pending) - verdicts are advisory; promotion is manual\n",
		len(rows), promotes, pending)
	return nil
}

// shortenStem cuts the tail so the identifying start of a title survives.
// Rune-safe: stems can contain non-ASCII (Sölle, Cézanne).
func shortenStem(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-3]) + "..."
}

func buildCompareRows(incDir, candDir string) ([]compareRow, error) {
	incPacks, err := scanPacksByStem(incDir)
	if err != nil {
		return nil, fmt.Errorf("incumbent dir %s: %w", incDir, err)
	}
	candEntries, err := os.ReadDir(candDir)
	if err != nil {
		return nil, fmt.Errorf("candidate dir %s: %w", candDir, err)
	}

	candPacks := map[string]string{}
	candMP3s := map[string]bool{}
	seen := map[string]bool{}
	var stems []string
	addStem := func(s string) {
		if !seen[s] {
			seen[s] = true
			stems = append(stems, s)
		}
	}

	for _, e := range candEntries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		switch {
		case strings.HasSuffix(name, ".stt.json"):
			s := strings.TrimSuffix(name, ".stt.json")
			candPacks[s] = filepath.Join(candDir, name)
			addStem(s)
		case strings.HasSuffix(strings.ToLower(name), ".mp3"):
			s := strings.TrimSuffix(name, filepath.Ext(name))
			candMP3s[s] = true
			addStem(s)
		}
	}
	sort.Strings(stems)

	rows := make([]compareRow, 0, len(stems))
	for _, stem := range stems {
		r := compareRow{stem: stem}
		cPath, hasCand := candPacks[stem]
		iPath, hasInc := incPacks[stem]
		if !hasCand {
			if candMP3s[stem] {
				r.verdict = "pending"
				r.notes = "mp3 present, not yet transcribed"
				rows = append(rows, r)
			}
			continue
		}
		cand, err := pack.Load(cPath)
		if err != nil {
			return nil, fmt.Errorf("candidate %s: %w", stem, err)
		}
		r.candPath, r.cand = cPath, cand

		if !hasInc {
			r.verdict = "no incumbent"
			r.notes = "absent from " + incDir
			rows = append(rows, r)
			continue
		}
		inc, err := pack.Load(iPath)
		if err != nil {
			return nil, fmt.Errorf("incumbent %s: %w", stem, err)
		}
		r.incPath, r.inc = iPath, inc
		r.verdict = compareVerdict(inc, cand)
		r.densDelta = packDensity(inc) - packDensity(cand)
		r.notes = incumbentWarnings(inc)
		rows = append(rows, r)
	}

	rank := func(v string) int {
		switch v {
		case "promote?":
			return 0
		case "no gain":
			return 1
		case "identical":
			return 2
		case "pending":
			return 3
		default:
			return 4
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		ri, rj := rank(rows[i].verdict), rank(rows[j].verdict)
		if ri != rj {
			return ri < rj
		}
		if rows[i].densDelta != rows[j].densDelta {
			return rows[i].densDelta > rows[j].densDelta
		}
		return rows[i].stem < rows[j].stem
	})
	return rows, nil
}

func scanPacksByStem(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".stt.json") {
			stem := strings.TrimSuffix(e.Name(), ".stt.json")
			out[stem] = filepath.Join(dir, e.Name())
		}
	}
	return out, nil
}

func packDensity(p *pack.Pack) float64 {
	if p == nil {
		return 0
	}
	if p.Loop != nil {
		return p.Loop.Density
	}
	return p.Statistics.LoopDensity
}

func packSpanCount(p *pack.Pack) int {
	if p == nil || p.Loop == nil {
		return 0
	}
	return len(p.Loop.Spans)
}

// compareVerdict returns an advisory verdict comparing incumbent against candidate.
func compareVerdict(inc, cand *pack.Pack) string {
	id, cd := packDensity(inc), packDensity(cand)
	ic, cc := inc.Statistics.MeanTokenConfidence, cand.Statistics.MeanTokenConfidence
	iw, cw := inc.Statistics.Words, cand.Statistics.Words
	is, cs := packSpanCount(inc), packSpanCount(cand)

	if iw == cw && is == cs && math.Abs(id-cd) < 0.0005 && math.Abs(ic-cc) < 0.0005 {
		return "identical"
	}
	if cd < id-0.005 && cc >= ic-0.015 {
		return "promote?"
	}
	if cs < is && cd <= id+0.005 && cc >= ic-0.015 {
		return "promote?"
	}
	if math.Abs(cd-id) <= 0.005 && cc >= ic+0.02 {
		return "promote?"
	}
	return "no gain"
}

func incumbentWarnings(inc *pack.Pack) string {
	var w []string
	if inc.IsReviewed() {
		w = append(w, "incumbent reviewed")
	}
	if inc.Loop != nil {
		ni, ne := len(inc.Loop.Included), len(inc.Loop.ManualExcluded)
		if ni > 0 || ne > 0 {
			w = append(w, fmt.Sprintf("incumbent tuned (%d incl, %d excl)", ni, ne))
		}
	}
	return strings.Join(w, "; ")
}

// ---------------------------------------------------------------------------
// side-by-side read-only comparison (--stem)
// ---------------------------------------------------------------------------

func cmdCompareStem(incDir, candDir, query string, flags map[string]string) error {
	candPacks, err := scanPacksByStem(candDir)
	if err != nil {
		return err
	}
	stem, err := resolveStemQuery(candPacks, query)
	if err != nil {
		return err
	}
	incPacks, err := scanPacksByStem(incDir)
	if err != nil {
		return err
	}
	incPath, ok := incPacks[stem]
	if !ok {
		return fmt.Errorf("incumbent pack not found in %s for %q", incDir, stem)
	}
	candPath := candPacks[stem]

	inc, err := pack.Load(incPath)
	if err != nil {
		return err
	}
	cand, err := pack.Load(candPath)
	if err != nil {
		return err
	}

	verdict := compareVerdict(inc, cand)
	warn := incumbentWarnings(inc)
	printCompareSummary(stem, inc, cand, verdict, warn)

	padBefore, padAfter := 10, 20
	if v, err := strconv.Atoi(flags["pad-before"]); err == nil && v >= 0 {
		padBefore = v
	}
	if v, err := strconv.Atoi(flags["pad-after"]); err == nil && v >= 0 {
		padAfter = v
	}

	spanStart, spanEnd, hasSpan := unionSpanWindow(inc, cand)

	// Launch VLC on the candidate folder's MP3 (falling back to incumbent dir).
	if _, noAudio := flags["no-audio"]; !noAudio {
		mp3 := findCompareMP3(candDir, incDir, stem, cand.Source.File)
		if mp3 == "" {
			fmt.Println("audio  : MP3 not found in candidate or incumbent folder (skipping VLC)")
		} else {
			vStart, vStop := 0, 0
			if hasSpan {
				vStart = int(math.Max(0, spanStart-float64(padBefore)))
				vStop = int(spanEnd + float64(padAfter))
			}
			if err := launchVLC(mp3, vStart, vStop); err != nil {
				fmt.Fprintf(os.Stderr, "warning: could not launch VLC: %v\n", err)
			}
		}
	}

	incContent, incHeader := renderCompareFile("INCUMBENT", incPath, inc)
	candContent, _ := renderCompareFile("CANDIDATE", candPath, cand)

	incTmp, err := writeCompareTemp("sttpack-cmp-incumbent-*.txt", incContent)
	if err != nil {
		return err
	}
	defer os.Remove(incTmp)
	candTmp, err := writeCompareTemp("sttpack-cmp-candidate-*.txt", candContent)
	if err != nil {
		return err
	}
	defer os.Remove(candTmp)

	targetLine := incHeader + 1
	if hasSpan {
		for i, s := range inc.Transcript.Segments {
			if s.Start >= spanStart {
				targetLine = incHeader + i + 1
				break
			}
		}
	}

	editor := strings.TrimSpace(flags["editor"])
	if editor == "" {
		editor = defaultReviewEditor()
	}
	if err := openCompareDiff(editor, incTmp, candTmp, targetLine); err != nil {
		return err
	}

	fmt.Println()
	printCompareSummary(stem, inc, cand, verdict, warn)
	fmt.Println("compare is read-only; no files were modified.")
	fmt.Println("To promote candidate manually:")
	fmt.Printf("  Copy-Item -LiteralPath '%s' -Destination '%s' -Force\n", psQuote(candPath), psQuote(incPath))
	fmt.Printf("  .\\sttpack.exe verify '%s'\n", psQuote(incPath))
	fmt.Printf("  .\\sttpack.exe index --dir '%s'\n", psQuote(incDir))
	return nil
}

// psQuote escapes a path for a PowerShell single-quoted string.
func psQuote(s string) string { return strings.ReplaceAll(s, "'", "''") }

func resolveStemQuery(packs map[string]string, query string) (string, error) {
	q := strings.TrimSuffix(strings.TrimSpace(query), ".stt.json")
	if _, ok := packs[q]; ok {
		return q, nil
	}
	ql := strings.ToLower(q)
	var matches []string
	for stem := range packs {
		if strings.Contains(strings.ToLower(stem), ql) {
			matches = append(matches, stem)
		}
	}
	sort.Strings(matches)
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no candidate pack matching %q", query)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("ambiguous --stem %q matches %d candidates:\n  %s",
			query, len(matches), strings.Join(matches, "\n  "))
	}
}

func printCompareSummary(stem string, inc, cand *pack.Pack, verdict, warn string) {
	fmt.Printf("stem   : %s\n", stem)
	fmt.Printf("density: %.3f -> %.3f   conf: %.3f -> %.3f   words: %d -> %d   spans: %d -> %d   verdict: %s\n",
		packDensity(inc), packDensity(cand),
		inc.Statistics.MeanTokenConfidence, cand.Statistics.MeanTokenConfidence,
		inc.Statistics.Words, cand.Statistics.Words,
		packSpanCount(inc), packSpanCount(cand),
		verdict,
	)
	if warn != "" {
		fmt.Printf("warning: %s (promoting will discard incumbent abstract/tuning)\n", warn)
	}
}

func unionSpanWindow(inc, cand *pack.Pack) (start, end float64, ok bool) {
	for _, p := range []*pack.Pack{inc, cand} {
		if p == nil || p.Loop == nil {
			continue
		}
		for _, s := range p.Loop.Spans {
			if s.End <= s.Start {
				continue
			}
			if !ok {
				start, end, ok = s.Start, s.End, true
			} else {
				if s.Start < start {
					start = s.Start
				}
				if s.End > end {
					end = s.End
				}
			}
		}
	}
	return start, end, ok
}

func findCompareMP3(candDir, incDir, stem, sourceFile string) string {
	for _, dir := range []string{candDir, incDir} {
		if sourceFile != "" {
			if p := filepath.Join(dir, sourceFile); fileExists(p) {
				return p
			}
		}
		if p := filepath.Join(dir, stem+".mp3"); fileExists(p) {
			return p
		}
	}
	return ""
}

// renderCompareFile renders a read-only transcript with [mm:ss] timestamp
// prefixes (no segment indices) and the same -M/-L/-! exclusion markers used
// by review. Returns the rendered text and the number of header lines.
func renderCompareFile(role, packPath string, p *pack.Pack) (string, int) {
	header := []string{
		fmt.Sprintf("# %s (READ-ONLY): %s", role, filepath.Base(packPath)),
		fmt.Sprintf("# Model: %s   context: %v   density: %.3f   conf: %.3f   words: %d   spans: %d",
			p.Model.Name, p.Run.ConditionOnPreviousText, packDensity(p),
			p.Statistics.MeanTokenConfidence, p.Statistics.Words, packSpanCount(p)),
		"# Markers: -M music  -L laughter  -! repeated/unintelligible  (unmarked = included in abstract)",
		"#",
	}
	marks := segmentMarkers(p)
	var b strings.Builder
	for _, h := range header {
		b.WriteString(h)
		b.WriteString("\r\n")
	}
	for i, seg := range p.Transcript.Segments {
		if marks[i] != 0 {
			b.WriteByte('-')
			b.WriteByte(marks[i])
		}
		text := strings.ReplaceAll(strings.ReplaceAll(seg.Text, "\r", ""), "\n", " ")
		fmt.Fprintf(&b, "[%s] %s\r\n", fmtMinSec(seg.Start), text)
	}
	return b.String(), len(header)
}

func writeCompareTemp(pattern, content string) (string, error) {
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	path := f.Name()
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

func writeVimCompareScript(targetLine int) (string, error) {
	f, err := os.CreateTemp("", "sttpack-compare-*.vim")
	if err != nil {
		return "", err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, `highlight STTLoop     cterm=bold ctermbg=52 ctermfg=15 guibg=#5f0000 guifg=#ffffff
highlight STTMusic    ctermbg=24 ctermfg=15 guibg=#005f87 guifg=#ffffff
highlight STTLaughter ctermbg=94 ctermfg=0  guibg=#af8700 guifg=#000000
function! STTCompareSetup()
  windo call clearmatches()
  windo call matchadd('STTLoop', '^-!.*', 101)
  windo call matchadd('STTMusic', '^-M\[.*', 101)
  windo call matchadd('STTLaughter', '^-L\[.*', 101)
  windo setlocal readonly nomodifiable
  windo diffthis
endfunction
augroup STTCompare
  autocmd!
  autocmd VimEnter * call STTCompareSetup() | execute '1wincmd w' | execute '%d'
augroup END
`, targetLine)
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func openCompareDiff(editor, incPath, candPath string, targetLine int) error {
	name, args := splitEditorCmd(editor)
	base := strings.ToLower(filepath.Base(name))
	switch base {
	case "gvim", "gvim.exe", "vim", "vim.exe", "nvim", "nvim.exe":
		if script, err := writeVimCompareScript(targetLine); err == nil {
			defer os.Remove(script)
			args = append(args, "-c", "source "+filepath.ToSlash(script))
		}
		args = append(args, "-O", incPath, candPath)
		cmd := exec.Command(name, args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	default:
		if err := runReviewEditorWith(editor, incPath, targetLine, ""); err != nil {
			return err
		}
		return runReviewEditorWith(editor, candPath, 1, "")
	}
}
