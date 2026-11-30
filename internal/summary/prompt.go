package summary

import "fmt"

// PromptVersion is stamped into every summary so abstracts written under a
// different instruction set can be found and regenerated.
const PromptVersion = "abstract-v4"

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
const sharedRules = `Rules that always apply:
- Use only information present in the source text provided. Do not add outside biographical, historical, or theological detail.
- Never invent a scripture reference, quotation, name, date, or historical detail that the source does not contain. If the source gives no passage, describe the theme without citing one. A vague sentence is better than a fabricated citation.
- Because this is an automated speech transcript, do not quote Scripture verses verbatim. Refer to biblical passages or themes in summary form only.
- Text marked "[... omitted ...]" was removed before you saw it (music or unintelligible audio). Do not speculate about what it contained.`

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

Style: clear, restrained third-person prose. No headings, no bullet points, no preamble. Output the paragraph and nothing else.

Length: at least 100 words, no more than 150. Count before you finish. If you are under 100, add specifics from the source, not generalities.`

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

Write ONE paragraph describing the lecture for a catalogue reader, using only what the notes state.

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

Write ONE paragraph describing the lecture for a catalogue reader, using only what the transcript states.

` + abstractRules + `

` + sharedRules
}

func directUser(title, speaker, text string) string {
	return fmt.Sprintf("Title: %s\nSpeaker: %s\n\nTranscript:\n%s", title, speaker, text)
}
