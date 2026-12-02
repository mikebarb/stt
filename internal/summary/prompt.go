package summary

import "fmt"

// PromptVersion is stamped into every summary so abstracts written under a
// different instruction set can be found and regenerated.
const PromptVersion = "abstract-v9"

// Defaults chosen against the i5-8400's 16 GB: 8k server context, ~3.5k-word
// chunks, 150-word overlap.
const (
	DefaultChunkWords   = 3500
	DefaultOverlapWords = 150
	DefaultTemperature  = 0.1
	DefaultSeed         = 42
	DefaultMaxTokens    = 400
)

// sharedRules apply to every call. Each exists because of something observed
// in the corpus or in a model reply.
// sharedRules apply to every call (map, reduce, and direct). Each exists
// because of a real failure observed in the corpus.
const sharedRules = `Rules that always apply:
- Use only information present in the source text provided. Do not add outside biographical, historical, or theological detail.
- Never invent a scripture reference, quotation, name, date, or historical detail that the source does not contain. If the source gives no passage, describe the theme without citing one. A vague sentence is better than a fabricated citation.
- Copy every personal name, place, and title exactly as the source text writes it, even if the spelling looks odd. Do not correct, complete, or reconstruct a name or title from memory, and do not invent a book, film, or work title not named in the source.
- Distinguish the speaker's own position from views the speaker describes in order to critique or answer them. Attribute opposing or rival views to their holders ("critiques the view that..."), never to the speaker.
- Because this is an automated speech transcript, do not quote Scripture verses verbatim. Refer to biblical passages or themes in summary form only.
- Text marked "[... omitted ...]" was removed before you saw it (music or unintelligible audio). Do not speculate about what it contained.
- Many lectures review, introduce, or respond to a book, film, or another person's work. In those, several voices may appear: the work's author, people the author quotes, and the speaker reviewing them. Name each voice explicitly and attribute every claim to the right one ("Paris argues...; Harris adds...; Keyes judges that..."). Never merge two voices into one subject, and never state the work's thesis as the speaker's own conclusion.`

// abstractRules govern the final catalogue paragraph.
// abstractRules — replace the "Do not open with..." bullet with this
const abstractRules = `What to say:
- Begin with the subject itself. The first sentence must work as a catalogue entry on its own, for example: "The giving of tongues at Pentecost and at Cornelius' house serves, Ranald Macaulay argues, to break down the division between Jew and Gentile."
- State what the lecture is about, name the biblical passage or book or film or thinker under discussion, and name the question the speaker is answering.
- Cover the lecture's main positive thesis, not only its opening or its corrective points. If the speaker moves from a problem to a constructive argument, the abstract must reach the constructive argument.
- When the speaker calls something a sign, report it as a sign. Write "signified", "pointed to", "indicated", or "was given as evidence that". Never write "enabled", "allowed", "made possible", or "empowered" for something the speaker describes as a sign. A sign points to a meaning; it does not cause it.
- Do not follow a qualification with its removal. If the speaker states a point and then adds a guard ("it does not mean that...", "this is not to say..."), either keep the guard or leave the whole point out. Never state the first half alone.
- Every sentence must add something new. Do not restate your opening idea at the end, and do not repeat a phrase you have already used.
- Synthesise across the whole lecture rather than listing its sections. Do not build one sentence that names one point per section.
- Avoid empty phrases such as "offering insights into", "exploring themes of", or "drawing parallels with". Say what was actually argued.

Style: clear, restrained third-person prose. No headings, no bullet points, no preamble.

Length: at least 100 words, no more than 150.`

func mapSystem() string {
	return `You help prepare catalogue records for a library of recorded lectures.
You will receive one excerpt from a long spoken lecture transcript.
Extract 3 to 5 concise, factual bullet points covering the main ideas, the arguments made, and the specific examples or texts the speaker uses.

` + sharedRules + `

Keep the whole reply under 80 words. Output bullet points only, with no preamble and no closing remark.`
}

func mapUser(idx, total int, text string) string {
	return fmt.Sprintf("Excerpt %d of %d.\n\n%s", idx, total, text)
}

func reduceSystem() string {
	return `You write catalogue abstracts for a library of recorded lectures.
You will receive the title, the speaker, and factual notes drawn from across one lecture.

` + abstractRules + `

` + sharedRules
}

func reduceUser(title, speaker string, notes []string) string {
	s := fmt.Sprintf("Title: %s\nSpeaker: %s\n\nSection notes:\n", title, speaker)
	for i, n := range notes {
		s += fmt.Sprintf("\nSection %d:\n%s\n", i+1, n)
	}
	return s
}

func directSystem() string {
	return `You write catalogue abstracts for a library of recorded lectures.
You will receive the title, the speaker, and the full text of one short lecture.

` + abstractRules + `

` + sharedRules
}

func directUser(title, speaker, text string) string {
	return fmt.Sprintf("Title: %s\nSpeaker: %s\n\nTranscript:\n%s", title, speaker, text)
}

func extendSystem() string {
	return `You are revising a catalogue abstract that came out too short.

You will receive the current abstract and the source material it was drawn from. Rewrite it so the paragraph runs to between 120 and 150 words.

- Keep the existing opening sentence if it already names the subject.
- Add only information present in the source material.
- Do not pad with generalities and do not restate the opening idea at the end.
- Output the revised paragraph only, with no preamble.`
}

func extendUser(title, speaker, current, source string, words int) string {
	return fmt.Sprintf(
		"Title: %s\nSpeaker: %s\n\nCurrent abstract (%d words):\n%s\n\nSource material:\n%s",
		title, speaker, words, current, source,
	)
}
