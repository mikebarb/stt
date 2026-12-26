## 15. Genre and keyword tagging

Every pack carries a **tags** block: one genre code plus four keyword arrays
(topics, people, works, scripture). The genre is seeded from the library's own
MP3 metadata, so the assignment matches the internal catalogue by construction;
the keywords come from the transcript and are grounded against it. Everything
runs through the local LLM — one or two calls per pack, about 20–60 s.

### 15.1 What is in the tags block

| Field | Meaning |
|---|---|
| `genre.code` | the catalogue genre (e.g. `06b`, `11e`) |
| `genre.confidence` | 1.00 when seeded from the library metadata or decided from the title; the model's own estimate otherwise |
| `genre.source` | `library` (from MP3 metadata), `title` (decided from the title's form), or empty (the model's judgement) |
| `genre.reason` | one sentence of provenance — for a seeded pack it also records the model's own suggestion |
| `topics` | 5–8 lower-case concept terms (`idolatry`, `calling`) |
| `people` | figures discussed, never the speaker |
| `works` | books, films, musical works, paintings |
| `scripture` | biblical books or passages, canonical form (`1 Peter`, `Hosea 2`) |
| `ungrounded` | keyword terms not found in the transcript — review candidates |
| `prompt_version` | e.g. `tags-v7`; `--upgrade` regenerates where it differs |
| `source_text_sha256` | the transcript the tags were written against — the same staleness rule as the abstract |
| `reviewed` / `reviewed_utc` | human sign-off |

Precedence, in order: **library metadata wins where it exists; otherwise the
title decides when it names a Bible book, an Old/New Testament, or an art form;
otherwise the model judges.** This is the migration rule: the pack's genre
matches the internal site from day one, and the model's opinion is never
discarded — it lives in `reason` for the day the library revises its list.

### 15.2 Prerequisites

| Item | Where | Notes |
|---|---|---|
| `genres.txt` | runtime folder (beside `corrections.txt`) | the genre taxonomy, copied from the repo's `data\genres.txt`; a missing file is a hard error |
| `out\library-genres.csv` | `<working folder>\out\` | produced once by `export-mp3-genre.ps1` from the MP3 metadata; a missing file is not an error — tagging proceeds without seeding |
| `llama-server` | `.\start-llm.ps1` | the run aborts immediately with a clear message if the server is not reachable |

### 15.3 Running the tagging stage

```powershell
cd C:\Users\Barbara\labri_audio_files\stt

# one-off: export the library's genre from the MP3 metadata
.\export-mp3-genre.ps1 -Dir batch_transcribed

.\start-llm.ps1
Invoke-RestMethod "http://127.0.0.1:18432/health"

# the whole folder (resumable; fresh packs are skipped)
.\sttpack.exe tags --dir batch_transcribed

# or a single pack
.\sttpack.exe tags --pack "batch_transcribed\<stem>.stt.json"
```

Useful flags: `--upgrade` (re-tag packs whose `prompt_version` differs),
`--force`, `--regenerate-reviewed`, `--limit N`, `--debug` (print each raw
model reply to stderr), `--genres FILE`.

Each pack logs one line:

```text
done <stem>: genre 06b (1.00) topics 3 people 8 works 3 scripture 2, ungrounded 1, 17s
```

`(1.00)` on a library-seeded pack confirms the seed applied. The run ends with
a histogram of the codes assigned and the catchall rate:

```text
genres: 06b=6 11e=5 11a=1 ...
catchall 11h: 3 (1.2%)
```

`11h` is the arts catchall. A high rate would mean the taxonomy has a hole; a
low rate (the current corpus: ~1%) means the taxonomy covers the material.

### 15.4 The review pass — `sttpack tags-review`

```powershell
.\sttpack.exe tags-review --dir batch_transcribed
```

Writes `out\tags-review.csv`, one row per tagged pack, **sorted with the rows
most needing a human first**:

1. unknown or missing genre code,
2. model-assigned genre that disagrees with the library metadata (`agrees = no`),
3. same-family but different subcode (`agrees = family`),
4. confidence below the threshold (`--threshold`, default 0.6),
5. the `11h` catchall,
6. everything else.

Columns: `file`, `genre_code`, `genre_name`, `confidence`, `alternative`,
`library_genre`, `agrees`, `reason`, `ungrounded`, `reviewed`, `status`, `note`.
`status` and `note` carry forward on every rebuild, with date-stamped backups
in `out\tags-backups\` — the same working-record rules as `triage.csv` and
`corrections.csv`: **do not delete the sheet**; the builder reads it before
rewriting it.

The run summary prints the agreement line:

```text
library genres: 245 row(s) loaded
agreement  : 243 exact, 0 same-family, 0 disagree, 2 without library genre
```

### 15.5 The human pass, step by step

1. **Filter the sheet** to `ungrounded` non-empty and work those rows first —
   they are the terms the model supplied that the transcript does not contain.
   Most are inflections or obvious rewordings; correct or accept by eye.
2. **Rows with `agrees = no`** are model-vs-library disagreements. With
   seeding on, a seeded pack cannot disagree — so any `no` row is either a pack
   without library metadata, or a pre-seeding tag awaiting `--upgrade`.
3. **`agrees = family`** rows are worth a glance: same section, different
   subcode. The library's choice is the published one; note the model's
   alternative in `note` if it is interesting.
4. **Inspect a pack** without opening the JSON:

   ```powershell
   .\sttpack.exe info "batch_transcribed\<stem>.stt.json"
   ```

   The tags block shows the genre with its source, the keyword counts, the
   ungrounded terms, the prompt version and the review state.

5. **Sign off a pack** after checking it:

   ```powershell
   .\sttpack.exe mark-tags-reviewed "batch_transcribed\<stem>.stt.json"
   ```

   This sets `reviewed`, stamps `reviewed_utc`, re-syncs the source hash and
   bumps `updated_utc`. From then on the tags are protected: the summariser of
   tags (`tags --upgrade` aside) will not overwrite them silently, and a
   transcript edit makes them stale-and-reviewed, the same guard as abstracts.

**Read before you mark** applies here as everywhere: `mark-tags-reviewed` is
an assertion that a person has checked the genre and the keyword arrays.

### 15.6 Regeneration and staleness

The tags block follows the same lifecycle as the abstract:

| Event | Effect |
|---|---|
| transcript edited (`fix-transcript`, `review`, corrections) | tags become **stale** (hash differs) |
| `sttpack tags --dir ...` (plain) | regenerates stale packs |
| `--upgrade` | regenerates packs whose `prompt_version` differs |
| reviewed and stale | skipped with a warning unless `--regenerate-reviewed` |

So after a transcript-correction pass, one plain `tags` run refreshes exactly
the packs whose text changed — no bookkeeping to remember.

### 15.7 Troubleshooting

| Symptom | Cause | Remedy |
|---|---|---|
| `server … not reachable (run start-llm.ps1 first)` | llama-server down | start it; the run aborts in seconds rather than failing pack by pack |
| `reply is not a JSON object: unexpected EOF` | the model's reply was cut at max_tokens mid-array | rebuild first (a stale exe silently reverts the token budget); the reply is then salvaged or retried automatically |
| a pack's `done` line shows the model's code, not the library's | no `out\library-genres.csv`, or the pack's `source.file` does not match any MP3 name in it | run `export-mp3-genre.ps1 -Dir <folder>`; check the filename join |
| `genres=70` but you expected another count | the taxonomy file was edited | `genres.txt` must mirror the library's list; check for leftover or missing lines |
| `tags-review` prints `library genres: not loaded …` | malformed or missing CSV | the diagnostic names the reason; re-export if needed |
| every confidence is 0.95 on model-judged packs | the 3B model's confidence carries little signal | expected; the library seed bypasses it wherever metadata exists |
