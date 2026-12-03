package summary

import (
	"regexp"
	"strings"
)

// capWord matches a capitalised word, allowing internal apostrophes and
// hyphens so that names such as O'Brien survive intact.
var capWord = regexp.MustCompile(`\p{Lu}[\p{L}'’\-]+`)

// capitalisedVocabulary lists words that appear with an initial capital in
// abstracts for reasons other than naming a particular person, work or place.
// Keeping this list short is the point: every entry is a word the reviewer no
// longer has to look at. Names do not belong here, because a real name that is
// missing from its transcript is exactly what the check exists to find.
var capitalisedVocabulary = map[string]bool{
	"Scripture": true, "Scriptures": true, "Gospel": true, "Gospels": true,
	"Church": true, "Churches": true, "Incarnation": true, "Crucifixion": true,
	"Resurrection": true, "Creation": true, "Trinity": true, "Fall": true,
	"Enlightenment": true, "Modernism": true, "Postmodernism": true,
	"Renaissance": true, "Reformation": true, "Bible": true, "Testament": true,
	"Old": true, "New": true, "Christian": true, "Christians": true,
	"Christianity": true, "Judaism": true, "Islam": true, "Muslim": true,
	"Lent": true, "Easter": true, "Christmas": true, "Sunday": true,
	"Monday": true, "Tuesday": true, "Wednesday": true, "Thursday": true,
	"Friday": true, "Saturday": true, "January": true, "February": true,
	"March": true, "April": true, "May": true, "June": true, "July": true,
	"August": true, "September": true, "October": true, "November": true,
	"December": true, "Part": true, "Lecture": true, "Speaker": true,
	"Section": true, "God": true, "Jesus": true, "Christ": true,
	"Spirit": true, "Lord": true, "Father": true, "Son": true,
}

var possessiveSuffix = regexp.MustCompile(`['’]s?$`)

// UngroundedTerms returns capitalised mid-sentence words in abstract that
// occur in neither source nor title.
//
// The title is part of the corpus because a catalogue title carries the
// speaker's name, the work under discussion and the series name. None of those
// is reliably spoken aloud, so excluding the title produces a flood of false
// positives that buries the terms the check exists to find.
func UngroundedTerms(abstract, source, title string) []string {
	if abstract == "" {
		return nil
	}
	corpus := strings.ToLower(source + "\n" + title)

	seen := map[string]bool{}
	var out []string

	for _, loc := range capWord.FindAllStringIndex(abstract, -1) {
		word := abstract[loc[0]:loc[1]]
		if capitalisedVocabulary[word] || seen[word] {
			continue
		}
		if startsSentence(abstract[:loc[0]]) {
			continue
		}
		seen[word] = true
		if grounded(corpus, word) {
			continue
		}
		out = append(out, word)
	}
	return out
}

// grounded reports whether word occurs in the lowercased corpus, allowing for
// a possessive in the abstract that the transcript does not carry.
func grounded(lowerCorpus, word string) bool {
	w := strings.ToLower(word)
	if strings.Contains(lowerCorpus, w) {
		return true
	}
	if stem := possessiveSuffix.ReplaceAllString(word, ""); stem != word {
		return strings.Contains(lowerCorpus, strings.ToLower(stem))
	}
	return false
}

// startsSentence reports whether text ends at a position where a capital
// letter is required by grammar.
func startsSentence(text string) bool {
	trimmed := strings.TrimRight(text, " \t\r\n\"'“‘([")
	if trimmed == "" {
		return true
	}
	for _, suffix := range []string{".", "!", "?", ":", "—", "–", "-", ";"} {
		if strings.HasSuffix(trimmed, suffix) {
			return true
		}
	}
	return false
}
