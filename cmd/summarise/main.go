// Command summarise writes catalogue abstracts into verified stt packs using a
// local llama.cpp server. Nothing leaves the machine unless -allow-remote is
// passed explicitly.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mikebarb/stt/internal/pack"
	"github.com/mikebarb/stt/internal/summary"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("summarise: %v", err)
	}
}

func run() error {
	var (
		dir                = flag.String("dir", "", "directory of .stt.json packs to summarise")
		single             = flag.String("pack", "", "summarise a single .stt.json pack")
		model              = flag.String("model", "qwen2.5-3b-instruct", "model name sent to the server and stored in the pack")
		endpoint           = flag.String("endpoint", summary.DefaultEndpoint, "llama-server base URL")
		allowRemote        = flag.Bool("allow-remote", false, "permit a non-loopback endpoint")
		force              = flag.Bool("force", false, "regenerate abstracts that are present and fresh")
		reviewOut          = flag.String("review-out", "", "append each abstract to this markdown file for review")
		chunkWords         = flag.Int("chunk-words", summary.DefaultChunkWords, "words per map chunk")
		overlapWords       = flag.Int("overlap-words", summary.DefaultOverlapWords, "words repeated between chunks")
		temperature        = flag.Float64("temperature", summary.DefaultTemperature, "sampling temperature")
		seed               = flag.Int("seed", summary.DefaultSeed, "sampling seed")
		maxTokens          = flag.Int("max-tokens", summary.DefaultMaxTokens, "max tokens for the final abstract")
		timeout            = flag.Duration("timeout", 20*time.Minute, "per-request timeout")
		quiet              = flag.Bool("q", false, "suppress progress output")
		upgrade            = flag.Bool("upgrade", false, "regenerate abstracts whose prompt_version differs from the current one")
		regenerateReviewed = flag.Bool("regenerate-reviewed", false, "overwrite abstracts that have been reviewed by a person")
		queue              = flag.String("queue", "", "drain a regeneration queue written by sttpack review-abstract (packs live beside the queue's out\\ folder)")
	)
	flag.Parse()

	nModes := 0
	for _, on := range []bool{*dir != "", *single != "", *queue != ""} {
		if on {
			nModes++
		}
	}
	if nModes != 1 {
		return fmt.Errorf("pass exactly one of -dir, -pack or -queue")
	}

	if err := summary.ValidateEndpoint(*endpoint, *allowRemote); err != nil {
		return err
	}

	paths, queued, err := collect(*dir, *single, *queue)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		if *queue != "" {
			return fmt.Errorf("queue %s has no regen lines (hold lines are kept but not run)", *queue)
		}
		return fmt.Errorf("no .stt.json packs found")
	}

	client := summary.NewClient(*endpoint, *model, *temperature, *seed, *timeout)
	ctx := context.Background()

	healthCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := client.Health(healthCtx); err != nil {
		return err
	}

	cfg := summary.Config{
		Model:        *model,
		ChunkWords:   *chunkWords,
		OverlapWords: *overlapWords,
		MaxTokens:    *maxTokens,
	}

	if !*quiet {
		log.Printf("summarise: model=%s endpoint=%s packs=%d chunk=%d overlap=%d",
			*model, *endpoint, len(paths), *chunkWords, *overlapWords)
	}

	var done, skipped, failed int
	started := time.Now()

	for _, path := range paths {
		base := filepath.Base(path)
		stem := strings.TrimSuffix(base, ".stt.json")

		p, err := pack.Load(path)
		if err != nil {
			log.Printf("error %s: %v", base, err)
			failed++
			continue
		}

		currentVer := fmt.Sprintf("%s@%d", summary.PromptVersion, *chunkWords)

		if !*force {
			state := p.SummaryState()

			// A reviewed abstract is never overwritten automatically. A person
			// signed it off, and the transcript changing afterwards does not
			// withdraw that approval; it only means the two may now disagree,
			// which is the reviewer's call to make.
			if state == pack.SummaryReviewed && !*regenerateReviewed && !queued[stem] {
				if !*quiet {
					log.Printf("skip %s: abstract is reviewed and the transcript has changed since; "+
						"run fix-abstract to re-sync it, or pass -regenerate-reviewed to overwrite", base)
				}
				skipped++
				continue
			}

			// A reviewed abstract may only reach here with -regenerate-reviewed,
			// in which case it is treated as needing regeneration.
			fresh := state == pack.SummaryFresh
			if fresh && (!*upgrade || p.Summary.PromptVersion == currentVer) {
				skipped++
				continue
			}
		}

		if !*quiet {
			log.Printf("start %s", base)
		}

		out, err := summary.Summarise(ctx, client, path, cfg)
		if err != nil {
			log.Printf("error %s: %v", base, err)
			failed++
			continue
		}

		p.SetSummary(pack.SummaryInfo{
			Abstract:        out.Abstract,
			Model:           out.Model,
			PromptVersion:   out.PromptVersion,
			UngroundedTerms: out.UngroundedTerms,
		})
		if err := pack.WriteAtomic(path, p); err != nil {
			log.Printf("error %s: %v", base, err)
			failed++
			continue
		}

		if len(out.UngroundedTerms) > 0 {
			log.Printf("WARNING %s: %d ungrounded term(s) - review before publication: %s",
				base, len(out.UngroundedTerms), strings.Join(out.UngroundedTerms, ", "))
		}

		if *reviewOut != "" {
			if err := appendReview(*reviewOut, p, out); err != nil {
				log.Printf("warning %s: review sheet: %v", base, err)
			}
		}

		done++
		if *queue != "" {
			// Satisfied: drop this pack's lines from the queue. Hold lines
			// for other packs, failures and missing packs stay for the next run.
			if err := removeQueueLine(*queue, stem); err != nil {
				log.Printf("warning %s: queue: %v", base, err)
			}
		}
		if !*quiet {
			note := ""
			if out.Report.ExcludedSpans > 0 {
				note = fmt.Sprintf(", %d span(s) excised (%s)",
					out.Report.ExcludedSpans, dur(out.Report.ExcludedSeconds))
			}
			if out.Report.Truncated {
				note += ", WARNING: output may be short or truncated"
			}
			log.Printf("done %s: %d call(s), %d words%s, abstract %d words, %s",
				base, out.Report.Calls, out.Report.CleanedWords, note,
				len(strings.Fields(out.Abstract)), out.Report.Elapsed.Round(time.Second))
		}
	}

	if *queue != "" {
		remaining, err := readQueue(*queue)
		if err == nil {
			regenLeft, holdLeft := 0, 0
			for _, l := range remaining {
				if l.Action == "regen" {
					regenLeft++
				} else {
					holdLeft++
				}
			}
			log.Printf("queue drained: %d regenerated, %d still queued (missing or failed), %d on hold",
				done, regenLeft, holdLeft)
		}
	}

	log.Printf("summarise complete: %d done, %d skipped, %d failed, total %s",
		done, skipped, failed, time.Since(started).Round(time.Second))

	if failed > 0 {
		return fmt.Errorf("%d pack(s) failed", failed)
	}
	return nil
}

// collect builds the pack list for one run. In queue mode the paths come from
// the "regen" lines of the queue file (packs live in the folder above out\),
// and queued[stem] is true so the reviewed guard can be bypassed for those
// packs alone.
func collect(dir, single, queueFile string) (paths []string, queued map[string]bool, err error) {
	queued = map[string]bool{}
	if single != "" {
		return []string{single}, queued, nil
	}
	if queueFile != "" {
		dir = filepath.Dir(filepath.Dir(queueFile)) // <dir>\out\summarise-queue.txt -> <dir>
		lines, err := readQueue(queueFile)
		if err != nil {
			return nil, nil, err
		}
		for _, l := range lines {
			if l.Action != "regen" {
				continue
			}
			path := filepath.Join(dir, l.Stem+".stt.json")
			if !queued[l.Stem] {
				paths = append(paths, path)
			}
			queued[l.Stem] = true
		}
		sort.Strings(paths)
		return paths, queued, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".stt.json") {
			continue
		}
		paths = append(paths, filepath.Join(dir, e.Name()))
	}
	sort.Strings(paths)
	return paths, queued, nil
}

// queueLine is one record of the regeneration queue:
//
//	<utc> <stem> <reason> <regen|hold>
type queueLine struct {
	UTC    string
	Stem   string
	Reason string
	Action string
}

func readQueue(path string) ([]queueLine, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []queueLine
	for _, raw := range strings.Split(string(data), "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		f := strings.Fields(raw)
		if len(f) < 4 {
			continue // blank or malformed lines are ignored, not fatal
		}
		out = append(out, queueLine{
			UTC:    f[0],
			Stem:   strings.Join(f[1:len(f)-2], " "),
			Reason: f[len(f)-2],
			Action: f[len(f)-1],
		})
	}
	return out, nil
}

func appendReview(path string, p *pack.Pack, out summary.Output) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = fmt.Fprintf(f, "## %s\n\n*%s / %s — %d words, %d chunk(s), %d call(s)*\n\n%s\n\n---\n\n",
		p.Source.File, out.Model, out.PromptVersion,
		len(strings.Fields(out.Abstract)), out.Report.Chunks, out.Report.Calls,
		out.Abstract)
	return err
}

func dur(seconds float64) string {
	t := int(seconds)
	return fmt.Sprintf("%dm%02ds", t/60, t%60)
}

// removeQueueLine rewrites the queue without any line for stem, atomically.
func removeQueueLine(path, stem string) error {
	lines, err := readQueue(path)
	if err != nil {
		return err
	}
	var keep []string
	for _, l := range lines {
		if l.Stem == stem {
			continue
		}
		keep = append(keep, strings.Join([]string{l.UTC, l.Stem, l.Reason, l.Action}, " "))
	}
	tmp := path + ".tmp"
	data := []byte(strings.Join(keep, "\n") + "\n")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
