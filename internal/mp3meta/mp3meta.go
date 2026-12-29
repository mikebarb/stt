// Package mp3meta extracts the ID3 tag block from an audio file's bytes.
// Absence of tags is not an error: a nil result means "no usable tags" and
// callers must treat it as normal.
package mp3meta

import (
	"bytes"
	"os"
	"strconv"

	"github.com/dhowden/tag"
)

// Tags holds the human-readable fields of an audio file's tag block.
// Only non-empty fields are populated.
type Tags struct {
	Title   string `json:"title,omitempty"`
	Artist  string `json:"artist,omitempty"`
	Album   string `json:"album,omitempty"`
	Genre   string `json:"genre,omitempty"`
	Year    string `json:"year,omitempty"`
	Comment string `json:"comment,omitempty"`
}

// FromBytes reads the tag block from raw audio bytes. It never fails the
// caller: an unreadable or absent tag returns nil.
func FromBytes(data []byte) *Tags {
	m, err := tag.ReadFrom(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	t := &Tags{}
	t.Title = m.Title()
	t.Artist = m.Artist()
	t.Album = m.Album()
	t.Genre = m.Genre()
	t.Comment = m.Comment()
	if y := m.Year(); y > 0 {
		t.Year = strconv.Itoa(y)
	}
	if t.Title == "" && t.Artist == "" && t.Album == "" &&
		t.Genre == "" && t.Year == "" && t.Comment == "" {
		return nil
	}
	return t
}

// FromFile reads the tag block from a file on disk.
func FromFile(path string) (*Tags, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return FromBytes(data), nil
}
