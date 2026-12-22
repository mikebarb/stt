package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mikebarb/stt/internal/pack"
	"github.com/mikebarb/stt/internal/summary"
)

// errQuitPass stops a review-abstract pass at the administrator's request.
var errQuitPass = errors.New("quit pass")

// cmdReviewAbstract walks a directory in filename order and opens each
// pending abstract in the editor with the ungrounded-terms header block.
// Packs without an abstract are listed with a warning and skipped.
// --all also visits reviewed packs; the default is pending only.
func cmdReviewAbstract(flags map[string]string) error {
	dir := flags["dir"]
	packPath := flags["pack"]
	if (dir == "") == (packPath == "") {
		return fmt.Errorf("pass exactly one of --dir or --pack")
	}
	if packPath != "" {
		return reviewAbstractOne(packPath, flags)
	}
	_, all := flags["all"]

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".stt.json") {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return fmt.Errorf("no .stt.json packs in %s", dir)
	}

	done, skipped, noAbstract := 0, 0, 0
	for _, path := range paths {
		p, err := pack.Load(path)
		if err != nil {
			fmt.Printf("ERROR %s: %v\n", filepath.Base(path), err)
			continue
		}
		if p.Summary == nil || strings.TrimSpace(p.Summary.Abstract) == "" {
			noAbstract++
			fmt.Printf("WARNING no abstract: %s (run summarise.exe; not part of this pass)\n", filepath.Base(path))
			continue
		}
		if p.IsReviewed() && !all {
			skipped++
			continue
		}
		fmt.Printf("\n%s  words %d  reviewed: %v\n", filepath.Base(path),
			len(strings.Fields(p.Summary.Abstract)), p.IsReviewed())
		if err := reviewAbstractOne(path, flags); err != nil {
			if errors.Is(err, errQuitPass) {
				fmt.Printf("pass stopped: %d visited, %d already reviewed, %d without abstract\n",
					done, skipped, noAbstract)
				return nil
			}
			fmt.Printf("ERROR %s: %v\n", filepath.Base(path), err)
			continue
		}
		done++
	}
	fmt.Printf("pass complete: %d visited, %d already reviewed, %d without abstract\n",
		done, skipped, noAbstract)
	return nil
}

// reviewAbstractOne runs the edit-prompt loop for one pack.
func reviewAbstractOne(packPath string, flags map[string]string) error {
	p, err := pack.Load(packPath)
	if err != nil {
		return err
	}
	if p.Summary == nil || strings.TrimSpace(p.Summary.Abstract) == "" {
		return fmt.Errorf("%s has no abstract; run summarise.exe first", filepath.Base(packPath))
	}
	editor := strings.TrimSpace(flags["editor"])
	if editor == "" {
		editor = defaultReviewEditor()
	}

	terms := summary.UngroundedTerms(p.Summary.Abstract, p.Transcript.Text, p.Source.File)
	state := "current"
	if p.IsSummaryStale() {
		state = "STALE (transcript edited since this abstract was written)"
	}

	oldText := strings.TrimSpace(p.Summary.Abstract)
	tmp, err := os.CreateTemp("", "sttpack-abstract-*.txt")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	trContent, headerLines := renderEditFile(p, filepath.Base(packPath), 0)
	trTmp, err := os.CreateTemp("", "sttpack-abstract-transcript-*.txt")
	if err != nil {
		return err
	}
	trPath := trTmp.Name()
	defer os.Remove(trPath)
	if err := os.WriteFile(trPath, []byte(trContent), 0o644); err != nil {
		return err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Abstract: %s   reviewed: %v   state: %s\r\n",
		strings.TrimSuffix(filepath.Base(packPath), ".stt.json"), p.IsReviewed(), state)
	fmt.Fprintf(&b, "# Ungrounded terms (capitalised words in the abstract absent from the transcript and title): %d\r\n", len(terms))
	for _, t := range terms {
		fmt.Fprintf(&b, "#   %s\r\n", t)
	}
	b.WriteString("# Edit the abstract below. Lines starting with '#' are ignored; blank lines and hard\r\n" +
		"# wraps are joined into one paragraph. Save and close to continue; close without saving to cancel.\r\n#\r\n")
	b.WriteString(wrapParagraph(oldText, 78))
	b.WriteString("\r\n")
	if _, err := tmp.WriteString(b.String()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	reader := bufio.NewReader(os.Stdin)
	for {
		// One gVim session: abstract left, transcript right.
		target := headerLines + firstTermOffset(p, terms)
		if err := openAbstractSplit(editor, tmpPath, trPath, target, terms); err != nil {
			return err
		}
		// Transcript edits are confirmed first; 'e' reopens the same split.
		if err := applyTranscriptEdits(p, packPath, trPath, reader); err != nil {
			if errors.Is(err, errReopen) {
				continue
			}
			return err
		}
		// The transcript may have changed; reload before judging the abstract.
		p, err = pack.Load(packPath)
		if err != nil {
			return err
		}
		if err := refreshTranscriptTemp(p, packPath, trPath); err != nil {
			return err
		}

		raw, err := os.ReadFile(tmpPath)
		if err != nil {
			return err
		}
		newText := abstractFromBody(string(raw))
		if newText == "" {
			fmt.Println("abstract is empty; keeping the existing one")
			newText = oldText
		}
		changed := newText != oldText
		if changed {
			fmt.Printf("abstract edited: %d -> %d words\n",
				len(strings.Fields(oldText)), len(strings.Fields(newText)))
		} else {
			fmt.Println("no change to the abstract")
		}
		if p.IsSummaryStale() {
			fmt.Println("note: the transcript has changed since this abstract was written")
		}

		fmt.Print("[y]es sign off / [N]o keep unreviewed / [e]dit again / [s]kip / [q]uit pass: ")
		switch readAnswer(reader) {
		case "e", "edit":
			continue
		case "s", "skip":
			fmt.Println("skipped; pack unchanged")
			return nil
		case "q", "quit":
			return errQuitPass
		case "y", "yes":
			if err := writeAbstractDecision(p, packPath, newText, true); err != nil {
				return err
			}
			fmt.Printf("signed off (%d words, reviewed=true)\n", len(strings.Fields(newText)))
			return cmdVerify(packPath)
		default: // n, no, or empty: keep unreviewed
			if changed {
				if err := writeAbstractDecision(p, packPath, newText, false); err != nil {
					return err
				}
				fmt.Println("abstract updated (not yet signed off)")
				return cmdVerify(packPath)
			}
			fmt.Println("left as is; pack unchanged")
			return nil
		}
	}
}

func firstTermOffset(p *pack.Pack, terms []string) int {
	if len(terms) == 0 {
		return 1
	}
	for i := range p.Transcript.Segments {
		if strings.Contains(strings.ToLower(p.Transcript.Segments[i].Text), strings.ToLower(terms[0])) {
			return i + 1
		}
	}
	return 1
}

// writeAbstractDecision attaches the (possibly edited) abstract. On sign-off
// it also sets reviewed and re-syncs the transcript hash, so the guard protects
// it from later regeneration.
func writeAbstractDecision(p *pack.Pack, packPath, newText string, reviewed bool) error {
	cur := *p.Summary
	cur.Abstract = newText
	cur.UngroundedTerms = summary.UngroundedTerms(newText, p.Transcript.Text, p.Source.File)
	if reviewed {
		cur.Reviewed = true
		cur.SourceTextSHA256 = p.Transcript.TextSHA256
	}
	p.SetSummary(cur)
	return pack.WriteAtomic(packPath, p)
}

var errReopen = errors.New("reopen editor")

// refreshTranscriptTemp rewrites the transcript temp file from the pack's
// current state (after an applied or discarded edit).
func refreshTranscriptTemp(p *pack.Pack, packPath, trPath string) error {
	content, _ := renderEditFile(p, filepath.Base(packPath), 0)
	return os.WriteFile(trPath, []byte(content), 0o644)
}

// applyTranscriptEdits reads the transcript temp file after the editor
// closes and, if segments changed, runs the same confirm-and-write path as
// `review`. Returns errReopen when the administrator chose to go back.
func applyTranscriptEdits(p *pack.Pack, packPath, trPath string, reader *bufio.Reader) error {
	raw, err := os.ReadFile(trPath)
	if err != nil {
		return err
	}
	newTexts, _, err := parseEditFile(string(raw), len(p.Transcript.Segments))
	if err != nil {
		fmt.Fprintf(os.Stderr, "\ntranscript edit error: %v\n", err)
		fmt.Print("Fix in editor or discard the edit? [e]dit again / [d]iscard (default e): ")
		if ans := readAnswer(reader); ans == "d" || ans == "discard" {
			return refreshTranscriptTemp(p, packPath, trPath)
		}
		return errReopen
	}
	edits := computeEdits(p.Transcript.Segments, newTexts)
	if len(edits) == 0 {
		return nil
	}
	trial, _, err := applyReviewChanges(p, edits, markChange{})
	if err != nil {
		return fmt.Errorf("refresh trial pack: %w", err)
	}
	fmt.Printf("\n%d transcript segment(s) changed:\n", len(edits))
	for _, ed := range edits {
		fmt.Printf("  seg %4d (%s): %q -> %q\n", ed.idx, fmtMinSec(ed.start), ed.from, ed.to)
	}
	fmt.Printf("Apply transcript edits? [y]es / [N]o / [e]dit again: ")
	switch readAnswer(reader) {
	case "y", "yes":
		if err := pack.WriteAtomic(packPath, trial); err != nil {
			return err
		}
		if mk := strings.TrimSuffix(packPath, ".stt.json") + ".markers.txt"; fileExists(mk) {
			_ = os.Remove(mk)
		}
		if trial.IsSummaryStale() && trial.Summary != nil {
			if err := askQueueRegen(packPath, len(edits), reader); err != nil {
				return err
			}
		}
		return cmdVerify(packPath)
	case "e", "edit":
		return errReopen
	default:
		fmt.Println("transcript edits discarded")
		return refreshTranscriptTemp(p, packPath, trPath)
	}
}

// writeVimTermsScript writes a vimscript that highlights the ungrounded terms.
// Returns "" when there is nothing to highlight.
func writeVimTermsScript(terms []string) (string, error) {
	if len(terms) == 0 {
		return "", nil
	}
	f, err := os.CreateTemp("", "sttpack-terms-*.vim")
	if err != nil {
		return "", err
	}
	defer f.Close()
	fmt.Fprintln(f, "highlight STTTerm cterm=bold ctermbg=53 ctermfg=15 guibg=#5f005f guifg=#ffffff")
	for _, t := range terms {
		pat := strings.ReplaceAll(t, `\`, `\\`)
		fmt.Fprintf(f, "windo call matchadd('STTTerm', '\\V%s', 102)\n", pat)
	}
	return f.Name(), nil
}

// abstractFromBody joins the edited file into one paragraph, skipping the
// '#' header block and blank lines.
func abstractFromBody(content string) string {
	var parts []string
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts = append(parts, line)
	}
	return strings.Join(parts, " ")
}

// openAbstractSplit opens the abstract (left) and the rendered transcript
// (right) in one gVim session. The transcript window carries the review
// markers and the ungrounded terms are highlighted in both windows.
// Other editors open the two files in sequence.
func openAbstractSplit(editor, abstractPath, transcriptPath string, targetLine int, terms []string) error {
	name, args := splitEditorCmd(editor)
	base := strings.ToLower(filepath.Base(name))
	switch base {
	case "gvim", "gvim.exe", "vim", "vim.exe", "nvim", "nvim.exe":
		if vimScript, err := writeVimReviewScript(targetLine, terms); err == nil {
			defer os.Remove(vimScript)
			args = append(args, "-c", "source "+filepath.ToSlash(vimScript))
		}
		args = append(args, "-O", abstractPath, transcriptPath)
		cmd := exec.Command(name, args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	default:
		if err := runReviewEditorWith(editor, abstractPath, 1, ""); err != nil {
			return err
		}
		return runReviewEditorWith(editor, transcriptPath, targetLine, "")
	}
}

// writeVimReviewScript writes a single vimscript that highlights, in every
// window, the review exclusion markers (-M/-L/-!), the ungrounded terms and
// the target line. Matches are window-local, so the script re-applies them
// on VimEnter, after the command-line split has created both windows.
func writeVimReviewScript(targetLine int, terms []string) (string, error) {
	f, err := os.CreateTemp("", "sttpack-review-*.vim")
	if err != nil {
		return "", err
	}
	defer f.Close()

	var b strings.Builder
	b.WriteString("let g:stt_hlt_loaded = 1\n")
	b.WriteString(`highlight STTLoop     cterm=bold ctermbg=52 ctermfg=15 guibg=#5f0000 guifg=#ffffff
highlight STTMusic    ctermbg=24 ctermfg=15 guibg=#005f87 guifg=#ffffff
highlight STTLaughter ctermbg=94 ctermfg=0  guibg=#af8700 guifg=#000000
highlight STTTarget   cterm=bold,reverse
highlight STTTerm    cterm=bold ctermbg=53 ctermfg=15 guibg=#5f005f guifg=#ffffff
function! STTApplyMatches()
  windo call matchadd('STTLoop', '^-!.*', 101)
  windo call matchadd('STTMusic', '^-M\[.*', 101)
  windo call matchadd('STTLaughter', '^-L\[.*', 101)
`)
	for _, t := range terms {
		pat := strings.ReplaceAll(t, `\`, `\\`)
		fmt.Fprintf(&b, "  windo call matchadd('STTTerm', '\\V%s', 102)\n", pat)
	}
	fmt.Fprintf(&b, `endfunction
augroup STTReview
  autocmd!
  autocmd VimEnter * call STTApplyMatches()
  autocmd BufWinEnter * call STTApplyMatches()
augroup END
call matchaddpos('STTTarget', [[%d]], 101)
`, targetLine)
	if _, err := f.WriteString(b.String()); err != nil {
		return "", err
	}
	return f.Name(), nil
}

// queuePath returns the regeneration queue for the folder holding packPath.
func queuePath(packPath string) string {
	return filepath.Join(filepath.Dir(packPath), "out", "summarise-queue.txt")
}

// appendQueue records a regeneration decision for one pack. action is "regen"
// or "hold"; reason records what triggered the question. The summariser drains
// only "regen" lines; "hold" is kept as the record of a declined decision.
func appendQueue(packPath, reason, action string) error {
	q := queuePath(packPath)
	if err := os.MkdirAll(filepath.Dir(q), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(q, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	stem := strings.TrimSuffix(filepath.Base(packPath), ".stt.json")
	_, err = fmt.Fprintf(f, "%s %s %s %s\n",
		time.Now().UTC().Format("20060102T150405Z"), stem, reason, action)
	return err
}

// askQueueRegen is asked after a transcript edit has been applied: the
// abstract no longer matches the transcript, and the decision to regenerate
// is made now, while the context is on screen, but runs later against the
// summariser. Default is yes.
func askQueueRegen(packPath string, nEdits int, reader *bufio.Reader) error {
	fmt.Printf("\ntranscript changed (%d segment(s)).\n", nEdits)
	fmt.Println("The abstract no longer matches the transcript exactly.")
	fmt.Print("Regenerate the abstract at the next summariser run? [Y]es / [n]o, keep it as approved / [l]ater: ")
	switch readAnswer(reader) {
	case "", "y", "yes":
		if err := appendQueue(packPath, "transcript-edit", "regen"); err != nil {
			return err
		}
		fmt.Printf("queued for regeneration (nothing has run): %s\n", queuePath(packPath))
	case "n", "no":
		if err := appendQueue(packPath, "transcript-edit", "hold"); err != nil {
			return err
		}
		fmt.Println("recorded: keep the approved abstract; not queued")
	default: // later
		fmt.Println("not queued; the abstract stays stale until you decide")
	}
	return nil
}
