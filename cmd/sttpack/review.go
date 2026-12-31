package main

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mikebarb/stt/internal/pack"
)

type reviewTarget struct {
	packPath string
	startSec float64
	stopSec  float64
	hasStop  bool
	segIdx   int // -1 means derive from startSec
	banner   []string
}

type segEdit struct {
	idx     int
	start   float64
	oldText string
	newText string
	from    string
	to      string
}

// cmdReview opens the audio in VLC (non-blocking) and the pack's segments in
// an editor (gVim by default) via a temporary file. On save-and-close, it
// validates the structure, shows a word-level diff preview, checks for
// dissolved music spans, and on confirmation updates the pack atomically and
// runs verify.
func cmdReview(args []string) error {
	packArg, flags, err := parseReviewArgs(args)
	if err != nil {
		return err
	}

	padBefore := 10.0
	if v, ok := flags["pad-before"]; ok {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 {
			return fmt.Errorf("invalid --pad-before %q", v)
		}
		padBefore = f
	}
	padAfter := 20.0
	padAfterExplicit := false
	if v, ok := flags["pad-after"]; ok {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 {
			return fmt.Errorf("invalid --pad-after %q", v)
		}
		padAfter = f
		padAfterExplicit = true
	}

	var target reviewTarget
	if csvPath := flags["csv"]; csvPath != "" {
		rowStr := flags["row"]
		if rowStr == "" {
			return fmt.Errorf("--csv requires --row N")
		}
		rowNum, err := strconv.Atoi(rowStr)
		if err != nil || rowNum < 1 {
			return fmt.Errorf("invalid --row %q (must be a positive integer)", rowStr)
		}
		target, err = resolveFromCSV(csvPath, rowNum, padAfter, padAfterExplicit)
		if err != nil {
			return err
		}
	} else {
		if packArg == "" {
			return fmt.Errorf("review requires either a pack file or --csv FILE --row N")
		}
		target, err = resolveDirect(packArg, flags, padAfter, padAfterExplicit)
		if err != nil {
			return err
		}
	}

	p, err := pack.Load(target.packPath)
	if err != nil {
		return err
	}
	if len(p.Transcript.Segments) == 0 {
		return fmt.Errorf("%s: pack has no transcript segments", filepath.Base(target.packPath))
	}

	// Resolve target segment index and audio window.
	segIdx := target.segIdx
	if segIdx < 0 {
		segIdx = findSegmentAt(p.Transcript.Segments, target.startSec)
	} else if segIdx >= len(p.Transcript.Segments) {
		segIdx = len(p.Transcript.Segments) - 1
	}
	if target.startSec == 0 && target.segIdx >= 0 && segIdx < len(p.Transcript.Segments) {
		target.startSec = p.Transcript.Segments[segIdx].Start
	}

	// Print context banner.
	for _, line := range target.banner {
		fmt.Println(line)
	}
	fmt.Printf("pack   : %s  (%d segments, seg %d at %s)\n",
		filepath.Base(target.packPath), len(p.Transcript.Segments),
		segIdx, fmtMinSec(p.Transcript.Segments[segIdx].Start))
	if p.IsReviewed() {
		fmt.Println("note   : abstract is marked reviewed - summarise.exe will leave it alone; update with fix-abstract if needed")
	}

	// Launch VLC non-blocking so audio and editor open together.
	_, noAudio := flags["no-audio"]
	if !noAudio {
		mp3Path := resolveAudioPath(target.packPath, p.Source.File)
		if mp3Path == "" {
			fmt.Fprintln(os.Stderr, "warning: matching audio file not found - VLC skipped")
		} else {
			playStart := int(math.Max(0, math.Floor(target.startSec-padBefore)))
			playStop := 0
			// Forcing the vlc player to not have a stop time.
			// The user can then seek through to the whole lecture.
			//if target.hasStop {
			//	playStop = int(math.Ceil(target.stopSec))
			//}
			fmt.Fprintf(os.Stderr, "info1 - playstop: %d \n", playStop)
			if err := launchVLC(mp3Path, playStart, playStop); err != nil {
				fmt.Fprintf(os.Stderr, "warning: %v - continuing without audio\n", err)
			}
		}
	}

	_, noEditor := flags["no-editor"]
	if noEditor {
		return nil
	}

	// Write temporary editable segment file.
	tmp, err := os.CreateTemp("", "sttpack-review-*.txt")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	content, headerLines := renderEditFile(p, filepath.Base(target.packPath), segIdx)
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	reader := bufio.NewReader(os.Stdin)
	jumpLine := headerLines + segIdx + 1
	editorFlag := flags["editor"]

	for {
		if err := runReviewEditor(editorFlag, tmpPath, jumpLine); err != nil {
			return err
		}

		raw, err := os.ReadFile(tmpPath)
		if err != nil {
			return fmt.Errorf("read edit file: %w", err)
		}

		newTexts, marked, badLine, parseErr := parseEditFileWithMarks(string(raw), len(p.Transcript.Segments))
		if parseErr != nil {
			fmt.Fprintf(os.Stderr, "\nedit error: %v\n", parseErr)
			fmt.Print("Fix in editor or abort? [e]dit again / [a]bort (default e): ")
			ans := readAnswer(reader)
			if ans == "a" || ans == "abort" {
				fmt.Println("aborted; pack unchanged")
				return nil
			}
			if badLine > 0 {
				jumpLine = badLine
			}
			continue
		}

		edits := computeEdits(p.Transcript.Segments, newTexts)
		mc := computeMarkChanges(p, marked)

		if len(edits) == 0 && !mc.changed() {
			fmt.Println("no changes; pack unchanged")
			return nil
		}

		// Run a trial refresh on a copy so we can check for dissolved music
		// spans before asking for confirmation, without mutating p.
		trial, applied, err := applyReviewChanges(p, edits, mc)
		if err != nil {
			return fmt.Errorf("refresh trial pack: %w", err)
		}

		if len(edits) > 0 {
			fmt.Printf("\n%d segment(s) changed:\n", len(edits))
			for _, ed := range edits {
				fmt.Printf("  seg %4d (%s): %q -> %q\n", ed.idx, fmtMinSec(ed.start), ed.from, ed.to)
			}
		}

		if mc.changed() {
			fmt.Printf("\nabstract inclusion changed (%d newly included, %d newly excluded):\n",
				len(mc.includedSegs), len(mc.excludedSegs))
			for _, r := range mc.newIncluded {
				fmt.Printf("  include %s - %s\n", fmtMinSec(r.Start), fmtMinSec(r.End))
			}
			for _, r := range mc.newExcluded {
				fmt.Printf("  exclude %s - %s (%s)\n", fmtMinSec(r.Start), fmtMinSec(r.End), r.Marker)
			}

		}

		oldMusic := countMusicSpans(p.Loop)
		newMusic := countMusicSpans(trial.Loop)
		if newMusic < oldMusic {
			fmt.Fprintf(os.Stderr,
				"\nWARNING: edits dissolved %d music span(s) (was %d, now %d).\n"+
					"The summariser uses music spans to exclude lyrics from abstracts.\n",
				oldMusic-newMusic, oldMusic, newMusic)
		}

		fmt.Printf("\nApply changes to %s? [y]es / [N]o / [e]dit again: ",
			filepath.Base(target.packPath))
		ans := readAnswer(reader)
		switch ans {
		case "e", "edit":
			switch {
			case len(edits) > 0:
				jumpLine = headerLines + edits[0].idx + 1
			case len(mc.includedSegs) > 0:
				jumpLine = headerLines + mc.includedSegs[0] + 1
			case len(mc.excludedSegs) > 0:
				jumpLine = headerLines + mc.excludedSegs[0] + 1
			}
			continue
		case "y", "yes":
			if err := pack.WriteAtomic(target.packPath, trial); err != nil {
				return err
			}
			// Drop any stale on-disk markers file if one happens to exist.
			mkPath := strings.TrimSuffix(target.packPath, ".stt.json") + ".markers.txt"
			if fileExists(mkPath) {
				_ = os.Remove(mkPath)
			}

			stale := ""
			if trial.IsSummaryStale() {
				stale = "  [summary now stale - run summarise.exe or sttpack fix-abstract]"
			}
			fmt.Printf("pack updated (text edits=%d, included ranges=%d, updated_utc=%s)%s\n",
				len(applied), len(mc.newIncluded), trial.UpdatedUTC, stale)
			return cmdVerify(target.packPath)
		default:
			fmt.Println("cancelled; pack unchanged")
			return nil
		}
	}
}

// parseReviewArgs accepts flags in --key value, --key=value, or -key value
// form anywhere relative to an optional positional pack path.
func parseReviewArgs(args []string) (string, map[string]string, error) {
	boolFlags := map[string]bool{
		"no-audio":  true,
		"no-editor": true,
	}
	flags := map[string]string{}
	packArg := ""

	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			if packArg == "" {
				packArg = a
				continue
			}
			return "", nil, fmt.Errorf("unexpected extra argument %q", a)
		}
		trimmed := strings.TrimLeft(a, "-")
		if eq := strings.IndexByte(trimmed, '='); eq >= 0 {
			flags[trimmed[:eq]] = trimmed[eq+1:]
			continue
		}
		if boolFlags[trimmed] {
			flags[trimmed] = "true"
			continue
		}
		if i+1 >= len(args) {
			return "", nil, fmt.Errorf("flag --%s requires a value", trimmed)
		}
		flags[trimmed] = args[i+1]
		i++
	}
	return packArg, flags, nil
}

func resolveDirect(packPath string, flags map[string]string, padAfter float64, padAfterExplicit bool) (reviewTarget, error) {
	t := reviewTarget{
		packPath: packPath,
		segIdx:   -1,
	}
	if v := flags["seg"]; v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return t, fmt.Errorf("invalid --seg %q", v)
		}
		t.segIdx = n
	}
	if v := flags["at"]; v != "" {
		s, err := parseTimestamp(v)
		if err != nil {
			return t, fmt.Errorf("invalid --at %q: %w", v, err)
		}
		t.startSec = s
	}
	if v := flags["end"]; v != "" {
		e, err := parseTimestamp(v)
		if err != nil {
			return t, fmt.Errorf("invalid --end %q: %w", v, err)
		}
		t.stopSec = e + padAfter
		t.hasStop = true
	} else if padAfterExplicit {
		t.stopSec = t.startSec + padAfter
		t.hasStop = true
	}
	return t, nil
}

func resolveFromCSV(csvPath string, rowNum int, padAfter float64, padAfterExplicit bool) (reviewTarget, error) {
	var t reviewTarget
	t.segIdx = -1

	raw, err := os.ReadFile(csvPath)
	if err != nil {
		return t, err
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})

	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()

	if err != nil {
		return t, fmt.Errorf("read csv %s: %w", csvPath, err)
	}
	if len(records) < 2 {
		return t, fmt.Errorf("%s has no data rows", csvPath)
	}

	// Build header index map, stripping any UTF-8 BOM from the first column
	// (PowerShell 5.1 Export-Csv -Encoding UTF8 always emits a BOM).
	col := map[string]int{}
	for i, h := range records[0] {
		if i == 0 {
			h = strings.TrimPrefix(h, "\uFEFF")
		}
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	get := func(rec []string, name string) string {
		idx, ok := col[name]
		if !ok || idx >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[idx])
	}

	var matched []string
	dataRows := records[1:]
	if _, hasRowCol := col["row"]; hasRowCol {
		want := strconv.Itoa(rowNum)
		for _, rec := range dataRows {
			if get(rec, "row") == want {
				matched = rec
				break
			}
		}
	}
	if matched == nil {
		if rowNum <= len(dataRows) && get(dataRows[rowNum-1], "row") == "" {
			matched = dataRows[rowNum-1]
		}
	}
	if matched == nil {
		return t, fmt.Errorf("row %d not found in %s", rowNum, csvPath)
	}

	status := strings.ToLower(get(matched, "status"))
	if status == "resolved" || status == "removed" {
		return t, fmt.Errorf("row %d is %s (frozen history), not an active row", rowNum, status)
	}

	packStem := get(matched, "pack")
	if packStem == "" {
		return t, fmt.Errorf("row %d has an empty pack column", rowNum)
	}
	csvDir := filepath.Dir(csvPath)
	t.packPath = filepath.Join(csvDir, packStem+".stt.json")
	if !fileExists(t.packPath) && strings.EqualFold(filepath.Base(csvDir), "out") {
		if parent := filepath.Join(filepath.Dir(csvDir), packStem+".stt.json"); fileExists(parent) {
			t.packPath = parent
		}
	}

	if v := get(matched, "start_s"); v != "" {
		s, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return t, fmt.Errorf("row %d: invalid start_s %q", rowNum, v)
		}
		t.startSec = s
	}

	if v := get(matched, "end_s"); v != "" {
		e, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return t, fmt.Errorf("row %d: invalid end_s %q", rowNum, v)
		}
		t.stopSec = e + padAfter
		t.hasStop = true
	} else {
		// Corrections sheet has no end_s: play 40s after start (or --pad-after).
		tail := 40.0
		if padAfterExplicit {
			tail = padAfter
		}
		t.stopSec = t.startSec + tail
		t.hasStop = true
	}

	if v := get(matched, "segment"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			t.segIdx = n
		}
	}

	// Build a helpful summary banner tailored to whichever CSV was passed.
	if rule := get(matched, "rule"); rule != "" {
		t.banner = append(t.banner,
			fmt.Sprintf("row %d  : %s  (seg %s at %s)", rowNum, packStem, get(matched, "segment"), fmtMinSec(t.startSec)),
			fmt.Sprintf("rule   : %s  (%q -> %q)", rule, get(matched, "from"), get(matched, "to")),
		)
	} else {
		t.banner = append(t.banner,
			fmt.Sprintf("row %d  : %s  span %s  (%s - %s, %s wpm, trigger=%s, density=%s)",
				rowNum, packStem, get(matched, "span"),
				fmtMinSec(t.startSec), fmtMinSec(t.stopSec-padAfter),
				get(matched, "wpm"), get(matched, "trigger"), get(matched, "density")),
		)
	}
	if note := get(matched, "note"); note != "" {
		t.banner = append(t.banner, fmt.Sprintf("note   : %s", note))
	}
	return t, nil
}

// rawSpanMark returns the exclusion marker for segment s based on detected
// spans alone, ignoring manual Loop.Included overrides. Uses the same midpoint
// rule as internal/summary.Clean.
func rawSpanMark(s pack.Segment, spans []pack.LoopSpan) byte {
	mid := (s.Start + s.End) / 2
	for _, sp := range spans {
		if sp.End <= sp.Start {
			continue
		}
		if mid >= sp.Start && mid < sp.End {
			switch sp.Trigger {
			case "music":
				return 'M'
			case "laughter":
				return 'L'
			default:
				return '!'
			}
		}
	}
	return 0
}

// inIncluded reports whether segment s's midpoint falls inside a manually
// included range.
func inIncluded(s pack.Segment, ranges []pack.TimeRange) bool {
	mid := (s.Start + s.End) / 2
	for _, r := range ranges {
		if r.End <= r.Start {
			continue
		}
		if mid >= r.Start && mid < r.End {
			return true
		}
	}
	return false
}

// manualMark returns the manual-exclusion letter for segment s, or 0.
func manualMark(s pack.Segment, ranges []pack.TimeRange) byte {
	mid := (s.Start + s.End) / 2
	for _, r := range ranges {
		if r.End <= r.Start {
			continue
		}
		if mid >= r.Start && mid < r.End {
			if r.Marker == "" {
				return '!'
			}
			return r.Marker[0]
		}
	}
	return 0
}

// segmentMarkers returns one byte per segment describing what the summariser
// does with it, using the same rule as internal/summary.Clean: excluded when
// its midpoint is inside a recorded span and not inside Loop.Included.
//
//	'M' music  'L' laughter  '!' repeated or unintelligible  0 included
func segmentMarkers(p *pack.Pack) []byte {
	m := make([]byte, len(p.Transcript.Segments))
	if p.Loop == nil {
		return m
	}
	for i, s := range p.Transcript.Segments {
		if inIncluded(s, p.Loop.Included) {
			continue
		}
		m[i] = rawSpanMark(s, p.Loop.Spans)

		if mk := manualMark(s, p.Loop.ManualExcluded); mk != 0 {
			m[i] = mk
		}

	}
	return m
}

func renderEditFile(p *pack.Pack, packName string, targetSeg int) (string, int) {
	var b strings.Builder
	header := []string{
		fmt.Sprintf("# Pack: %s", packName),
		fmt.Sprintf("# Audio: %s  (segments: %d)", p.Source.File, len(p.Transcript.Segments)),
		fmt.Sprintf("# Target: seg %d (%s)", targetSeg, fmtMinSec(p.Transcript.Segments[targetSeg].Start)),
		"#",
		"# Lines starting with '-' are EXCLUDED from abstract generation (same rule as the summariser):",
		"#   M = music span   L = laughter/audience noise   ! = repeated or unintelligible audio.",
		"# Unmarked lines ARE included in the abstract. Delete a '-' marker to include that line (or add '-M'/'-!'/'-L' back to re-exclude).",
		"# Edit text to the right of ']' on any line. You may edit anywhere in the lecture.",
		"# To change what the abstract sees: delete a '-' marker to include a line, or add -M / -L / -! before '[' to exclude it.",
		"# Do NOT delete, add, reorder, or alter the [index mm:ss] prefix.",
		"# Save and close the editor to preview and confirm changes. Close without saving to cancel.",
		"#",
	}
	for _, h := range header {
		b.WriteString(h)
		b.WriteString("\r\n")
	}

	width := len(strconv.Itoa(len(p.Transcript.Segments) - 1))
	if width < 4 {
		width = 4
	}
	marks := segmentMarkers(p)
	for i, seg := range p.Transcript.Segments {
		text := strings.ReplaceAll(seg.Text, "\r", "")
		text = strings.ReplaceAll(text, "\n", " ")
		prefix := ""
		if marks[i] != 0 {
			prefix = "-" + string(marks[i])
		}
		fmt.Fprintf(&b, "%s[%0*d %s] %s\r\n", prefix, width, i, fmtMinSec(seg.Start), text)
	}
	return b.String(), len(header)
}

func parseEditFile(content string, expectedCount int) ([]string, int, error) {
	texts, _, badLine, err := parseEditFileWithMarks(content, expectedCount)
	return texts, badLine, err
}

func parseEditFileWithMarks(content string, expectedCount int) ([]string, []byte, int, error) {
	lines := strings.Split(content, "\n")
	out := make([]string, 0, expectedCount)
	marked := make([]byte, 0, expectedCount)

	for lineIdx, rawLine := range lines {
		lineNum := lineIdx + 1
		line := strings.TrimSuffix(rawLine, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		hasMark := byte(0)
		if strings.HasPrefix(line, "-M[") || strings.HasPrefix(line, "-L[") || strings.HasPrefix(line, "-![") {
			hasMark = line[1]
			line = line[2:]
		}
		if !strings.HasPrefix(line, "[") {
			return nil, nil, lineNum, fmt.Errorf("line %d: missing [index mm:ss] prefix", lineNum)
		}
		closeBracket := strings.IndexByte(line, ']')
		if closeBracket < 0 {
			return nil, nil, lineNum, fmt.Errorf("line %d: missing closing ']'", lineNum)
		}
		meta := strings.Fields(line[1:closeBracket])
		if len(meta) != 2 {
			return nil, nil, lineNum, fmt.Errorf("line %d: invalid prefix %q (expected [index mm:ss])", lineNum, line[:closeBracket+1])
		}
		idx, err := strconv.Atoi(meta[0])
		if err != nil {
			return nil, nil, lineNum, fmt.Errorf("line %d: invalid segment index %q", lineNum, meta[0])
		}
		if idx != len(out) {
			return nil, nil, lineNum, fmt.Errorf("line %d: got segment index %d, expected %d (do not delete, add, or reorder lines)",
				lineNum, idx, len(out))
		}
		text := line[closeBracket+1:]
		if len(text) > 0 && text[0] == ' ' {
			text = text[1:]
		}
		out = append(out, text)
		marked = append(marked, hasMark)
	}
	if len(out) != expectedCount {
		return nil, nil, 0, fmt.Errorf("got %d segments, expected %d", len(out), expectedCount)
	}
	return out, marked, 0, nil
}

func computeEdits(segs []pack.Segment, newTexts []string) []segEdit {
	var edits []segEdit
	for i, seg := range segs {
		orig := strings.ReplaceAll(strings.ReplaceAll(seg.Text, "\r", ""), "\n", " ")
		if newTexts[i] == orig {
			continue
		}
		from, to := diffWords(orig, newTexts[i])
		edits = append(edits, segEdit{
			idx:     i,
			start:   seg.Start,
			oldText: orig,
			newText: newTexts[i],
			from:    from,
			to:      to,
		})
	}
	return edits
}

type byteSpan struct{ s, e int }

func wordSpans(s string) []byteSpan {
	var spans []byteSpan
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		start := i
		for i < len(s) && s[i] != ' ' && s[i] != '\t' {
			i++
		}
		spans = append(spans, byteSpan{start, i})
	}
	return spans
}

// diffWords returns the minimal changed word span between oldText and newText
// so the corrections ledger records e.g. "high digger" => "Heidegger" instead
// of the entire 30-word segment.
func diffWords(oldText, newText string) (string, string) {
	os := wordSpans(oldText)
	ns := wordSpans(newText)

	prefix := 0
	for prefix < len(os) && prefix < len(ns) &&
		oldText[os[prefix].s:os[prefix].e] == newText[ns[prefix].s:ns[prefix].e] {
		prefix++
	}

	suffix := 0
	for suffix < len(os)-prefix && suffix < len(ns)-prefix &&
		oldText[os[len(os)-1-suffix].s:os[len(os)-1-suffix].e] ==
			newText[ns[len(ns)-1-suffix].s:ns[len(ns)-1-suffix].e] {
		suffix++
	}

	oLo, oHi := prefix, len(os)-suffix
	nLo, nHi := prefix, len(ns)-suffix

	// Whitespace-only edit.
	if oLo == oHi && nLo == nHi {
		return oldText, newText
	}
	// Pure insertion: include one neighbouring word so From is non-empty when possible.
	if oLo == oHi {
		if oLo > 0 {
			oLo--
			nLo--
		} else if oHi < len(os) {
			oHi++
			nHi++
		}
	}

	from := ""
	if oLo < oHi {
		from = oldText[os[oLo].s:os[oHi-1].e]
	}
	to := ""
	if nLo < nHi {
		to = newText[ns[nLo].s:ns[nHi-1].e]
	}
	return from, to
}

type markChange struct {
	newIncluded  []pack.TimeRange
	newExcluded  []pack.TimeRange
	includedSegs []int
	excludedSegs []int
}

func (mc markChange) changed() bool {
	return len(mc.includedSegs) > 0 || len(mc.excludedSegs) > 0
}

// computeMarkChanges derives the pack's Included and ManualExcluded lists from
// the markers as edited. Unmarked segments inside a span need an Included
// range; marked segments outside a span need a ManualExcluded range.
func computeMarkChanges(p *pack.Pack, marks []byte) markChange {
	var mc markChange
	segs := p.Transcript.Segments
	var spans []pack.LoopSpan
	if p.Loop != nil {
		spans = p.Loop.Spans
	}
	orig := segmentMarkers(p)

	runStart := -1
	var runMark byte
	flush := func(last int) {
		if runStart < 0 {
			return
		}
		r := pack.TimeRange{Start: segs[runStart].Start, End: segs[last].End}
		if r.End <= r.Start {
			r.End = r.Start + 0.001
		}
		if runMark == 0 {
			mc.newIncluded = append(mc.newIncluded, r)
		} else {
			r.Marker = string(runMark)
			mc.newExcluded = append(mc.newExcluded, r)
		}
		runStart = -1
	}

	for i, s := range segs {
		want := marks[i]
		if want != 0 && orig[i] == 0 {
			mc.excludedSegs = append(mc.excludedSegs, i)
		}
		if want == 0 && orig[i] != 0 {
			mc.includedSegs = append(mc.includedSegs, i)
		}
		inSpan := rawSpanMark(s, spans) != 0
		need, recorded := byte(0), false
		if inSpan && want == 0 {
			recorded = true
		}
		if !inSpan && want != 0 {
			need, recorded = want, true
		}
		if !recorded || (runStart >= 0 && runMark != need) {
			flush(i - 1)
		}
		if recorded && runStart < 0 {
			runStart, runMark = i, need
		}
	}
	flush(len(segs) - 1)
	return mc
}

func applyReviewChanges(p *pack.Pack, edits []segEdit, mc markChange) (*pack.Pack, []pack.CorrectionApplied, error) {
	trial := *p
	trial.Transcript.Segments = append([]pack.Segment(nil), p.Transcript.Segments...)
	if p.Corrections.Applied != nil {
		trial.Corrections.Applied = append([]pack.CorrectionApplied(nil), p.Corrections.Applied...)
	}
	if p.Loop != nil {
		lp := *p.Loop
		if p.Loop.Spans != nil {
			lp.Spans = append([]pack.LoopSpan(nil), p.Loop.Spans...)
		}
		if p.Loop.Included != nil {
			lp.Included = append([]pack.TimeRange(nil), p.Loop.Included...)
		}
		trial.Loop = &lp
	}
	if p.Summary != nil {
		sm := *p.Summary
		trial.Summary = &sm
	}

	applied := make([]pack.CorrectionApplied, 0, len(edits))
	for _, ed := range edits {
		trial.Transcript.Segments[ed.idx].Text = ed.newText
		applied = append(applied, pack.CorrectionApplied{
			Segment: ed.idx,
			From:    ed.from,
			To:      ed.to,
			Rule:    fmt.Sprintf("manual: %s => %s", ed.from, ed.to),
		})
	}

	if len(edits) > 0 {
		if err := trial.RefreshTranscript(applied, "", ""); err != nil {
			return nil, nil, err
		}
	}

	if mc.changed() {
		if trial.Loop == nil {
			trial.Loop = &pack.LoopInfo{}
		}
		trial.Loop.Included = mc.newIncluded
		trial.Loop.ManualExcluded = mc.newExcluded
		if trial.Summary != nil && trial.Summary.SourceTextSHA256 == trial.Transcript.TextSHA256 {
			trial.Summary.SourceTextSHA256 = "stale:abstract-inclusion-changed"
		}
	}

	return &trial, applied, nil
}

func countMusicSpans(loop *pack.LoopInfo) int {
	if loop == nil {
		return 0
	}
	n := 0
	for _, s := range loop.Spans {
		if s.Trigger == "music" {
			n++
		}
	}
	return n
}

func findSegmentAt(segs []pack.Segment, sec float64) int {
	best := 0
	for i, s := range segs {
		if s.Start <= sec {
			best = i
		} else {
			break
		}
	}
	return best
}

// fmtMinSec formats seconds as mm:ss (e.g. 05:53, 67:52) to match VLC and CSVs.
func fmtMinSec(seconds float64) string {
	if seconds < 0 {
		seconds = 0
	}
	t := int(math.Floor(seconds))
	return fmt.Sprintf("%02d:%02d", t/60, t%60)
}

// parseTimestamp parses "353", "353.5", "5m53s", "05:53", or "1:05:53".
func parseTimestamp(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		if f < 0 {
			return 0, fmt.Errorf("negative time")
		}
		return f, nil
	}
	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		switch len(parts) {
		case 2:
			m, err1 := strconv.Atoi(parts[0])
			sec, err2 := strconv.ParseFloat(parts[1], 64)
			if err1 == nil && err2 == nil && m >= 0 && sec >= 0 {
				return float64(m*60) + sec, nil
			}
		case 3:
			h, err1 := strconv.Atoi(parts[0])
			m, err2 := strconv.Atoi(parts[1])
			sec, err3 := strconv.ParseFloat(parts[2], 64)
			if err1 == nil && err2 == nil && err3 == nil && h >= 0 && m >= 0 && sec >= 0 {
				return float64(h*3600+m*60) + sec, nil
			}
		}
		return 0, fmt.Errorf("expected mm:ss or hh:mm:ss")
	}
	// Handle "5m53s" or "5m 53s"
	low := strings.ToLower(strings.ReplaceAll(s, " ", ""))
	if strings.Contains(low, "m") {
		idx := strings.IndexByte(low, 'm')
		m, err1 := strconv.Atoi(low[:idx])
		rest := strings.TrimSuffix(low[idx+1:], "s")
		sec := 0.0
		var err2 error
		if rest != "" {
			sec, err2 = strconv.ParseFloat(rest, 64)
		}
		if err1 == nil && err2 == nil && m >= 0 && sec >= 0 {
			return float64(m*60) + sec, nil
		}
	}
	return 0, fmt.Errorf("unrecognised timestamp %q", s)
}

func resolveAudioPath(packPath, sourceFile string) string {
	dir := filepath.Dir(packPath)
	if sourceFile != "" {
		cand := filepath.Join(dir, sourceFile)
		if fileExists(cand) {
			return cand
		}
	}
	stem := strings.TrimSuffix(filepath.Base(packPath), ".stt.json")
	cand := filepath.Join(dir, stem+".mp3")
	if fileExists(cand) {
		return cand
	}
	return ""
}

func launchVLC(mp3Path string, startSec, stopSec int) error {
	candidates := []string{
		`C:\Program Files\VideoLAN\VLC\vlc.exe`,
		`C:\Program Files (x86)\VideoLAN\VLC\vlc.exe`,
	}
	vlcExe := ""
	for _, c := range candidates {
		if fileExists(c) {
			vlcExe = c
			break
		}
	}
	if vlcExe == "" {
		if p, err := exec.LookPath("vlc"); err == nil {
			vlcExe = p
		}
	}
	if vlcExe == "" {
		return fmt.Errorf("VLC not found")
	}

	args := []string{fmt.Sprintf("--start-time=%d", startSec)}
	if stopSec > startSec {
		args = append(args, fmt.Sprintf("--stop-time=%d", stopSec))
	}
	args = append(args, mp3Path)

	cmd := exec.Command(vlcExe, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch VLC: %w", err)
	}
	if stopSec > startSec {
		fmt.Printf("audio  : VLC playing %s -> %s  (%s)\n",
			fmtMinSec(float64(startSec)), fmtMinSec(float64(stopSec)), mp3Path)
	} else {
		fmt.Printf("audio  : VLC playing from %s  (%s)\n",
			fmtMinSec(float64(startSec)), mp3Path)
	}
	return nil
}

func defaultReviewEditor() string {
	candidates := []string{
		`C:\Program Files\Vim\vim91\gvim.exe`,
		`C:\Program Files\Vim\vim90\gvim.exe`,
		`C:\Program Files (x86)\vim\vim91\gvim.exe`,
		`C:\Program Files (x86)\vim\vim81\gvim.exe`,
	}
	for _, c := range candidates {
		if fileExists(c) {
			return c
		}
	}
	for _, name := range []string{"gvim", "vim"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return "notepad.exe"
}

// writeVimHighlight writes a small vimscript that colours excluded lines by
// reason and reverses the target line, returning its path.
func writeVimHighlight(targetLine int) (string, error) {
	f, err := os.CreateTemp("", "sttpack-review-*.vim")
	if err != nil {
		return "", err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, `let g:stt_hlt_loaded = 1
highlight STTLoop     cterm=bold ctermbg=52 ctermfg=15 guibg=#8f0000 guifg=#ffffff
highlight STTMusic    ctermbg=24 ctermfg=15 guibg=#005f87 guifg=#ffffff
highlight STTLaughter ctermbg=94 ctermfg=0  guibg=#af8700 guifg=#000000
highlight STTTarget   cterm=bold,reverse
call matchadd('STTLoop', '^-!.*', 101)
call matchadd('STTMusic', '^-M\[.*', 101)
call matchadd('STTLaughter', '^-L\[.*', 101)
call matchaddpos('STTTarget', [[%d]], 101)
`, targetLine)
	if err != nil {
		return "", err
	}
	return f.Name(), nil
}

func runReviewEditor(editorFlag, tmpPath string, lineNum int) error {
	return runReviewEditorWith(editorFlag, tmpPath, lineNum, "")
}

// runReviewEditorWith is runReviewEditor plus an optional second vimscript
// (sourced after the highlight script) — used by review-abstract to highlight
// ungrounded terms. extraScript is removed by the caller.
func runReviewEditorWith(editorFlag, tmpPath string, lineNum int, extraScript string) error {
	spec := strings.TrimSpace(editorFlag)
	if spec == "" {
		spec = defaultReviewEditor()
	}
	name, args := splitEditorCmd(spec)
	base := strings.ToLower(filepath.Base(name))

	switch base {
	case "gvim", "gvim.exe", "vim", "vim.exe", "nvim", "nvim.exe":
		if vimScript, err := writeVimHighlight(lineNum); err == nil {
			defer os.Remove(vimScript)
			args = append(args, "-c", "source "+filepath.ToSlash(vimScript))
		}
		if extraScript != "" {
			args = append(args, "-c", "source "+filepath.ToSlash(extraScript))
		}
		if lineNum > 0 {
			args = append(args, fmt.Sprintf("+%d", lineNum))
		}
		args = append(args, tmpPath)
	case "code", "code.cmd", "code.exe":
		if lineNum > 0 {
			args = append(args, "--goto", fmt.Sprintf("%s:%d", tmpPath, lineNum))
		} else {
			args = append(args, tmpPath)
		}
	default:
		args = append(args, tmpPath)
	}

	cmd := exec.Command(name, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("editor %q failed: %w", name, err)
	}
	return nil
}

func readAnswer(r *bufio.Reader) string {
	line, _ := r.ReadString('\n')
	return strings.ToLower(strings.TrimSpace(line))
}
