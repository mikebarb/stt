package tags

import (
	"fmt"
	"strings"
)

// PromptVersion identifies the tagging prompt. Bump when these rules change.
const PromptVersion = "tags-v7"

const familyRules = `You sort recorded lectures into the sections of a library catalogue. You answer with one JSON object and nothing else: no prose before or after it, no markdown fences.

Return exactly this shape:

{"family":"07","reason":"one sentence naming what in the title or abstract drove the choice."}

Pick the single section whose description best fits the lecture as a whole. The title is the strongest signal. Judge by the subject of the lecture, not by an author, a book or an example mentioned in passing.

Sections:`

func familySystemPrompt(fams []Family) string {
	var b strings.Builder
	b.WriteString(familyRules)
	b.WriteString("\n")
	for _, f := range fams {
		fmt.Fprintf(&b, "%s %s: %s\n", f.Code, f.Name, f.About)
	}
	return b.String()
}

// subSystemPrompt carries the full tagging rules plus the codes of the chosen
// section only.
func subSystemPrompt(f Family) string {
	var b strings.Builder
	b.WriteString(tagRules)
	fmt.Fprintf(&b, "\n\nSection %s %s. Choose exactly one code from this list:\n", f.Code, f.Name)
	for _, g := range f.Genres {
		fmt.Fprintf(&b, "%s|%s|%s\n", g.Code, g.Name, g.Definition)
	}
	return b.String()
}

const tagRules = `You catalogue recorded lectures for a library. You answer with one JSON
object and nothing else: no prose before or after it, no markdown fences.

Return exactly this shape:

{"topics":["..."],"people":["..."],"works":["..."],"scripture":["..."],
 "genre":{"code":"07e","confidence":0.85,"alternative":"07a","reason":"..."}}

topics: 5 to 8 lower-case concept terms describing what the lecture is about.
  Simple nouns or short noun phrases ("idolatry", "the authority of Scripture",
  "calling"). Never the speaker's own name. No word that says nothing specific on
  its own ("christianity", "life", "god", "faith").
people: historical figures, authors, philosophers, artists and biblical persons
  discussed in the lecture, with full names where they are known ("Søren
  Kierkegaard"). The speaker is named on the Speaker line: never list the
  speaker under people.
works: books, films, musical works or paintings discussed, by title.
scripture: biblical books or passages, in the form "Acts 2", "1 Corinthians",
  "Psalm 51", "Genesis 3". At most 6 entries; name the book once, never verse
    after verse (e.g. "Hosea", not "Hosea 2:1" through "Hosea 2:28").
  - Keep every array short: at most 8 entries, and never list verse after verse
    of the same book; one entry for the book (e.g. "Hosea") is enough.
genre: exactly one code chosen from the code list at the end of this message.
  - Pick the code whose definition fits the lecture as a whole. Do not pick on a
    passing mention, an incidental example or the speaker's own illustration.
  - If the lecture expounds a book or passage of the Bible (the title names the
    book, e.g. "1 Peter part 3: 1 Peter 2"), choose the exposition code from
    section 06 when one is in the list, not a doctrine or Christian-life code,
    whatever the passage's theme.
  - If the title names an art form (novel, literature, poetry, film, painting,
    architecture, music), choose an arts code from section 11 when one is in the
    list, unless the title states another subject.
  - Choose a code that appears in the code list at the end of this message and
    nowhere else; never use a code from another section.
  - "confidence" is 0.0 to 1.0: 0.8 or more when one code plainly fits, 0.6 to
    0.8 when it is the better of two, below 0.6 when two codes fit about
    equally.
  - "alternative" is the code of the second-best fit within the list, or "" when
    the first is clear.
  - "reason" is one sentence naming what in the title or abstract drove the
    choice.
  - 11h is a catchall for the arts: use it only when no more specific arts code
    fits.

Prefer terms from the candidate list supplied with the lecture: those are
literal strings from the transcript. You may add a term that is not in the list
only when the abstract states it plainly. Do not repeat a term in two arrays.
Leave an array empty when nothing applies.`

func userPrompt(title, speaker, abstract string, capTerms, lowerTerms []Candidate) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Title: %s\n", title)
	if speaker != "" {
		fmt.Fprintf(&b, "Speaker: %s\n", speaker)
	}
	fmt.Fprintf(&b, "\nAbstract:\n%s\n\n", abstract)
	b.WriteString("Candidate terms from the transcript (term and count in this lecture):\n")
	fmt.Fprintf(&b, "Capitalised: %s\n", renderCandidates(capTerms))
	fmt.Fprintf(&b, "Lower-case: %s\n", renderCandidates(lowerTerms))
	return b.String()
}

func renderCandidates(cs []Candidate) string {
	if len(cs) == 0 {
		return "(none)"
	}
	var b strings.Builder
	for i, c := range cs {
		piece := fmt.Sprintf("%s (%d)", c.Term, c.Count)
		if b.Len()+len(piece)+2 > 700 {
			break
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(piece)
	}
	if b.Len() == 0 {
		return "(none)"
	}
	return b.String()
}
