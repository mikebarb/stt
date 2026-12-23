# `triage.csv` — Field Reference and Decision Guide

**What it is.** `triage.csv`, written into the audio directory by `sttpack triage-sheet --dir <dir>`,
is the worklist for reviewing detected problem regions (repetition loops, music,
off-microphone passages) and the record of what was decided about each one. It is
rebuilt from the code packs (`<stem>.stt.json`) every time you run the script;
anything you type into the `decision`, `note` and `status` columns is carried
forward across rebuilds.

**Two parts of the file.**

- **Active rows** — numbered `1..N` in the `row` column, sorted by priority. These
  are the rows `sttpack review --csv out\triage.csv --row N` selects.
- **Frozen rows** — appended after the active rows. They are history: a span that
  no longer exists (`resolved`) or whose pack has left the directory (`removed`).
  They keep the values they had when frozen.

**Safe editing.** Close the file in Excel before re-running `sttpack triage-sheet --dir <dir>` (an
open file blocks the export loudly). Each rebuild writes a timestamped copy to
`triage-backups\triage-yyyymmdd-hhmmss.csv`, so no earlier version is overwritten.
Only `decision`, `note` and `status` are carried forward; do not rename them, and
do not expect extra columns you add in Excel to survive a rebuild.

---

## Section 1 — Column reference

### A. Identity and location

| Column | Extracted from | Technical meaning | Meaning for the administrator |
|---|---|---|---|
| `row` | Assigned by `sttpack triage-sheet --dir <dir>` | 1-based position of an active row in the sorted worklist. Blank on frozen rows. | The number to type in `sttpack review --csv out\triage.csv --row N`. Use this, not the spreadsheet's own row number, which is offset by the header. |
| `pack` | `source.file`, with the `.mp3` extension removed | The audio stem. Also the name of the pack file (`<pack>.stt.json`) and of the MP3 (`<pack>.mp3`). | The lecture's name. |
| `span` | 1-based ordinal of the entry in `loop.spans[]` | Which detected region within this lecture (first, second, …). | "Which region of the lecture". A row is identified by `pack` + `span`. |
| `start_s` | `loop.spans[i].start` | Start of the region, seconds from the start of the recording. | Where the problem begins in the recording. |
| `end_s` | `loop.spans[i].end` | End of the region, seconds. | Where it ends. |
| `dur_s` | `end_s − start_s` | Length of the region in seconds. | How long the suspect passage lasts. A long region at a low speaking rate is a strong rerun candidate. |

### B. The detected region — quality metrics

| Column | Extracted from | Technical meaning | Meaning for the administrator |
|---|---|---|---|
| `wpm` | `loop.spans[i].words_per_minute` | Words per minute transcribed inside the region. | How fast the speech in that passage actually is. Roughly 50–90 wpm on an `unknown` trigger means possible decoder failure; 200+ wpm means several people talking at once; very low wpm on `music` means singing or an instrumental passage. |
| `density` | `loop.spans[i].density` | Local repetition density, 0–1: proportion of repeated words/n-grams inside the region (capped at 1.0). | How repetitive the text of this passage is. 1.0 means it is maximally repetitive — a loop. Lower values mean mild repetition or a short stutter. |
| `trigger` | `loop.spans[i].trigger` | Reason the detector marked the region. Values seen: `unknown`, `music` (others may appear as the detector evolves). | `music` = a genuine musical passage — part of the lecture, **do not rerun**. `unknown` = suspect repetition, evaluate by ear. |

### C. Lecture-level quality

| Column | Extracted from | Technical meaning | Meaning for the administrator |
|---|---|---|---|
| `flagged` | `loop.flagged` | Pack-level verdict from the detector. | `true` means this lecture produced a **WARNING** line in the transcription log. It is the priority indicator: look at flagged lectures first. `false` means the region was recorded but judged not a failure (e.g. music). |
| `pack_density` | `loop.density` | Overall repetition density for the whole lecture, 0–1. | How serious the repetition is across the lecture as a whole, not just this region. Above about 0.05 is suspicious for a lecture of normal length. |
| `loop_count` | `loop.count` | Number of repeated n-gram matches found in the lecture. | A count of how many times repetition was detected. Higher = more repetition. |
| `rep_seconds` | `statistics.repetition_seconds` | Total seconds covered by all detected spans. | Total recording time implicated. Includes music spans, so it is populated even when nothing is flagged. |
| `mean_conf` | `statistics.mean_token_confidence` | Mean token probability over the whole transcript, 0–1. | Overall transcription confidence. Below about 0.90 suggests difficult audio. Do not compare across lectures of very different length, and note that a successful rerun can lower it while improving the transcript. |
| `low_conf` | `statistics.low_confidence_tokens` | Number of tokens with probability below the confidence threshold (0.2). | Count of uncertain words. A high count is another sign the audio was hard. |

### D. Provenance

| Column | Extracted from | Technical meaning | Meaning for the administrator |
|---|---|---|---|
| `model` | `model.name` | Model identifier that produced the transcript (e.g. `small.en-q5_1`). | Which transcription model made this transcript. Informational; useful when comparing a rerun against the original. |
| `context` | `run.condition_on_previous_text` | Whether the run used preceding text as context. `true` = normal run; `false` = transcribed with `-NoContext`. | Shows whether this pack has been re-transcribed without context lookahead. Use it to confirm a rerun happened. |

### E. The administrator's own columns

| Column | Source | Technical meaning | Meaning for the administrator |
|---|---|---|---|
| `decision` | Typed by you | Free text. Recommended vocabulary: `rerun`, `keep-music`, `keep-offmic`, `keep-other`. | What you decided to do about this region. |
| `note` | Typed by you | Free text. | Why you decided it. This is the evidence that would otherwise be lost — fill it in, especially for "keep" decisions. |
| `status` | You or the script | Lifecycle of the row: blank (open), `accepted`, `resolved`, `removed`. | Where the row stands: still to do, signed off by you, the span is gone, the pack has left the folder. Set `accepted` yourself; the script sets the other two. |

### F. Lifecycle and evidence (written by the script)

| Column | Source | Technical meaning | Meaning for the administrator |
|---|---|---|---|
| `audio` | Directory check: does `<pack>.mp3` exist? | `present` or `absent`. | Whether the audio is still there to listen to. `review-span.ps1` warns and skips VLC when absent. |
| `status_utc` | Clock at the moment the row was frozen | Timestamp `yyyymmddhhmmss`. | When the row became history. |
| `now_spans` | `loop.spans` count in the pack at resolution | How many spans the pack has now. | For a `resolved` row: `0` means the rerun cleared every span. |
| `now_density` | `loop.density` in the pack at resolution | Overall density of the pack now. | For a `resolved` row: the outcome measure. Comparing it with the original `pack_density` shows whether the rerun paid. Blank on `removed` rows, because the pack has gone. |

### G. Script helpers (last two columns — used by `review-span.ps1`, not for reading)

| Column | Source | Technical meaning | Meaning for the administrator |
|---|---|---|---|
| `vlc` | Generated by the script | A ready-made VLC command line with the playback window padded (10 s before, 20 s after the span). | Paste into a terminal to listen to the region. Normally you do not need it — `review-span.ps1` runs it for you. |
| `vim_search` | First ~6 words of the first transcript segment at or after `start_s` | Text used to locate the region in the markers file. | A fallback locator. The normal locator is the `(hh:mm)` timestamp line in the markers file, which is exact; use this only if the marker file has no timestamps. |

### State transitions (how columns change)

| From | To | When | Who |
|---|---|---|---|
| blank | `accepted` | You have reviewed the region and keep it | You, in Excel |
| blank or `accepted` | `resolved` | The pack is present but this span no longer exists (rerun cleared it) | `sttpack triage-sheet --dir <dir>` |
| blank or `accepted` | `removed` | The pack is no longer in the directory | `sttpack triage-sheet --dir <dir>` |
| frozen | — | Never changed; the row stays in the frozen tail with its original values | — |

If a span later reappears in a restored pack, it comes back as an active row:
`status` is cleared, but the previous `decision` and `note` are kept so you can see
what you thought last time.

---

## Section 2 — Decisions this sheet informs

| # | Decision | Columns that inform it | Administration process triggered | Tools / scripts / programs |
|---|---|---|---|---|
| 1 | **Which region to review next** | `status`, `flagged`, `pack_density`, `density`, `trigger`, `wpm`, `row` | Open the sheet, filter to `status` blank, take the top active row (flagged lectures first, then the highest density). Note its `row` number. | `sttpack triage-sheet --dir <dir>` (writes and sorts the sheet); Excel filter; `row` used by the next step. |
| 2 | **Review the region against the audio** | `pack`, `span`, `start_s`, `end_s`, `audio`, `vlc`, `vim_search`, `row` | Run `sttpack review --csv out\triage.csv --row N`: it regenerates the markers file if missing or stale, opens Vim at the right `(hh:mm)` line, and starts VLC at the padded start of the region. If `audio` is `absent`, VLC is skipped with a warning. | `scripts\review-span.ps1`; `dist\sttpack.exe extract --format markers`; gVim; VLC. |
| 3 | **Re-transcribe the region (`rerun`)** | `trigger` = `unknown`, `wpm` 50–90, `density` high, `dur_s`, `flagged`, `context` = `true` | Listen to the region. If it is not recoverable speech, record `decision = rerun` and a `note`. Copy the MP3 to `batch_rerun`, run the batch there with `-NoContext -Force`, sttpack compare --dir batch_run --against batch_rerun + --stem. Re-run `sttpack triage-sheet --dir <dir>` — the row becomes `status = resolved` with `now_spans` and `now_density`. | File copy; `scripts\run-retranscribe.ps1`; markers comparison or `sttpack triage-sheet --dir <dir>` against `batch_rerun`; `scripts\verify-all.ps1`; `dist\sttpack.exe verify`. |
| 4 | **Keep because it is music** | `trigger` = `music`, `wpm` low, `density`, `note` | Listen to confirm it is a song or instrumental passage. Record `decision = keep-music` and a `note`; set `status = accepted`. No transcription change. The summariser already excludes music spans from the abstract. | Excel edit; no script. Exclusion applied automatically by `summarise.exe` (`internal\summary` Clean). |
| 5 | **Keep because it is competing voices / off-microphone** | `trigger` = `unknown`, `wpm` high (roughly 200+), `density`, `audio`, `dur_s` | Listen to confirm it is audience discussion or off-mic talking, not a decoder loop. Record `decision = keep-offmic` and a `note`; set `status = accepted`. | `review-span.ps1` for the listen; Excel edit. |
| 6 | **Accept the transcript unchanged** | The reviewed region; `note` | When the text reads correctly, set `status = accepted`. Put a short reason in `note` where useful. | Excel edit. |
| 7 | **Verify a rerun paid off** | `status` = `resolved`, `now_spans`, `now_density`, `pack_density`, `decision` = `rerun`, `note` | Look at the frozen tail: a `resolved` row shows the triggering density and the resulting `now_spans`/`now_density`. Use it to judge whether `-NoContext` reruns are worth repeating across the corpus. | Excel filter `status = resolved`; no script. |
| 8 | **Handle missing audio** | `audio` = `absent` | A row still active with `audio = absent` means the MP3 is not in the directory. Locate or restore the audio; if the lecture has been promoted out, the pack should follow. | Manual directory check; `review-span.ps1` skips VLC; `run-batch.ps1` reports incomplete files. |
| 9 | **Close transcription and move to the abstract stage** | All active rows `accepted` (or none remaining), frozen counts, `status` | When the active worklist is empty (everything accepted or history), transcription review is closed. Run the summariser over the batch, then the grounding check, then finalise and move the packs onward. | `dist\summarise.exe`; `dist\sttpack.exe ungrounded --dir … --csv …`; `dist\sttpack.exe mark-reviewed`; `scripts\verify-all.ps1`; move to `finalised`. |
| 10 | **Validate packs after any rerun or correction** | Not a sheet column — pack integrity | Run the verify pass after promoting a rerun pack or editing anything. Every pack must report "internally consistent". | `scripts\verify-all.ps1`; `dist\sttpack.exe verify`. |
| 11 | **Detect duplicate recordings** (catalogue-level) | Not a triage column — `source.audio_hash` from the packs | A separate check on the packs (not the triage sheet): group by `audio_hash` to find identical audio under two catalogue numbers. | One-off PowerShell over `*.stt.json`; catalogue/deduplication decision. |

### Decision vocabulary (recommended, keep to a small fixed set)

| `decision` | Meaning |
|---|---|
| `rerun` | Re-transcribe the lecture with `-NoContext` and compare |
| `keep-music` | Genuine music — do not rerun |
| `keep-offmic` | Competing or distant voices — do not rerun |
| `keep-other` | Reviewed and kept for another reason stated in `note` |
| *(blank)* | Not yet decided |

| `status` | Meaning |
|---|---|
| *(blank)* | Open — not yet reviewed |
| `accepted` | Reviewed and signed off by the administrator |
| `resolved` | The span no longer exists in a present pack (rerun cleared it) |
| `removed` | The pack is no longer in this directory (frozen history) |

### The order the process runs in

1. Transcribe → the packs exist, nothing in the sheet yet. `flagged` tells you who needs attention.
2. `sttpack triage-sheet --dir <dir>` → the sheet, active rows numbered `1..N`.
3. For each active row: `sttpack review --csv out\triage.csv --row N` → listen and read.
4. Record `decision`, `note`; set `status = accepted` — or take a `rerun` path (copy to `batch_rerun`, run `-NoContext -Force`, compare, promote).
5. `sttpack triage-sheet --dir <dir>` again → decisions carried forward; cleared spans move to `resolved` with `now_spans`/`now_density`; packs that left → `removed`.
6. When no active rows remain: close transcription, run abstracts, verify, finalise.
