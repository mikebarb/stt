package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/mikebarb/stt/internal/pack"
)

// cmdMarkTagsReviewed signs off a pack's tags: sets reviewed, re-syncs the
// source hash, writes atomically. Same contract as mark-reviewed for the
// abstract: an assertion by a person who has checked the content.
//
// Usage: sttpack mark-tags-reviewed --pack <pack.stt.json>
func cmdMarkTagsReviewed(flags map[string]string) error {
	path := strings.TrimSpace(flags["pack"])
	if path == "" {
		// tolerate a positional path if the parser stored it as an unnamed value
		for _, v := range flags {
			if strings.HasSuffix(strings.ToLower(strings.TrimSpace(v)), ".stt.json") {
				path = strings.TrimSpace(v)
				break
			}
		}
	}
	if path == "" {
		return fmt.Errorf("pass the pack path: sttpack mark-tags-reviewed --pack <pack.stt.json>")
	}

	p, err := pack.Load(path)
	if err != nil {
		return err
	}
	if p.Tags == nil {
		return fmt.Errorf("%s has no tags to review", filepath.Base(path))
	}
	p.Tags.Reviewed = true
	p.Tags.ReviewedUTC = time.Now().UTC().Format("20060102150405")
	p.Tags.SourceTextSHA256 = p.Transcript.TextSHA256
	if err := pack.WriteAtomic(path, p); err != nil {
		return err
	}
	fmt.Printf("tags marked reviewed: %s\n", filepath.Base(path))
	return nil
}
