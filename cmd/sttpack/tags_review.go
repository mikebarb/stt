package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mikebarb/stt/internal/pack"
	taglib "github.com/mikebarb/stt/internal/tags"
)

type tagsSheetRow struct {
	File         string
	GenreCode    string
	GenreName    string
	Confidence   string
	Alternative  string
	Reason       string
	LibraryGenre string
	Agrees       string
	Ungrounded   string
	Reviewed     string
	Status       string
	Note         string
}

func cmdTagsReview(flags map[string]string) error {
	dir := tagsStr(flags, "dir")
	if dir == "" {
		return fmt.Errorf("--dir DIR is required")
	}
	genrePath, err := tagsResolveGenresPath(tagsStr(flags, "genres"))
	if err != nil {
		return err
	}
	genres, err := taglib.LoadGenres(genrePath)
	if err != nil {
		return err
	}
	idx := taglib.GenreIndex(genres)

	threshold := 0.6
	if v := tagsStr(flags, "threshold"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return fmt.Errorf("--threshold: %w", err)
		}
		threshold = f
	}
	out := tagsStr(flags, "csv")
	if out == "" {
		out = filepath.Join(dir, "out", "tags-review.csv")
	}
	allowEmpty := tagsBool(flags, "allow-empty")

	libPath := filepath.Join(dir, "out", "library-genres.csv")
	lib, libErr := loadLibraryGenres(libPath)
	switch {
	case libErr != nil:
		fmt.Printf("library genres: not loaded from %s (%v)\n", libPath, libErr)
	case len(lib) == 0:
		fmt.Printf("library genres: %s has no usable rows\n", libPath)
	default:
		fmt.Printf("library genres: %d row(s) loaded\n", len(lib)/2)
	}

	old, oldOrder := readTagsSheet(out)
	var rows []tagsSheetRow
	seen := map[string]bool{}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".stt.json") {
			continue
		}
		p, err := pack.Load(filepath.Join(dir, e.Name()))
		if err != nil {
			fmt.Printf("warning %s: %v\n", e.Name(), err)
			continue
		}
		if p.Tags == nil {
			continue
		}
		file := p.Source.File
		if file == "" {
			file = strings.TrimSuffix(e.Name(), ".stt.json") + ".mp3"
		}
		row := tagsSheetRow{File: file}
		if p.Tags.Genre != nil {
			row.GenreCode = p.Tags.Genre.Code
			row.Confidence = fmt.Sprintf("%.2f", p.Tags.Genre.Confidence)
			row.Alternative = p.Tags.Genre.Alternative
			row.Reason = p.Tags.Genre.Reason
			if g, ok := idx[row.GenreCode]; ok {
				row.GenreName = g.Name
			} else {
				row.GenreName = "?"
			}
		} else {
			row.GenreName = "?"
		}
		row.LibraryGenre = libraryFor(lib, file)
		row.Agrees = genreAgreement(row.GenreCode, genreCodeFromLibrary(row.LibraryGenre))
		row.Ungrounded = strings.Join(p.Tags.Ungrounded, "; ")
		if p.Tags.Reviewed {
			row.Reviewed = "yes"
		} else {
			row.Reviewed = "no"
		}
		if prev, ok := old[file]; ok {
			row.Status = prev.Status
			row.Note = prev.Note
		}
		rows = append(rows, row)
		seen[file] = true
	}
	for _, f := range oldOrder {
		if seen[f] {
			continue
		}
		r := old[f]
		if strings.TrimSpace(r.Status) == "" {
			r.Status = "removed"
		}
		rows = append(rows, r)
	}

	if len(rows) == 0 && !allowEmpty {
		return fmt.Errorf("no tagged packs in %s (pass --allow-empty to write an empty sheet)", dir)
	}

	rank := func(r tagsSheetRow) int {
		if r.GenreCode == "" {
			return 0
		}
		if _, ok := idx[r.GenreCode]; !ok {
			return 0
		}
		if r.Agrees == "no" {
			return 1
		}
		if r.Agrees == "family" {
			return 2
		}
		conf, _ := strconv.ParseFloat(r.Confidence, 64)
		if conf == 0 {
			return 3
		}
		if conf < threshold {
			return 4
		}
		if r.GenreCode == "11h" {
			return 5
		}
		return 6
	}

	sort.SliceStable(rows, func(i, j int) bool {
		ri, rj := rank(rows[i]), rank(rows[j])
		if ri != rj {
			return ri < rj
		}
		ci, _ := strconv.ParseFloat(rows[i].Confidence, 64)
		cj, _ := strconv.ParseFloat(rows[j].Confidence, 64)
		if ci != cj {
			return ci < cj
		}
		return rows[i].File < rows[j].File
	})

	if len(oldOrder) > 0 {
		bdir := filepath.Join(filepath.Dir(out), "tags-backups")
		if os.MkdirAll(bdir, 0o755) == nil {
			bpath := filepath.Join(bdir, "tags-review-"+time.Now().Format("20060102-150405")+".csv")
			if data, err := os.ReadFile(out); err == nil {
				_ = os.WriteFile(bpath, data, 0o644)
			}
		}
	}

	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	if err := writeTagsSheet(out, rows); err != nil {
		return err
	}

	unknown, low, catch, agree, family, disagree, noLib := 0, 0, 0, 0, 0, 0, 0
	var mismatches []string
	for _, r := range rows {
		switch rank(r) {
		case 0:
			unknown++
		case 4:
			low++
		case 5:
			catch++
		}
		switch r.Agrees {
		case "yes":
			agree++
		case "family":
			family++
			mismatches = append(mismatches, fmt.Sprintf("%s: model %s library %s", r.File, r.GenreCode, genreCodeFromLibrary(r.LibraryGenre)))
		case "no":
			disagree++
			mismatches = append(mismatches, fmt.Sprintf("%s: model %s library %s", r.File, r.GenreCode, genreCodeFromLibrary(r.LibraryGenre)))
		default:
			noLib++
		}
	}
	fmt.Printf("tags-review: %d row(s) (unknown %d, low-confidence %d, catchall 11h %d, threshold %.2f)\n",
		len(rows), unknown, low, catch, threshold)
	if len(lib) > 0 {
		fmt.Printf("agreement  : %d exact, %d same-family, %d disagree, %d without library genre\n",
			agree, family, disagree, noLib)
		if len(mismatches) > 0 {
			if len(mismatches) > 20 {
				mismatches = mismatches[:20]
			}
			fmt.Println("mismatches (first 20):")
			for _, m := range mismatches {
				fmt.Println("  " + m)
			}
		}
	}
	fmt.Printf("report     : %s\n", out)
	return nil
}

// loadLibraryGenres reads out\library-genres.csv (file,library_genre) and keys
// it on the lower-cased filename with and without the .mp3 suffix.
func loadLibraryGenres(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) < 2 {
		return nil, fmt.Errorf("only %d line(s)", len(lines))
	}
	header := parseCsvLine(strings.TrimPrefix(lines[0], "\ufeff"))
	colFile, colGenre := -1, -1
	for i, h := range header {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "file":
			colFile = i
		case "library_genre":
			colGenre = i
		}
	}
	if colFile < 0 || colGenre < 0 {
		return nil, fmt.Errorf("header %q has no file/library_genre columns", strings.Join(header, ","))
	}
	m := map[string]string{}
	for _, ln := range lines[1:] {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		row := parseCsvLine(ln)
		if colFile >= len(row) || colGenre >= len(row) {
			continue
		}
		g := strings.TrimSpace(row[colGenre])
		if g == "" {
			continue
		}
		name := strings.TrimSpace(row[colFile])
		m[strings.ToLower(name)] = g
		m[strings.ToLower(strings.TrimSuffix(name, ".mp3"))] = g
	}
	return m, nil
}

// parseCsvLine splits one CSV line honouring double-quoted fields and "" as an
// escaped quote. Handles the non-standard quoting PowerShell 5.1 produces.
func parseCsvLine(line string) []string {
	var out []string
	var cur strings.Builder
	inQuotes := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '"':
			if inQuotes && i+1 < len(line) && line[i+1] == '"' {
				cur.WriteByte('"')
				i++
			} else {
				inQuotes = !inQuotes
			}
		case c == ',' && !inQuotes:
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	out = append(out, cur.String())
	return out
}

func libraryFor(lib map[string]string, file string) string {
	if len(lib) == 0 {
		return ""
	}
	if g, ok := lib[strings.ToLower(file)]; ok {
		return g
	}
	return lib[strings.ToLower(strings.TrimSuffix(file, ".mp3"))]
}

func genreCodeFromLibrary(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 3 {
		return ""
	}
	if s[0] < '0' || s[0] > '9' || s[1] < '0' || s[1] > '9' {
		return ""
	}
	if s[2] >= 'a' && s[2] <= 'z' {
		return strings.ToLower(s[:3])
	}
	return s[:2]
}

// genreAgreement reports "yes" for an identical code, "family" for the same
// two-digit section, "no" otherwise, "" when either side is missing.
func genreAgreement(code, lib string) string {
	if code == "" || lib == "" {
		return ""
	}
	if len(code) >= 2 && len(lib) >= 2 && code[:2] == lib[:2] {
		if code == lib {
			return "yes"
		}
		return "family"
	}
	return "no"
}

func readTagsSheet(path string) (map[string]tagsSheetRow, []string) {
	f, err := os.Open(path)
	if err != nil {
		return map[string]tagsSheetRow{}, nil
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) < 2 {
		return map[string]tagsSheetRow{}, nil
	}

	col := map[string]int{}
	for i, h := range rows[0] {
		h = strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))
		col[strings.ToLower(h)] = i
	}
	get := func(row []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(row) {
			return ""
		}
		return row[i]
	}

	out := map[string]tagsSheetRow{}
	var order []string
	for _, row := range rows[1:] {
		file := get(row, "file")
		if file == "" {
			continue
		}
		sr := tagsSheetRow{
			File:         file,
			GenreCode:    get(row, "genre_code"),
			GenreName:    get(row, "genre_name"),
			Confidence:   get(row, "confidence"),
			Alternative:  get(row, "alternative"),
			Reason:       get(row, "reason"),
			LibraryGenre: get(row, "library_genre"),
			Agrees:       get(row, "agrees"),
			Ungrounded:   get(row, "ungrounded"),
			Reviewed:     get(row, "reviewed"),
			Status:       get(row, "status"),
			Note:         get(row, "note"),
		}
		out[file] = sr
		order = append(order, file)
	}
	return out, order
}

func writeTagsSheet(path string, rows []tagsSheetRow) error {
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{"file", "genre_code", "genre_name", "confidence", "alternative",
		"library_genre", "agrees", "reason", "ungrounded", "reviewed", "status", "note"}); err != nil {
		return err
	}
	for _, r := range rows {
		if err := w.Write([]string{
			r.File, r.GenreCode, r.GenreName, r.Confidence, r.Alternative,
			r.LibraryGenre, r.Agrees, r.Reason, r.Ungrounded, r.Reviewed,
			r.Status, r.Note,
		}); err != nil {
			return err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}
