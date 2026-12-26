package tags

import (
	"strings"

	"github.com/mikebarb/stt/internal/pack"
)

var scriptureBookList = []string{
	"Genesis", "Exodus", "Leviticus", "Numbers", "Deuteronomy", "Joshua", "Judges", "Ruth",
	"1 Samuel", "2 Samuel", "1 Kings", "2 Kings", "1 Chronicles", "2 Chronicles", "Ezra",
	"Nehemiah", "Esther", "Job", "Psalm", "Psalms", "Proverbs", "Ecclesiastes", "Song of Songs",
	"Isaiah", "Jeremiah", "Lamentations", "Ezekiel", "Daniel", "Hosea", "Joel", "Amos",
	"Obadiah", "Jonah", "Micah", "Nahum", "Habakkuk", "Zephaniah", "Haggai", "Zechariah", "Malachi",
	"Matthew", "Mark", "Luke", "John", "Acts", "Romans", "1 Corinthians", "2 Corinthians",
	"Galatians", "Ephesians", "Philippians", "Colossians", "1 Thessalonians", "2 Thessalonians",
	"1 Timothy", "2 Timothy", "Titus", "Philemon", "Hebrews", "James", "1 Peter", "2 Peter",
	"1 John", "2 John", "3 John", "Jude", "Revelation",
}

var compactBook = func() map[string]string {
	m := map[string]string{}
	for _, b := range scriptureBookList {
		m[strings.ToLower(strings.ReplaceAll(b, " ", ""))] = b
	}
	return m
}()

// normaliseScripture canonicalises "1peter", "1 john 3:4", "psalm 51" and
// returns "" when the entry does not begin with a biblical book name.
func normaliseScripture(s string) string {
	t := strings.Join(strings.Fields(s), " ")
	if t == "" {
		return ""
	}
	compact := strings.ToLower(strings.ReplaceAll(t, " ", ""))
	bestKey, bestCanon := "", ""
	for key, canon := range compactBook {
		if strings.HasPrefix(compact, key) && len(key) > len(bestKey) {
			bestKey, bestCanon = key, canon
		}
	}
	if bestKey == "" {
		return ""
	}
	rest := strings.TrimPrefix(compact[len(bestKey):], ":")
	for _, r := range rest {
		if !(r >= '0' && r <= '9') && r != ':' && r != '-' && r != ',' {
			return ""
		}
	}
	if rest == "" {
		return bestCanon
	}
	return bestCanon + " " + rest
}

func lowerWords(s string) []string {
	var out []string
	for _, t := range tokenize(s) {
		out = append(out, t.Lower)
	}
	return out
}

// stripSpeaker drops person entries whose words are all contained in the
// speaker's name: "Schaeffer" and "Francis Schaeffer" both go.
func stripSpeaker(people []string, speaker string) []string {
	if speaker == "" || len(people) == 0 {
		return people
	}
	sp := map[string]bool{}
	for _, w := range lowerWords(speaker) {
		sp[w] = true
	}
	if len(sp) == 0 {
		return people
	}
	out := people[:0]
	for _, p := range people {
		ws := lowerWords(p)
		all := len(ws) > 0
		for _, w := range ws {
			if !sp[w] {
				all = false
				break
			}
		}
		if all {
			continue
		}
		out = append(out, p)
	}
	return out
}

// PostProcess applies mechanical clean-up after reply validation: the speaker
// is never a person, scripture entries must name a biblical book, and the
// ungrounded list is recomputed from what survives.
func PostProcess(ti *pack.TagInfo, speaker, sourceText string) {
	if ti == nil {
		return
	}
	ti.People = stripSpeaker(ti.People, speaker)
	ti.Works = dropPeopleFromWorks(ti.Works, ti.People)

	seen := map[string]bool{}
	for _, l := range [][]string{ti.Topics, ti.People, ti.Works} {
		for _, t := range l {
			seen[strings.ToLower(t)] = true
		}
	}
	var sc []string
	for _, s := range ti.Scripture {
		n := normaliseScripture(s)
		if n == "" || seen[strings.ToLower(n)] {
			continue
		}
		seen[strings.ToLower(n)] = true
		sc = append(sc, n)
	}
	ti.Scripture = sc

	ti.Topics = limitList(ti.Topics, 8)
	ti.People = limitList(ti.People, 8)
	ti.Works = limitList(ti.Works, 6)
	ti.Scripture = limitList(ti.Scripture, 6)

	words := WordSet(sourceText)
	var un []string
	for _, l := range [][]string{ti.Topics, ti.People, ti.Works, ti.Scripture} {
		for _, t := range l {
			if !termGrounded(t, words) {
				un = append(un, t)
			}
		}
	}
	ti.Ungrounded = un
}

func dropPeopleFromWorks(works, people []string) []string {
	if len(works) == 0 || len(people) == 0 {
		return works
	}
	pp := map[string]bool{}
	for _, p := range people {
		pp[strings.ToLower(p)] = true
	}
	base := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		s = strings.TrimSuffix(s, "'s")
		s = strings.TrimSuffix(s, "’s")
		return s
	}
	out := works[:0]
	for _, w := range works {
		if pp[base(w)] {
			continue
		}
		out = append(out, w)
	}
	return out
}

func limitList(in []string, n int) []string {
	if len(in) <= n {
		return in
	}
	return in[:n]
}
