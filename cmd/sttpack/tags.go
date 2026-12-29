package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mikebarb/stt/internal/pack"
	taglib "github.com/mikebarb/stt/internal/tags"
)

func cmdTags(flags map[string]string) error {
	dir := tagsStr(flags, "dir")
	single := tagsStr(flags, "pack")
	if (dir == "") == (single == "") {
		return fmt.Errorf("pass exactly one of --dir or --pack")
	}

	genrePath, err := tagsResolveGenresPath(tagsStr(flags, "genres"))
	if err != nil {
		return err
	}
	genres, err := taglib.LoadGenres(genrePath)
	if err != nil {
		return err
	}
	idx := taglib.GenreIndex(genres) // <-- ADD: code -> Genre lookup for validation

	endpoint := tagsStrDefault(flags, "endpoint", "http://127.0.0.1:18432")
	model := tagsStrDefault(flags, "model", "qwen2.5-3b-instruct")
	if !tagsBool(flags, "allow-remote") && !taglib.IsLoopback(endpoint) {
		return fmt.Errorf("endpoint %s is not loopback; pass --allow-remote", endpoint)
	}
	timeout := 10 * time.Minute
	if v := tagsStr(flags, "timeout"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return fmt.Errorf("--timeout: %w", err)
		}
		timeout = d
	}

	force := tagsBool(flags, "force")
	upgrade := tagsBool(flags, "upgrade")
	regenReviewed := tagsBool(flags, "regenerate-reviewed")
	quiet := tagsBool(flags, "quiet") || tagsBool(flags, "q")
	limit := 0
	if v := tagsStr(flags, "limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return fmt.Errorf("--limit must be a non-negative integer")
		}
		limit = n
	}

	var paths []string
	folder := dir
	if single != "" {
		if _, err := os.Stat(single); err != nil {
			return err
		}
		paths = []string{single}
		folder = filepath.Dir(single)
	} else {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".stt.json") {
				continue
			}
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
		sort.Strings(paths)
	}
	if len(paths) == 0 {
		return fmt.Errorf("no .stt.json packs found in %s", folder)
	}

	// Document frequency over every pack in the folder: one pack in memory at a time.
	var texts []string
	if entries, err := os.ReadDir(folder); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".stt.json") {
				continue
			}
			p, err := pack.Load(filepath.Join(folder, e.Name()))
			if err != nil {
				continue
			}
			texts = append(texts, taglib.SourceText(p))
		}
	}
	df := taglib.DocumentFrequency(texts)
	nDocs := len(texts)

	// Library genre ground truth, exported by export-mp3-genre.ps1.
	// Seeded into tags.genre so the assignment matches the internal
	// catalogue; the model's own opinion is kept in the reason field.
	libPath := filepath.Join(folder, "out", "library-genres.csv")
	lib, _ := loadLibraryGenres(libPath)
	if len(lib) > 0 {
		fmt.Printf("library genres: %d row(s) loaded (seeding tags.genre)\n", len(lib)/2)
	}

	client := taglib.NewClient(endpoint, model, timeout)
	client.Debug = tagsBool(flags, "debug")
	ctx := context.Background()
	started := time.Now()
	done, skipped, failed, processed := 0, 0, 0, 0
	hist := map[string]int{}

	hctx, hcancel := context.WithTimeout(ctx, 5*time.Second)
	defer hcancel()
	if err := taglib.Ping(hctx, endpoint); err != nil {
		return fmt.Errorf("server %s not reachable (run start-llm.ps1 first): %w", endpoint, err)
	}

	if !quiet {
		fmt.Printf("tags: model=%s endpoint=%s packs=%d genres=%d (%s)\n",
			model, endpoint, len(paths), len(genres), filepath.Base(genrePath))
	}

	for _, path := range paths {
		base := filepath.Base(path)
		p, err := pack.Load(path)
		if err != nil {
			fmt.Printf("error %s: %v\n", base, err)
			failed++
			continue
		}
		if p.Summary == nil || strings.TrimSpace(p.Summary.Abstract) == "" {
			if !quiet {
				fmt.Printf("skip %s: no abstract\n", base)
			}
			skipped++
			continue
		}

		state := p.TagsState()
		if state == pack.TagsReviewed && !regenReviewed && !force {
			if !quiet {
				fmt.Printf("skip %s: tags are reviewed and the transcript has changed since; pass --regenerate-reviewed to overwrite\n", base)
			}
			skipped++
			continue
		}

		need := false
		switch state {
		case pack.TagsMissing, pack.TagsStale, pack.TagsReviewed:
			need = true
		case pack.TagsFresh:
			need = force || (upgrade && p.Tags != nil && p.Tags.PromptVersion != taglib.PromptVersion)
		}
		if !need {
			skipped++
			continue
		}
		if limit > 0 && processed >= limit {
			skipped++
			continue
		}
		processed++

		t0 := time.Now()
		if !quiet {
			fmt.Printf("start %s\n", base)
		}
		ti, err := taglib.TagPack(ctx, client, p, genres, df, nDocs)
		if err != nil {
			fmt.Printf("error %s: %v\n", base, err)
			failed++
			continue
		}

		// Seed the genre: the pack's own mp3_tags first (attached by identity
		// at transcription time), then the folder's library-genres.csv for
		// older packs.
		libStr := ""
		if p.Source.MP3Tags != nil {
			libStr = p.Source.MP3Tags.Genre
		}
		if libStr == "" {
			libStr = libraryFor(lib, p.Source.File)
		}
		if libCode := genreCodeFromLibrary(libStr); libCode != "" {
			if _, ok := idx[libCode]; ok {
				ti.Genre = &pack.GenreTag{
					Code:       libCode,
					Confidence: 1.0,
					Reason:     "genre from the library's MP3 metadata; model suggested " + genreSuggested(ti),
					Source:     "library",
				}
			}
		}

		p.Tags = ti

		if err := pack.WriteAtomic(path, p); err != nil {
			fmt.Printf("error %s: %v\n", base, err)
			failed++
			continue
		}
		done++
		code := ""
		conf := 0.0
		if ti.Genre != nil {
			code = ti.Genre.Code
			conf = ti.Genre.Confidence
		}
		if code != "" {
			hist[code]++
		}
		if !quiet {
			fmt.Printf("done %s: genre %s (%.2f) topics %d people %d works %d scripture %d, ungrounded %d, %s\n",
				base, code, conf, len(ti.Topics), len(ti.People), len(ti.Works), len(ti.Scripture),
				len(ti.Ungrounded), time.Since(t0).Round(time.Second))
		}
	}

	fmt.Printf("tags complete: %d done, %d skipped, %d failed, total %s\n",
		done, skipped, failed, time.Since(started).Round(time.Second))
	if done > 0 {
		type kv struct {
			code string
			n    int
		}
		var list []kv
		for c, n := range hist {
			list = append(list, kv{c, n})
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].n != list[j].n {
				return list[i].n > list[j].n
			}
			return list[i].code < list[j].code
		})
		if len(list) > 10 {
			list = list[:10]
		}
		fmt.Print("genres:")
		for _, e := range list {
			fmt.Printf(" %s=%d", e.code, e.n)
		}
		fmt.Println()
		fmt.Printf("catchall 11h: %d (%.1f%%)\n", hist["11h"], 100*float64(hist["11h"])/float64(done))
	}
	if failed > 0 {
		return fmt.Errorf("%d pack(s) failed", failed)
	}
	return nil
}

func tagsStr(flags map[string]string, name string) string {
	return strings.TrimSpace(flags[name])
}

func tagsStrDefault(flags map[string]string, name, def string) string {
	if v := tagsStr(flags, name); v != "" {
		return v
	}
	return def
}

func tagsBool(flags map[string]string, name string) bool {
	v, ok := flags[name]
	if !ok {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "1", "true", "yes", "on":
		return true
	}
	return false
}

func tagsFileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func tagsResolveGenresPath(explicit string) (string, error) {
	if explicit != "" {
		if tagsFileExists(explicit) {
			return explicit, nil
		}
		return "", fmt.Errorf("genre file not found: %s", explicit)
	}
	exe, _ := os.Executable()
	exeDir := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(exeDir, "genres.txt"),
		filepath.Join(exeDir, "..", "data", "genres.txt"),
		filepath.Join(".", "genres.txt"),
		filepath.Join(".", "data", "genres.txt"),
	}
	for _, c := range candidates {
		if tagsFileExists(c) {
			return c, nil
		}
	}
	return "", fmt.Errorf("genres.txt not found; looked in %s (pass --genres FILE)", strings.Join(candidates, ", "))
}

// genreSuggested returns the model's own genre code, for the provenance note.
func genreSuggested(ti *pack.TagInfo) string {
	if ti != nil && ti.Genre != nil && ti.Genre.Code != "" {
		return ti.Genre.Code
	}
	return ""
}

var (
	genreOnce  sync.Once
	genreNames map[string]string
)

// genreNameLookup returns the display name for a genre code, loading the
// taxonomy on first use. Returns false when the code is unknown.
func genreNameLookup(code string) (string, bool) {
	genreOnce.Do(func() {
		genreNames = map[string]string{}
		path, err := tagsResolveGenresPath("")
		if err != nil {
			return
		}
		genres, err := taglib.LoadGenres(path)
		if err != nil {
			return
		}
		for _, g := range genres {
			genreNames[g.Code] = g.Name
		}
	})
	name, ok := genreNames[code]
	return name, ok
}
