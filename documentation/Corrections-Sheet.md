# `corrections.csv` — Field Reference and Decision Guide

**What it is.** `corrections.csv`, written into the audio directory by
`scripts\sttpack corrections-sheet --dir <dir>`, is the audit worklist for corrections
that have been applied to transcripts. Each row is one entry from a pack's
`corrections.applied[]` ledger: a phrase that a rule (or a hand edit) changed
inside one transcript segment. It is rebuilt from the packs (`<stem>.stt.json`)
on every run of the script; the `status` and `note` columns you fill in are
carried forward across rebuilds, keyed on `pack|segment|rule`.

**Two parts of the file.**

- **Active rows** — numbered `1..N` in the `row` column, open rows first, then
  alphabetical by `pack` and `segment`. These are the rows
  `review-correction.ps1
  ` selects.
- **Frozen rows** — appended after the active rows. They are history: a
  correction whose pack has left the directory (`status=removed`). They keep
  the values they had when frozen.

**Safe editing.** Close the file in Excel before re-running
`sttpack corrections-sheet --dir <dir>` (an open file blocks the export loudly). Each
rebuild writes a timestamped copy to
`corrections-backups\corrections-yyyymmdd-hhmmss.csv`, so no earlier version
is overwritten. Only `status` and `note` are carried forward; do not rename
them, and do not expect extra columns you add in Excel to survive a rebuild.

**Duplicates are expected.** If one rule fired twice inside a single segment,
the ledger has two entries and the sheet shows two rows with the same
`pack|segment|rule` key. Both carry the same `status`/`note`; treat them as
one item.

**Validating by ear is part of the job.** This sheet does not tell you whether
a correction was right — it tells you where to listen and where to read.

---

## Section 1 — Column reference

### A. Identity and location

| Column | Extracted from | Technical meaning | Meaning for the administrator |
|---|---|---|---|
| `row` | Assigned by `sttpack corrections-sheet --dir <dir>` | 1-based position among the active rows (open first, then `pack`, `segment`). Blank on frozen rows. | The number to type in `sttpack review --csv out\corrections.csv --row N`. Use this, not the spreadsheet's own row number, which is offset by the header. |
| `pack` | Pack filename, `.stt.json` removed | The audio stem — also the name of the MP3 (`<pack>.mp3`). | The lecture the correction is in. |
| `segment` | `corrections.applied[].segment` | Zero-based index of the segment inside `transcript.segments`. | Which transcript segment (which sentence-group) contains the changed phrase. |
| `start_s` | `transcript.segments[segment].start` | Start of that segment in seconds, rounded to 0.1 s. | Where in the recording the corrected phrase begins. The raw number used by scripts. |
| `start` | Formatted from `start_s` | Text in the form `5m 53s`. | Human-readable position, matching VLC's display. Text, not a time, so Excel does not convert it. |
| `manual` | Derived: `rule` begins `manual:` | `true` if the change was a hand edit on one pack; `false` if it came from the global rules file. | Tells you whether this correction came from `corrections.txt` or was typed in by a person. |

### B. The correction

| Column | Extracted from | Technical meaning | Meaning for the administrator |
|---|---|---|---|
| `from` | `corrections.applied[].from` | The text as it was before the correction. | What the transcriber wrote (the garbled form). |
| `to` | `corrections.applied[].to` | The replacement text (a word, phrase, or bracketed marker). | What the transcript now says. |
| `rule` | `corrections.applied[].rule` | The rule string that fired, e.g. `Rookmacher => Rookmaaker`, or a `manual:` entry for a hand edit. | Which rule is responsible. This is the thing you change if the rule is wrong. |

### C. Reading area

| Column | Extracted from | Technical meaning | Meaning for the administrator |
|---|---|---|---|
| `context` | The segment plus its neighbours (`segment-1 .. segment+1`), sliced to about 20 words either side of `to` | The transcript text **as it now reads**, around the corrected term. | Read this first: it tells you at a glance whether the correction fits the sentence, and where to listen. Absence of `to` from the context means the lookup fell back to the segment start — check by ear. |

### D. Lifecycle and helpers

| Column | Source | Technical meaning | Meaning for the administrator |
|---|---|---|---|
| `audio` | Directory check: does `<pack>.mp3` exist? | `present` or `absent`. | Whether the recording is here to listen to. `review-correction.ps1` skips VLC when absent. |
| `status` | Typed by you, or script | Lifecycle of the row. Blank = open; `accepted`; `fixed`; `rejected`; `removed` by the script. | Where the row stands. See *Status vocabulary* below. |
| `note` | Typed by you | Free text. | Why you reached that decision, or what you changed. The evidence that would otherwise be lost. |
| `vlc` | Generated by the script | A ready-made VLC command line covering 10 s before the segment to 40 s after its start. | Paste into a terminal to listen. Normally you do not need it: `review-correction.ps1` runs it for you. |

### State transitions

| From | To | When | Who |
|---|---|---|---|
| blank | `accepted` | You checked the correction and it is right as it stands | You, in Excel |
| blank | `fixed` | You changed the transcript text to correct or revert it | You, after `sttpack fix-transcript` |
| blank | `rejected` | The rule should not have fired; fix pending in the rules file | You, in Excel |
| any | `removed` | The pack is no longer in the directory (row frozen) | `sttpack corrections-sheet --dir <dir>` |
| frozen | — | Never changed; stays in the frozen tail with its original values | — |

If a correction disappears from the ledger because the pack was re-transcribed or
a rule was removed, its row becomes frozen (`removed`) — that is the history of
what was once applied.

---

## Section 2 — Decisions this sheet informs

| # | Decision | Columns that inform it | Administration process triggered | Tools / scripts / programs |
|---|---|---|---|---|
| 1 | **Which correction to review next** | `row`, `status`, `pack`, `segment`, `manual` | Open the sheet in Excel, filter `status` blank, take the top numbered row. Note its `row`. | `sttpack corrections-sheet --dir <dir>` (rebuild, carry status/note, number); Excel. |
| 2 | **Verify the correction against the audio** | `pack`, `segment`, `start`, `start_s`, `audio`, `rule`, `from`, `to`, `context`, `note`, `row` | Run `review-correction.ps1 -Row N`. VLC plays the window; gVim opens the markers file at the matching `(hh:mm)` line. Read the context, listen, and decide. | `scripts\review-correction.ps1`; `dist\sttpack.exe extract --format markers` (on demand; regenerates when older than the pack); VLC; gVim. |
| 3 | **Correct or revert transcript text within the segment** | `pack`, `segment`, `context`, `from`, `to`, `note` | Decide the exact words to find and replace. Dry-run first, then apply. The pack is rebuilt and verified; the correction is recorded as a `manual:` ledger entry. Set `status = fixed` with a `note`. | `review-correction.ps1 -Row N -Find "…" -Replace "…" -DryRun` then without `-DryRun`; `dist\sttpack.exe fix-transcript`; `dist\sttpack.exe verify`; `scripts\verify-all.ps1`. |
| 4 | **Mark unrecoverable speech or music** | `context`, `audio`, `to`, `note` | After listening: short garbled speech → replace with `[unintelligible]`; sung/instrumental passage → `[Music]`. **Check the pack's loop spans still exist** if you replace music text (the span drives the abstract exclusion). Set `status = fixed`; explain in `note`. | `dist\sttpack.exe fix-transcript … --replace "[Unintelligible]"` / `"[Music]"`; inspect `loop.spans` via `sttpack info` or JSON; `scripts\verify-all.ps1`. |
| 5 | **Accept the correction unchanged** | `context`, `rule`, `to`, `note` | Confirm the phrase reads correctly (and, where needed, listen). Leave the text alone. Set `status = accepted`; note where useful. | Excel edit. |
| 6 | **Narrow or remove a rule that over-applies** | `rule`, `from`, `to`, `manual`, `context`, `pack`, `note` | A global rule is damaging correct text in some lectures (e.g. `Pontius => Pontus` is right in 1 Peter 1 but wrong in *Baptism & the Body*). Revert the affected packs with `fix-transcript` (replace `to` back to `from`); in `corrections.txt`, delete the rule or narrow its wording; re-run the sheet builder and the report to confirm. | Text editor on `data\corrections.txt` / `dist\corrections.txt`; `dist\sttpack.exe fix-transcript …`; `scripts\corrections-report.ps1 -Rules dist\corrections.txt`; `scripts\sttpack corrections-sheet --dir <dir>`. |
| 7 | **Apply new rules to existing packs** | — (the rules file) | After adding rules: re-run the rules over every pack, verify, rebuild the sheet, review the newly created rows. | `dist\sttpack.exe apply-corrections <pack> --rules dist\corrections.txt` (loop over `*.stt.json`); `scripts\verify-all.ps1`; `scripts\sttpack corrections-sheet --dir <dir>`; `scripts\corrections-report.ps1`. |
| 8 | **Find dead rules and tidy the rules file** | — (loaded vs fired rules) | Run the report with `-Rules`; compare rules loaded to rules fired; delete or reword rules that never fire. | `scripts\corrections-report.ps1 -Rules dist\corrections.txt`. |
| 9 | **Validate pack integrity after any edit** | — (pack integrity) | Run the verify pass. Every pack must report "internally consistent". | `scripts\verify-all.ps1`; `dist\sttpack.exe verify`. |
| 10 | **Handle missing audio** | `audio = absent` | A row with `audio = absent` has no recording in the directory — locate or restore the MP3, or accept the correction from context alone. | Manual directory check; `review-correction.ps1` skips VLC. |
| 11 | **Close the corrections pass and run abstracts** | all rows non-blank; `status` | When no active rows are open, the corrections pass is closed. Run the summariser; packs whose transcript changed become **stale**, so abstracts regenerate. Then the grounding check and sign-off. | `dist\summarise.exe` (staleness-aware; guard protects `reviewed` abstracts); `dist\sttpack.exe fix-abstract`; `dist\sttpack.exe ungrounded --dir … --csv …`; `dist\sttpack.exe mark-reviewed`. |
| 12 | **Check abstracts against the corrected transcript** | — (abstract vs transcript) | After abstracts exist, list names in abstracts that are absent from their transcript; fix or confirm each. | `dist\sttpack.exe ungrounded --dir … --csv …`. |

### Status vocabulary

| `status` | Meaning |
|---|---|
| *(blank)* | Open — not yet reviewed |
| `accepted` | Correction reviewed; transcript unchanged |
| `fixed` | Transcript text was changed (corrected, reverted, or replaced by `[Music]` / `[unintelligible]`) |
| `rejected` | The rule should not apply here; a rules-file change is pending or done |
| `removed` | Pack no longer in this directory (frozen history) |

### Editing rules for the transcript

These apply to every `fix-transcript` edit made from this sheet:

- **Edit within one segment only.** Never move words across a segment boundary. Segment timestamps are the time map to the audio.
- **Never edit `.markers.txt`.** It is a derived view, regenerated from the pack.
- **Edit only through `sttpack fix-transcript`**, which rebuilds the transcript, records a `manual:` ledger entry, and re-stamps the pack.
- **Never invent a name, title or content.** If a name is unclear, listen; if it is not recoverable, `[unintelligible]`. Never supply a name from outside the recording.
- **Bracketed markers** use square brackets: `[Music]`, `[unintelligible]`. They state a fact about the audio; they are not a summary and not a way to tidy up a decoder loop.
- **A decoder loop is not fixed here.** A repeated loop is handled by the loop triage process (rerun with `-NoContext`), not by replacing its text.
- **Watch the loop span.** Replacing repetitive music text with `[Music]` can dissolve a `trigger=music` span — and the span is what excludes those minutes from the abstract. If the span disappears, revert or accept the text as is.
- **Re-run `verify-all.ps1` after the session.** A pack with a corrected transcript that no longer verifies must be restored from `corrections-backups\`.

### The order the process runs in

1. Transcribe → corrections from the rules file are applied and recorded in each
   pack's `corrections.applied[]`.
2. `.\scripts\sttpack corrections-sheet --dir <dir>` → the sheet, active rows numbered `1..N`.
3. For each open row: `.\scripts\review-correction.ps1 -Row N` → listen and read.
4. Decide: set `status = accepted`; or fix text
   (`review-correction.ps1 -Row N -Find … -Replace …`, then `status = fixed`);
   or flag a bad rule (`status = rejected`, then edit the rules file).
5. Re-run `sttpack corrections-sheet --dir <dir>` → status/note carried forward; rows whose
   pack has left become `removed`.
6. `.\scripts\verify-all.ps1` → 0 failures.
7. When no active rows are open: run the summariser, the grounding check, and
   sign off.
