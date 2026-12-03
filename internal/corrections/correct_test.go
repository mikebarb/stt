package corrections

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mikebarb/stt/internal/pack"
)

func TestLoadAndApplyPackSegments(t *testing.T) {
	rulesPath := filepath.Join(t.TempDir(), "corrections.txt")
	rules := `# test rules
sensorous => censorious
5th Jubilee => Fisk Jubilee
Arendelle in Scotland => Arundel in England
regex: (contracts? and )lessons\b => ${1}lessens
`
	if err := os.WriteFile(rulesPath, []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := Load(rulesPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if c.RuleCount() != 4 || c.SHA256() == "" {
		t.Fatalf("RuleCount=%d SHA256=%q", c.RuleCount(), c.SHA256())
	}

	segs := []pack.Segment{
		{Index: 0, Text: "Sensorous critics missed the 5th Jubilee singers."},
		{Index: 1, Text: "He moved to Arendelle in Scotland and taught lessons."},
		{Index: 2, Text: "The muscle contracts and lessons its tension."},
	}

	n, applied := c.ApplyToPackSegments(segs)
	if n != 4 || len(applied) != 4 {
		t.Fatalf("applied = %d (%v), want 4", n, applied)
	}
	if segs[0].Text != "Censorious critics missed the Fisk Jubilee singers." {
		t.Errorf("seg 0 = %q", segs[0].Text)
	}
	if segs[1].Text != "He moved to Arundel in England and taught lessons." {
		t.Errorf("seg 1 = %q", segs[1].Text)
	}
	if segs[2].Text != "The muscle contracts and lessens its tension." {
		t.Errorf("seg 2 = %q", segs[2].Text)
	}
}

func TestMissingOptionalFile(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "missing.txt"), false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.RuleCount() != 0 {
		t.Errorf("RuleCount = %d, want 0", c.RuleCount())
	}
}

func TestRuleEndingInAccentedLetterMatches(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "c.txt")
	rules := "Dorothy Solé => Dorothee Sölle\nsole => soul\n"
	if err := os.WriteFile(path, []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path, true)
	if err != nil {
		t.Fatal(err)
	}

	segs := []pack.Segment{
		{Index: 0, Text: "would be Dorothy Solé."},
		{Index: 1, Text: "The console shows the sole reason."},
	}
	n, _ := c.ApplyToPackSegments(segs)
	if n != 2 {
		t.Fatalf("applied = %d, want 2", n)
	}
	if segs[0].Text != "would be Dorothee Sölle." {
		t.Errorf("seg 0 = %q", segs[0].Text)
	}
	if segs[1].Text != "The console shows the soul reason." {
		t.Errorf("seg 1 = %q", segs[1].Text)
	}
}
