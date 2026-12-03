package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mikebarb/stt/internal/pack"
	"github.com/mikebarb/stt/internal/summary"
)

type ungroundedRow struct {
	id   string
	term string
	file string
}

// cmdUngrounded reports every abstract holding a mid-sentence capitalised term
// that occurs in neither its transcript nor its source filename.
//
// This reads packs only. It makes no model calls, so it runs across a finished
// corpus in seconds and answers the question a reviewer actually asks: which
// names in these abstracts cannot be found in the recording?
func cmdUngrounded(path string, flags map[string]string) error {
	dir := path
	if d := flags["dir"]; d != "" {
		dir = d
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory; pass --dir", dir)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	var packs, withAbstract, flagged int
	var rows []ungroundedRow

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".stt.json") {
			continue
		}
		p, err := pack.Load(filepath.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		packs++
		if p.Summary == nil || p.Summary.Abstract == "" {
			continue
		}
		withAbstract++

		terms := summary.UngroundedTerms(p.Summary.Abstract, p.Transcript.Text, p.Source.File)
		if len(terms) == 0 {
			continue
		}
		flagged++

		id := sourceID(p.Source.File)
		if id == "" {
			id = "?"
		}

		fmt.Printf("%s\n    %s\n", p.Source.File, strings.Join(terms, ", "))
		for _, t := range terms {
			rows = append(rows, ungroundedRow{id: id, term: t, file: p.Source.File})
		}
	}

	if out := flags["csv"]; out != "" {
		var b strings.Builder
		b.WriteString("id,term,file\n")
		for _, r := range rows {
			fmt.Fprintf(&b, "%s,%q,%q\n", r.id, r.term, r.file)
		}
		if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
			return err
		}
		fmt.Printf("wrote %s (%d term(s))\n", out, len(rows))
	}

	fmt.Printf("\npacks=%d with-abstract=%d flagged=%d terms=%d\n",
		packs, withAbstract, flagged, len(rows))
	return nil
}

// sourceID extracts the catalogue number from a filename such as
// "... - Dick Keyes___63.mp3". Returns "" when there is none.
func sourceID(name string) string {
	i := strings.LastIndex(name, "___")
	if i < 0 {
		return ""
	}
	rest := name[i+3:]
	for j, r := range rest {
		if r < '0' || r > '9' {
			if j == 0 {
				return ""
			}
			return rest[:j]
		}
	}
	return rest
}
