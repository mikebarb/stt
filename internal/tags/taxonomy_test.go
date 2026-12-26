package tags

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTagTemp(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "genres.txt")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadGenres(t *testing.T) {
	p := writeTagTemp(t, "# comment\n01a|L'Abri - Introductions|Talks that introduce the work.\n06a|Exposition - Old testament|Exposition of the Old Testament.\n")
	gs, err := LoadGenres(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 2 || gs[0].Code != "01a" || gs[1].Name != "Exposition - Old testament" {
		t.Fatalf("unexpected genres: %+v", gs)
	}

	if _, err := LoadGenres(writeTagTemp(t, "01a|A|def\n01a|B|def\n")); err == nil {
		t.Error("expected duplicate code error")
	}
	if _, err := LoadGenres(writeTagTemp(t, "01a|A|\n")); err == nil {
		t.Error("expected empty definition error")
	}
}
