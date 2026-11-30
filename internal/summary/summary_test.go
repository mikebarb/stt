package summary

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writePack(t *testing.T, spans []map[string]any, segs []map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "p.stt.json")
	pack := map[string]any{
		"schema": "stt-pack/1",
		"source": map[string]any{"file": "A Talk About Things - Jane Smith___9.mp3"},
		"transcript": map[string]any{
			"text":        "prose",
			"text_sha256": "abc123",
			"segments":    segs,
		},
	}
	if spans != nil {
		pack["loop"] = map[string]any{"spans": spans}
	}
	data, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func seg(start, end float64, text string) map[string]any {
	return map[string]any{"start": start, "end": end, "text": text}
}

func TestCleanExcludesMusicSpan(t *testing.T) {
	path := writePack(t,
		[]map[string]any{{"start": 30.0, "end": 90.0, "trigger": "music"}},
		[]map[string]any{
			seg(0, 30, "The lecture begins with a normal introduction."),
			seg(30, 60, "Amazing grace how sweet the sound"),
			seg(60, 90, "that saved a wretch like me"),
			seg(90, 120, "And then the speaker resumes the argument."),
		})

	c, err := Clean(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Excluded) != 1 {
		t.Fatalf("Excluded = %d, want 1", len(c.Excluded))
	}
	if c.ExcludedSeconds != 60 {
		t.Errorf("ExcludedSeconds = %v, want 60", c.ExcludedSeconds)
	}
	joined := strings.Join(c.Sections, " ")
	if strings.Contains(joined, "Amazing grace") {
		t.Error("music lyric survived excision")
	}
	if !strings.Contains(joined, "music omitted") {
		t.Error("expected an omission marker")
	}
	if !strings.Contains(joined, "resumes the argument") {
		t.Error("speech after the span was dropped")
	}
	if c.Words != 14 {
		t.Errorf("Words = %d, want 18 (markers excluded)", c.Words)
	}
}

func TestCleanNoSpansLeavesTextIntact(t *testing.T) {
	path := writePack(t, nil, []map[string]any{
		seg(0, 30, "First thought."),
		seg(30, 60, "Second thought."),
	})
	c, err := Clean(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Excluded) != 0 {
		t.Fatalf("Excluded = %d, want 0", len(c.Excluded))
	}
	if strings.Contains(c.Text, "omitted") {
		t.Error("marker inserted with no spans")
	}
	if c.Text != "First thought. Second thought." {
		t.Errorf("Text = %q", c.Text)
	}
}

func mkSections(n, wordsPer int) []string {
	out := make([]string, n)
	for i := 0; i < n; i++ {
		var b strings.Builder
		for j := 0; j < wordsPer; j++ {
			b.WriteString("w")
			b.WriteString(itoa(i))
			b.WriteString("x")
			b.WriteString(itoa(j))
			b.WriteString(" ")
		}
		out[i] = strings.TrimSpace(b.String())
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}

func TestSplitRespectsBudget(t *testing.T) {
	sections := mkSections(20, 10)
	chunks := Split(sections, 50, 0)
	if len(chunks) != 4 {
		t.Fatalf("chunks = %d, want 4", len(chunks))
	}
	all := ""
	for i, ch := range chunks {
		if ch.Words > 50 {
			t.Errorf("chunk %d has %d words, budget 50", i+1, ch.Words)
		}
		if ch.Index != i+1 {
			t.Errorf("chunk %d has Index %d", i+1, ch.Index)
		}
		all += ch.Text + " "
	}
	for _, s := range sections {
		if !strings.Contains(all, s) {
			t.Errorf("section missing: %q", s)
		}
	}
}

func TestSplitCarriesOverlap(t *testing.T) {
	sections := mkSections(20, 10)
	chunks := Split(sections, 50, 10)
	if len(chunks) < 2 {
		t.Fatalf("chunks = %d, want at least 2", len(chunks))
	}
	if !strings.HasPrefix(chunks[1].Text, sections[4]) {
		t.Errorf("chunk 2 does not begin with the overlap section")
	}
}

func TestSplitSingleOversizedSection(t *testing.T) {
	chunks := Split([]string{strings.Repeat("word ", 500)}, 50, 0)
	if len(chunks) != 1 {
		t.Fatalf("chunks = %d, want 1", len(chunks))
	}
	if chunks[0].Words != 500 {
		t.Errorf("Words = %d, want 500", chunks[0].Words)
	}
}

func TestSplitEmpty(t *testing.T) {
	if got := Split(nil, 100, 10); got != nil {
		t.Errorf("Split(nil) = %v, want nil", got)
	}
}

func TestSplitTerminatesWithLargeOverlap(t *testing.T) {
	sections := mkSections(10, 5)
	done := make(chan struct{})
	go func() {
		Split(sections, 5, 1000)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Split did not terminate with a large overlap budget")
	}
}

func TestValidateEndpoint(t *testing.T) {
	for _, ep := range []string{"http://127.0.0.1:8080", "http://localhost:8080", "http://[::1]:8080"} {
		if err := ValidateEndpoint(ep, false); err != nil {
			t.Errorf("ValidateEndpoint(%q) = %v, want nil", ep, err)
		}
	}
	const remote = "http://192.168.1.50:8080"
	if err := ValidateEndpoint(remote, false); err == nil {
		t.Error("remote endpoint accepted without -allow-remote")
	}
	if err := ValidateEndpoint(remote, true); err != nil {
		t.Errorf("remote endpoint rejected with -allow-remote: %v", err)
	}
}

func TestSplitTitleSpeaker(t *testing.T) {
	cases := []struct{ in, title, speaker string }{
		{"A Walk Through Haydn__s __Creation__ - John Hodges___60.mp3", "A Walk Through Haydn__s __Creation__", "John Hodges"},
		{"Untitled___1.mp3", "Untitled", ""},
	}
	for _, c := range cases {
		gotT, gotS := splitTitleSpeaker(c.in)
		if gotT != c.title || gotS != c.speaker {
			t.Errorf("splitTitleSpeaker(%q) = (%q, %q), want (%q, %q)", c.in, gotT, gotS, c.title, c.speaker)
		}
	}
}
