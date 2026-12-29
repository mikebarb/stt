// Command sttpack reads and writes transcript packs (stt-pack/1).
//
// A pack is the complete record of one transcription: the transcript text,
// the segment timings, the per-token confidences, the run parameters and the
// statistics. Every other artefact — the plain text, the SRT, the audit
// report — is a rendering of the pack and can be regenerated from it.
//
// Usage:
//
//	sttpack info         <pack.json>
//	sttpack extract      <pack.json> --format text|timestamp|markers|srt|vtt|json [--out FILE]
//	sttpack audit        <pack.json> [--threshold 0.20] [--out FILE]
//	sttpack summary      <pack.json> [--out FILE]
//	sttpack set-summary  <pack.json> --abstract FILE [--model NAME] [--prompt-version V]
//	sttpack verify       <pack.json> [--format ...]
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/mikebarb/stt/internal/pack"
)

func usage() {
	fmt.Fprintf(os.Stderr, `usage: sttpack <command> <pack.json> [flags]

commands:
  info         			show a summary of the pack
  extract      			render a standard output format from the pack
  audit        			render a low-confidence report from the pack
  summary      			show the attached summary, if any
  set-summary  			attach or replace the pack's summary block
  verify       			check that every format regenerates identically
  apply-corrections  	apply a corrections.txt rule file to an existing pack
  fix-transcript     	interactively find and replace text in a pack's transcript
  ungrounded         	list abstracts containing names absent from their transcript
  mark-reviewed      	sign off an abstract that needs no edit; re-syncs the transcript hash
  review                play audio in VLC and edit transcript segments in gVim (updates pack)
  slim                  project the pack into stt-slim/1 (<stem>.slim.json)
  index                 rebuild out\transcripts.index.jsonl from the packs in --dir
  review-abstract       walk --dir in filename order; edit, sign off or skip each abstract
  triage-sheet          rebuild out\triage.csv from the packs in --dir (keeps decisions; freezes vanished rows)
  corrections-sheet     rebuild out\corrections.csv from the packs' correction ledgers in --dir
  compare               compare incumbent packs (--dir) against candidates (--against); --stem opens read-only diff
  tags                  tag packs (topics/people/works/scripture + genre) from the abstract and transcript candidates
  tags-review           write out\tags-review.csv (unknown, low-confidence and 11h genre assignments)
  mark-tags-reviewed    sign off a pack's tags (sets reviewed, re-syncs hash)
  backfill-tags         add source.mp3_tags to packs missing them, read from the MP3 (--dir DIR)

flags:
  --format NAME       text|timestamp|markers|srt|vtt|json|all  (all writes every file beside the pack)
  --threshold FLOAT   audit probability threshold (default: the pack's own)
  --out FILE          write to FILE instead of stdout
  --dir DIR           directory of packs (index, triage-sheet, corrections-sheet)
  --allow-empty       permit a rebuild that finds no active rows (sheets)
  --abstract FILE     file containing the abstract text
  --model NAME        summarisation model that produced the abstract
  --prompt-version V  prompt version that produced the abstract
  --rules FILE        corrections file for apply-corrections (default: corrections.txt beside the exe)
  --find TEXT         text to find for fix-transcript
  --replace TEXT      replacement text for fix-transcript
  --yes               apply all matches without prompting (fix-transcript)
  --case-sensitive    exact case match (fix-transcript)
  --substring 		  match inside words (default: whole-word match)
  --dry-run           list matches without prompting or writing (fix-transcript)
  --csv FILE          triage.csv or corrections.csv worklist (review)
  --row N             row number in --csv (review)
  --at TIME           jump to timestamp e.g. 5m53s, 05:53, 353 (review)
  --end TIME          audio stop time (review)
  --seg N             jump to segment index N (review)
  --no-audio          skip launching VLC (review)
  --no-editor         play audio and print info only, skip editor (review)
  --pad-before SEC    seconds before start for VLC (default 10, review)
  --pad-after SEC     seconds after end for VLC (default 20, review)
  --out FILE          output path (extract, audit, slim)
  --editor CMD        editor for review-abstract (default: gVim if installed, else Notepad)
  --against DIR       candidate pack directory (compare)
  --stem STEM         stem (or unique substring, e.g. ___625) to inspect side by side (compare)
  --genres FILE       genre taxonomy file (default genres.txt beside the exe, then data\genres.txt)
  --allow-remote      permit a non-loopback --endpoint (tags)
  --limit N           process at most N packs this run (tags)
  --threshold F       confidence below this is sorted into the review queue (tags-review, default 0.6)
  --allow-empty       allow a tags-review sheet with no rows
  --debug             print each raw model reply to stderr (tags)
`)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "sttpack: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return fmt.Errorf("no command given")
	}

	cmd := args[0]
	rest := args[1:]
	if cmd == "review" {
		return cmdReview(rest)
	}

	flags := parseFlags(rest)

	// Directory-level commands do not require a positional pack path.
	if cmd == "index" {
		return cmdIndex(flags)
	}
	if cmd == "review-abstract" {
		return cmdReviewAbstract(flags)
	}
	if cmd == "tags" {
		return cmdTags(flags)
	}
	if cmd == "tags-review" {
		return cmdTagsReview(flags)
	}
	if cmd == "mark-tags-reviewed" {
		return cmdMarkTagsReviewed(flags)
	}
	if cmd == "compare" {
		return cmdCompare(flags)
	}
	if cmd == "triage-sheet" {
		return cmdTriageSheet(flags)
	}
	if cmd == "corrections-sheet" {
		return cmdCorrectionsSheet(flags)
	}
	// Pull the pack path out: the first non-flag argument after the command.
	packPath := ""
	for _, a := range rest {
		if !strings.HasPrefix(a, "-") {
			packPath = a
			break
		}
	}
	if cmd == "ungrounded" {
		return cmdUngrounded(packPath, flags)
	}
	if cmd == "backfill-tags" {
		return cmdBackfillTags(flags)
	}
	if packPath == "" {
		usage()
		return fmt.Errorf("%s requires a pack file", cmd)
	}

	switch cmd {
	case "info":
		return cmdInfo(packPath)
	case "extract":
		return cmdExtract(packPath, flags)
	case "audit":
		return cmdAudit(packPath, flags)
	case "summary":
		return cmdSummary(packPath, flags)
	case "set-summary":
		return cmdSetSummary(packPath, flags)
	case "verify":
		return cmdVerify(packPath)
	case "recheck":
		return cmdRecheck(packPath, flags)
	case "fix-abstract":
		return cmdFixAbstract(packPath, flags)
	case "apply-corrections":
		return cmdApplyCorrections(packPath, flags)
	case "fix-transcript":
		return cmdFixTranscript(packPath, flags)
	case "mark-reviewed":
		return cmdMarkReviewed(packPath)
	case "slim":
		return cmdSlim(packPath, flags)
	default:
		usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

// parseFlags collects --key value pairs. Unknown flags are ignored so the
// command set can grow without breaking older invocations.
func parseFlags(args []string) map[string]string {
	flags := map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			continue
		}
		key := strings.TrimPrefix(a, "--")
		if eq := strings.Index(key, "="); eq >= 0 {
			flags[key[:eq]] = key[eq+1:]
			continue
		}
		if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
			flags[key] = args[i+1]
			i++
		} else {
			flags[key] = ""
		}
	}
	return flags
}

func cmdInfo(path string) error {
	p, err := pack.Load(path)
	if err != nil {
		return err
	}

	fmt.Printf("pack:        %s\n", path)
	fmt.Printf("schema:      %s\n", p.Schema)
	fmt.Printf("created:     %s\n", p.CreatedUTC)
	if p.UpdatedUTC != "" {
		fmt.Printf("updated:     %s\n", p.UpdatedUTC)
	}
	fmt.Printf("source:      %s\n", p.Source.File)
	if p.Source.AudioHash != "" {
		fmt.Printf("audio hash:  %s\n", p.Source.AudioHash)
	}
	fmt.Printf("duration:    %.1f s (%.1f min)\n",
		p.Source.DurationSeconds, p.Source.DurationSeconds/60)
	if p.Run.Truncated {
		fmt.Printf("truncated:   yes (%.0f–%.0f s of the source)\n",
			p.Run.StartOffsetSeconds, p.Run.StartOffsetSeconds+p.Run.AudioSeconds)
	}
	fmt.Printf("model:       %s\n", p.Model.Name)
	fmt.Printf("run:         %.1f s audio in %.1f s (%.2fx), %d threads\n",
		p.Run.AudioSeconds, p.Run.ElapsedSeconds, p.Run.RealtimeRatio, p.Run.Threads)
	fmt.Printf("segments:    %d\n", p.Statistics.Segments)
	fmt.Printf("words:       %d (%.1f wpm)\n",
		p.Statistics.Words, p.Statistics.WordsPerMinute)
	fmt.Printf("confidence:  mean %.3f, min %.3f, %d word tokens below %.2f\n",
		p.Statistics.MeanTokenConfidence, p.Statistics.MinTokenConfidence,
		p.Statistics.LowConfidenceTokens, p.Statistics.ConfidenceThreshold)
	if p.Audit.FlaggedCount != p.Statistics.LowConfidenceTokens {
		fmt.Printf("audit:       %d tokens flagged (all tokens, incl. punctuation)\n", p.Audit.FlaggedCount)
	}
	fmt.Printf("corrections: %d applied\n", p.Corrections.Total)

	if p.Summary != nil {
		state := "current"
		if p.IsSummaryStale() {
			state = "STALE (transcript has changed since it was written)"
		}
		fmt.Printf("summary:     %s\n", state)
		fmt.Printf("  model:     %s\n", p.Summary.Model)
		fmt.Printf("  prompt:    %s\n", p.Summary.PromptVersion)
		fmt.Printf("  generated: %s\n", p.Summary.GeneratedUTC)
		fmt.Printf("  abstract:  %s\n", oneLine(p.Summary.Abstract))
	} else {
		fmt.Printf("summary:     none\n")
	}

	if p.Tags != nil {
		code, name, conf, src := "", "", "", ""
		if p.Tags.Genre != nil {
			code = p.Tags.Genre.Code
			conf = fmt.Sprintf("%.2f", p.Tags.Genre.Confidence)
			src = p.Tags.Genre.Source
			if src == "" {
				src = "model"
			}
			if g, ok := genreNameLookup(code); ok {
				name = g
			} else {
				name = "?"
			}
		}
		fmt.Printf("tags:       genre %s %s (conf %s, source %s)\n", code, name, conf, src)
		fmt.Printf("            topics %d, people %d, works %d, scripture %d, ungrounded %d, prompt %s, reviewed %v\n",
			len(p.Tags.Topics), len(p.Tags.People), len(p.Tags.Works), len(p.Tags.Scripture),
			len(p.Tags.Ungrounded), p.Tags.PromptVersion, p.Tags.Reviewed)
		if len(p.Tags.Ungrounded) > 0 {
			fmt.Printf("            ungrounded: %s\n", strings.Join(p.Tags.Ungrounded, ", "))
		}
	} else {
		fmt.Println("tags:       none")
	}

	return nil
}

func cmdExtract(path string, flags map[string]string) error {
	p, err := pack.Load(path)
	if err != nil {
		return err
	}

	name := flags["format"]
	if name == "" {
		name = "text"
	}

	// --format all writes every derived artefact for this pack beside it
	// (or in --out as a directory): the six standard formats, the audit
	// report, the statistics record and the slim projection. Names carry no
	// model tag, matching the pack itself.
	if strings.EqualFold(name, "all") {
		return cmdExtractAll(path, p, flags)
	}

	out := flags["out"]
	if out == "" {
		return p.ExtractFormat(os.Stdout, name)
	}

	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	return p.ExtractFormat(f, name)
}

// extFor maps a format name to the file extension used beside the pack.
func extFor(name string) string {
	switch strings.ToLower(name) {
	case "text":
		return "txt"
	case "timestamp":
		return "timestamp.txt"
	case "markers":
		return "markers.txt"
	default:
		return name
	}
}

func cmdExtractAll(path string, p *pack.Pack, flags map[string]string) error {
	stem := strings.TrimSuffix(filepath.Base(path), ".stt.json")

	outDir := filepath.Dir(path)
	if d := flags["out"]; d != "" {
		if info, err := os.Stat(d); err == nil && !info.IsDir() {
			return fmt.Errorf("--out %q exists and is not a directory", d)
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
		outDir = d
	}

	if p.Run.Truncated {
		return fmt.Errorf("%s: partial run (run.truncated = true); use a single format for partial transcripts", stem)
	}

	// the slim needs the raw bytes exactly as stored, so stt_sha256 matches
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	written := []string{}
	for _, name := range []string{"text", "timestamp", "markers", "srt", "vtt", "json"} {
		target := filepath.Join(outDir, stem+"."+extFor(name))
		f, err := os.Create(target)
		if err != nil {
			return err
		}
		if err := p.ExtractFormat(f, name); err != nil {
			f.Close()
			return fmt.Errorf("%s: %w", filepath.Base(target), err)
		}
		if err := f.Close(); err != nil {
			return err
		}
		written = append(written, filepath.Base(target))
	}

	// audit report at the pack's own threshold
	target := filepath.Join(outDir, stem+".audit.txt")
	f, err := os.Create(target)
	if err != nil {
		return err
	}
	_, err = p.ExtractAudit(f, 0.0)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(target), err)
	}
	written = append(written, filepath.Base(target))

	// statistics: the same record as one line of the index, pretty-printed
	target = filepath.Join(outDir, stem+".stats.json")
	stats, err := json.MarshalIndent(indexLineFromPack(p), "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(target, append(stats, '\n'), 0o644); err != nil {
		return err
	}
	written = append(written, filepath.Base(target))

	// slim projection, identical to `sttpack slim`
	target = filepath.Join(outDir, stem+".slim.json")
	_, slimBytes, _, err := buildSlimFromBytes(raw)
	if err != nil {
		return fmt.Errorf("slim: %w", err)
	}
	if err := os.WriteFile(target, slimBytes, 0o644); err != nil {
		return err
	}
	written = append(written, filepath.Base(target))

	fmt.Printf("%s: wrote %d files to %s\n", stem, len(written), outDir)
	for _, w := range written {
		fmt.Printf("  %s\n", w)
	}
	return nil
}

func cmdAudit(path string, flags map[string]string) error {
	p, err := pack.Load(path)
	if err != nil {
		return err
	}

	threshold := 0.0
	if s := flags["threshold"]; s != "" {
		var v float64
		if _, err := fmt.Sscanf(s, "%g", &v); err != nil {
			return fmt.Errorf("bad --threshold %q", s)
		}
		threshold = v
	}

	out := flags["out"]
	if out == "" {
		_, err := p.ExtractAudit(os.Stdout, threshold)
		return err
	}

	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = p.ExtractAudit(f, threshold)
	return err
}

func cmdSummary(path string, flags map[string]string) error {
	p, err := pack.Load(path)
	if err != nil {
		return err
	}
	if p.Summary == nil {
		return fmt.Errorf("no summary attached to this pack")
	}

	if p.IsSummaryStale() {
		fmt.Fprintf(os.Stderr, "warning: this summary was written against an earlier transcript\n")
	}

	text := p.Summary.Abstract
	if out := flags["out"]; out != "" {
		return os.WriteFile(out, []byte(text), 0o644)
	}
	fmt.Println(text)
	return nil
}

func cmdSetSummary(path string, flags map[string]string) error {
	abstractFile := flags["abstract"]
	if abstractFile == "" {
		return fmt.Errorf("--abstract FILE is required")
	}

	data, err := os.ReadFile(abstractFile)
	if err != nil {
		return err
	}

	p, err := pack.Load(path)
	if err != nil {
		return err
	}

	p.SetSummary(pack.SummaryInfo{
		Abstract:      strings.TrimSpace(string(data)),
		Model:         flags["model"],
		PromptVersion: flags["prompt-version"],
		Reviewed:      false,
	})

	if err := pack.WriteAtomic(path, p); err != nil {
		return err
	}
	fmt.Printf("summary written to %s\n", path)
	return nil
}

// cmdVerify re-renders every format from the pack and confirms the pack's
// stored transcript text matches the segment list. It cannot compare against
// the original files, but it proves the pack is internally consistent.
func cmdVerify(path string) error {
	p, err := pack.Load(path)
	if err != nil {
		return err
	}

	problems := 0

	if p.Schema != pack.SchemaVersion {
		fmt.Printf("schema:      %s (expected %s)\n", p.Schema, pack.SchemaVersion)
		problems++
	}
	if p.Transcript.SegmentCount != len(p.Transcript.Segments) {
		fmt.Printf("segments:    %d declared, %d present\n",
			p.Transcript.SegmentCount, len(p.Transcript.Segments))
		problems++
	}
	if p.Statistics.Segments != len(p.Transcript.Segments) {
		fmt.Printf("statistics:  %d segments, transcript has %d\n",
			p.Statistics.Segments, len(p.Transcript.Segments))
		problems++
	}

	// The stored text must equal the text rendered from the segments.
	var rendered strings.Builder
	if err := pack.RenderSegments(&rendered, p.ToFormatSegments()); err != nil {
		return err
	}
	if rendered.String() != p.Transcript.Text {
		fmt.Println("text:        stored transcript text does not match the segment list")
		problems++
	}

	// Every format must render without error.
	for _, name := range []string{"text", "timestamp", "markers", "srt", "vtt", "json"} {
		var b strings.Builder
		if err := p.ExtractFormat(&b, name); err != nil {
			fmt.Printf("format %-10s FAILED: %v\n", name, err)
			problems++
			continue
		}
		fmt.Printf("format %-10s ok (%d bytes)\n", name, b.Len())
	}

	if problems == 0 {
		fmt.Println("verify:      pack is internally consistent")
		return nil
	}
	return fmt.Errorf("%d problem(s) found", problems)
}

// cmdRecheck recomputes the repetition analysis for a pack and rewrites the
// pack in place.
//
// This exists so a diagnostic added after a corpus was produced can be
// applied retrospectively: the segments are already in the pack, so no
// re-transcription is needed.
func cmdRecheck(path string, flags map[string]string) error {
	p, err := pack.Load(path)
	if err != nil {
		return err
	}

	n := pack.DefaultLoopN
	minCount := pack.DefaultLoopMinCount
	minDensity := pack.DefaultLoopMinDensity

	if s := flags["n"]; s != "" {
		fmt.Sscanf(s, "%d", &n)
	}
	if s := flags["min-count"]; s != "" {
		fmt.Sscanf(s, "%d", &minCount)
	}
	if s := flags["min-density"]; s != "" {
		fmt.Sscanf(s, "%g", &minDensity)
	}

	loop := pack.DetectLoops(p.ToFormatSegments(), n, minCount, minDensity)

	p.Statistics.LoopDensity = loop.Density
	p.Statistics.RepetitionSeconds = loop.RepetitionSeconds

	if loop.IsLoop() || len(loop.Spans) > 0 {
		lp := loop
		p.Loop = &lp
	} else {
		p.Loop = nil
	}

	if err := pack.WriteAtomic(path, p); err != nil {
		return err
	}

	status := "ok"
	if loop.IsLoop() {
		status = "LOOP"
	}
	fmt.Printf("%-8s density %5.1f%%  count %4d  %s\n",
		status, loop.Density*100, loop.Count, filepath.Base(path))
	for _, s := range loop.Spans {
		fmt.Printf("         %s - %s  (%.0fs, %.0f wpm, trigger %s)\n",
			formatClock(s.Start), formatClock(s.End),
			s.End-s.Start, s.WordsPerMin, s.Trigger)
	}
	return nil
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if len(s) > 120 {
		return s[:117] + "..."
	}
	return s
}

// formatClock renders seconds as HH:MM:SS.
func formatClock(seconds float64) string {
	total := int(seconds)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	return fmt.Sprintf("%d:%02d:%02d", h, m, s)
}

// cmdFixAbstract opens a pack's abstract in Notepad, saves any edits
// atomically, marks reviewed=true, and advances updated_utc via
// pack.WriteAtomic.
//
// The editor defaults to notepad.exe because it is present on every Windows
// machine. Use --editor for anything else, including a quoted path or a
// command with flags:  --editor "code --wait"
func cmdFixAbstract(path string, flags map[string]string) error {
	p, err := pack.Load(path)
	if err != nil {
		return err
	}
	if p.IsSummaryStale() {
		fmt.Fprintf(os.Stderr, "warning: this summary was written against an earlier transcript\n")
	}

	var cur pack.SummaryInfo
	if p.Summary != nil {
		cur = *p.Summary
	} else {
		cur.Model = "manual"
		cur.PromptVersion = "manual"
	}

	oldText := strings.TrimSpace(cur.Abstract)
	oldWords := len(strings.Fields(oldText))

	tmp, err := os.CreateTemp("", "sttpack-abstract-*.txt")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	header := fmt.Sprintf(
		"# Lecture: %s\n"+
			"# Model: %s  Prompt: %s  Words: %d  Reviewed: %v\r\n"+
			"# Edit the abstract below, save, and close the editor.\r\n"+
			"# Lines starting with '#' are ignored. Blank lines and hard wraps are joined into one paragraph.\r\n"+
			"# To cancel without changing the pack, close without editing, or delete all the text.\r\n\r\n%s\r\n",
		p.Source.File, cur.Model, cur.PromptVersion, oldWords, cur.Reviewed, wrapParagraph(oldText, 78),
	)
	if _, err := tmp.WriteString(header); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	editor := strings.TrimSpace(flags["editor"])
	if editor == "" {
		editor = "notepad.exe"
	}

	name, args := splitEditorCmd(editor)
	c := exec.Command(name, append(args, tmpPath)...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("editor %q failed: %w", editor, err)
	}

	raw, err := os.ReadFile(tmpPath)
	if err != nil {
		return err
	}
	edited := parseEditedAbstract(string(raw))
	if edited == "" {
		fmt.Println("cancelled (empty abstract); pack unchanged")
		return nil
	}
	if edited == oldText {
		fmt.Println("no changes; pack unchanged")
		return nil
	}

	cur.Abstract = edited
	cur.Reviewed = true
	cur.SourceTextSHA256 = p.Transcript.TextSHA256
	p.SetSummary(cur)

	if err := pack.WriteAtomic(path, p); err != nil {
		return err
	}

	fmt.Printf("abstract updated (%d -> %d words, reviewed=true, updated_utc=%s)\n",
		oldWords, len(strings.Fields(edited)), p.UpdatedUTC)
	return nil
}

// splitEditorCmd turns an editor specification into a program and its leading
// arguments. It understands a leading quoted path, an unquoted path that
// exists on disk (so "C:\Program Files\..." works), and a bare name followed
// by flags ("code --wait").
func splitEditorCmd(s string) (string, []string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "notepad.exe", nil
	}

	var name string
	var args []string

	switch {
	case strings.HasPrefix(s, `"`):
		if end := strings.Index(s[1:], `"`); end >= 0 {
			name = s[1 : end+1]
			args = strings.Fields(s[end+2:])
		} else {
			name = strings.Trim(s, `"`)
		}
	case fileExists(s):
		name = s
	default:
		parts := strings.Fields(s)
		name, args = parts[0], parts[1:]
	}

	// Supply blocking flags automatically for GUI editors that otherwise fork
	// immediately and return before you finish editing.
	base := strings.ToLower(filepath.Base(name))
	switch base {
	case "gvim", "gvim.exe":
		if !hasArg(args, "-f", "--nofork") {
			args = append(args, "-f")
		}
	case "code", "code.cmd", "code.exe":
		if !hasArg(args, "-w", "--wait") {
			args = append(args, "--wait")
		}
	}
	return name, args
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func hasArg(args []string, want ...string) bool {
	for _, a := range args {
		for _, w := range want {
			if a == w {
				return true
			}
		}
	}
	return false
}

func parseEditedAbstract(s string) string {
	s = strings.TrimPrefix(s, "\uFEFF") // strip a UTF-8 BOM if the editor adds one
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		lines = append(lines, t)
	}
	return strings.Join(lines, " ")
}

func wrapParagraph(s string, width int) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return ""
	}
	var lines []string
	line := words[0]
	for _, w := range words[1:] {
		if len(line)+1+len(w) > width {
			lines = append(lines, line)
			line = w
		} else {
			line += " " + w
		}
	}
	lines = append(lines, line)
	return strings.Join(lines, "\r\n")
}

// unused keeps the json import honest if the file is trimmed later.
var _ = json.Marshal
