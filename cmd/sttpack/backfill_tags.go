package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mikebarb/stt/internal/mp3meta"
	"github.com/mikebarb/stt/internal/pack"
)

// cmdBackfillTags adds source.mp3_tags to packs that lack it, reading the
// tags from the MP3 beside the pack. Existing tags are never overwritten.
//
// Usage: sttpack backfill-tags --dir DIR
func cmdBackfillTags(flags map[string]string) error {
	dir := tagsStr(flags, "dir")
	if dir == "" {
		return fmt.Errorf("--dir DIR is required")
	}
	quiet := tagsBool(flags, "quiet") || tagsBool(flags, "q")

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	done, skipped, failed := 0, 0, 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".stt.json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		p, err := pack.Load(path)
		if err != nil {
			fmt.Printf("error %s: %v\n", e.Name(), err)
			failed++
			continue
		}
		if p.Source.MP3Tags != nil {
			skipped++
			continue
		}
		audio := p.Source.File
		if audio == "" {
			audio = strings.TrimSuffix(e.Name(), ".stt.json") + ".mp3"
		}
		audioPath := filepath.Join(dir, audio)
		if _, err := os.Stat(audioPath); err != nil {
			// fall back to stem match if source.file is not beside the pack
			stem := strings.TrimSuffix(e.Name(), ".stt.json") + ".mp3"
			audioPath = filepath.Join(dir, stem)
			if _, err2 := os.Stat(audioPath); err2 != nil {
				fmt.Printf("error %s: mp3 not found (%s or %s)\n", e.Name(), audio, stem)
				failed++
				continue
			}
		}
		t, err := mp3meta.FromFile(audioPath)
		if err != nil || t == nil {
			fmt.Printf("warning %s: no readable tags in %s\n", e.Name(), filepath.Base(audioPath))
			skipped++
			continue
		}
		p.Source.MP3Tags = &pack.MP3TagsInfo{
			CapturedUTC: time.Now().UTC().Format("20060102150405"),
			Title:       t.Title, Artist: t.Artist, Album: t.Album,
			Genre: t.Genre, Year: t.Year, Comment: t.Comment,
		}
		if err := pack.WriteAtomic(path, p); err != nil {
			fmt.Printf("error %s: %v\n", e.Name(), err)
			failed++
			continue
		}
		done++
		if !quiet {
			fmt.Printf("backfilled %s: genre %q artist %q\n", e.Name(), t.Genre, t.Artist)
		}
	}
	fmt.Printf("backfill-tags complete: %d done, %d skipped, %d failed\n", done, skipped, failed)
	if failed > 0 {
		return fmt.Errorf("%d pack(s) failed", failed)
	}
	return nil
}
