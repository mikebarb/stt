# Transcription, triage and rerun workflow

Status: procedures under development. Scripts are parked deliberately — the
process is being walked manually first so that any automation encodes a
procedure that is understood rather than merely convenient.

## 1. Vocabulary

| Term | Meaning |
|---|---|
| pack | `<stem>.stt.json`, schema `stt-pack/1`. Authoritative. |
| markers | `<stem>.markers.txt`. A readable rendering of the pack's segments. Regenerable. |
| index | `transcripts.index.jsonl`. One JSON object per pack, all fields read from the pack. Regenerable. |
| span | A region of `loop.spans[]` — a repetition, music, or off-mic region. |
| density | `loop.density`. Repetition measure. The primary quality signal. |
| rerun | Re-transcription with `-NoContext` (`run.condition_on_previous_text = false`). |

## 2. Canonical artefacts

The pack is the only authoritative record. Everything else is a view over it:

- markers, `.txt`, `.timestamp.txt`, `.srt`, `.vtt`, `.json`, `.audit.txt`
- `stt-slim/1` (browser projection, `<stem>.slim.json`)
- `transcripts.index.jsonl`
- abstracts compilation

Any of these can be regenerated from the pack. A second copy on disk is a
staleness risk, not a backup.

## 3. Manual workflow (as currently practised)

### 3.1 Transcribe

    run-batch.ps1 -Dir batch_run

Writes the pack, the markers file, and a timestamped log into the audio
directory.

### 3.2 Triage

a. Pull out the repetition spans.
b. Open the markers file in vim and move to the repetition region.
c. Open the MP3 in VLC and listen to that region.
d. Decide whether the region warrants a rerun.

Decision rule established from the earlier corpus:

| Span rate | Trigger | Verdict |
|---|---|---|
| 50-90 wpm | `unknown` | rerun candidate |
| low | `music` | genuine singing — do not rerun |
| 200+ wpm | `unknown` | competing off-mic voices — do not rerun |

Judgement is manual because only the listener can tell a sung passage from a
decoder failure, and a repeated audience shuffle from a failure.

### 3.3 Stage the reruns

a. Copy the MP3 into `batch_rerun`.
b. Bulk run against `batch_rerun` with `-NoContext`.

### 3.4 Compare and promote

a. Open the original markers, the rerun markers, and the MP3. Compare against
   the audio to decide which reflects reality best.
b. If the rerun is not better, delete all files for that item from
   `batch_rerun`.
c. Once every comparison is done:
   i. delete the MP3s from `batch_rerun`
   ii. move the remaining files back into `batch_run`, overwriting

### 3.5 Finalise

`batch_run` becomes the final form. The pack and the markers are kept; other
derived formats are removed.

## 4. Comparison guidance

A whole-file diff between the original and the rerun is not informative.
`-NoContext` changes decoding for the entire file, so segmentation and
punctuation shift throughout and hundreds of differences appear on a lecture
where the rerun is clearly better.

Compare in this order:

1. **The numbers.** `loop.density` before and after is decisive. Mean token
   confidence is not: a rerun that recovers a hard passage usually *lowers* it,
   because recovered speech scores below average while the repeated filler it
   replaced scored well above it.
2. **The flagged region only.** Print the old text and the new text over the
   same timestamps. This is the comparison the listener is actually judging.
3. **Two unaffected regions.** Confirm the rerun did no harm outside the
   target area.

## 5. Ground rules learned

- Density first, transcript second, abstract third, sign-off last. An abstract
  written from a loop-damaged transcript is accurate and wrong simultaneously.
- `loop.density` above 0.05 on a lecture of this length means the transcript
  is probably damaged.
- A rerun changes the whole file, not only the looped region.
- Judge on density, not confidence.
- A speaker's self-correction is faithful transcription. Leave it.
- A name in an abstract absent from the transcript is a defect. A name in a
  transcript that looks wrong may be correct — listen before changing it.
- Never supply a name or title from outside the recording.
- Mean token confidence is not comparable across unequal transcripts.

## 6. Files to keep

Keep: the MP3, the pack, the markers file, the run logs.
Remove: every other derived format, once the pack is settled.

Run logs are retained deliberately. The work is CPU-intensive and slow, and the
logs are the record of what was done.

## 7. Two-phase upload to the web site

The web site receives transcripts first, abstracts later.

### Phase 1 — transcripts only

Upload the MP3 and the slim projection. The pack has no `summary` block yet.

### Phase 2 — abstracts added

After the abstract work, upload the pack and slim again. The catalogue entry
is updated in place.

### What the publisher must handle

| Field | Phase 1 | Phase 2 |
|---|---|---|
| `abstract` | `""` | populated |
| `abstract_sha256` | `""` | 64-char hex |
| `reviewed` | `false` | `true` |
| `stt_sha256` | hash of the transcript-only pack | different hash — the pack changed |
| `slim_sha256` | hash of the transcript-only slim | different hash |

The hash change on Phase 2 is a consequence of the abstract being stored inside
the pack, and it is expected. It does not indicate a change to the transcript.

The publisher therefore needs an **update** path, not only a create path:
existing objects are replaced and the catalogue entry is patched.

The empty-string sentinel for `abstract_sha256` should be handled explicitly by
consumers: empty means "no abstract yet", never the SHA-256 of empty bytes.

## 8. Streamlining — parked, not discarded

The following were designed and are held here for use once the manual
procedure is settled:

- `sttpack loops --dir DIR [--csv] [--threshold N]` — span triage table with
  decision columns, one row per span, carrying start, end, duration, speaking
  rate, density, trigger, a ready-to-paste VLC command and a search phrase for
  the markers file.
- `sttpack index --dir DIR --out transcripts.index.jsonl` — regenerate the
  index from the packs.
- `sttpack extract --format all` — write every format in one call.
- `sttpack slim` — project a pack to `stt-slim/1`.
- A promotion script that archives the before-state, moves winners, and refuses
  to carry the partial index across.
- A rerun-decision CSV in `data/` recording `promote` / `reject-music` /
  `reject-offmic` / `reject-worse` / `reject-same` with a note, so the
  reasoning survives the run.
- A stale-derived-file check, comparing markers and pack modification times.

## 9. Open questions

- Whether the markers file carries per-line timestamps. This determines
  whether the triage table emits line numbers or search phrases.
- Whether `batch_rerun` pack filenames match `batch_run` exactly, or differ
  by model tag.
- The release build configuration for the portable executables:
  `GGML_NATIVE=OFF` with AVX2/FMA/F16C, `-ldflags "-s -w"`, plus code signing.
