package tags

import (
	"strings"
	"testing"
)

func TestCandidateTermsDemotesSentenceInitialCapitals(t *testing.T) {
	text := "The lecture considers Kierkegaard. The writer discusses Kierkegaard and Don Quixote. Hope is a theme. Faith matters. Faith and faith."
	df := map[string]int{"faith": 10, "kierkegaard": 2, "don": 1, "quixote": 1}
	capC, lowC := CandidateTerms(text, df, 10)

	foundK, foundDQ := false, false
	for _, c := range capC {
		if c.Term == "The" {
			t.Errorf("sentence-initial The should not be a capitalised candidate: %+v", c)
		}
		if strings.Contains(c.Term, "Kierkegaard") {
			foundK = true
		}
		if strings.Contains(c.Term, "Don Quixote") {
			foundDQ = true
		}
	}
	if !foundK {
		t.Errorf("Kierkegaard missing from cap candidates: %+v", capC)
	}
	if !foundDQ {
		t.Errorf("Don Quixote missing from cap candidates: %+v", capC)
	}

	var kScore, fScore float64
	for _, c := range capC {
		if strings.Contains(c.Term, "Kierkegaard") {
			kScore = c.Score
		}
	}
	for _, c := range lowC {
		if strings.Contains(c.Term, "faith") {
			fScore = c.Score
		}
	}
	if kScore <= fScore {
		t.Errorf("expected rare name (%.3f) to outrank common word (%.3f)", kScore, fScore)
	}
}
