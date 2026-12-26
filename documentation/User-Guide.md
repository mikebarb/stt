# STT User Guide

*Final issue — 23 December 2026. Covers transcription, review and repair, abstract generation and the accepted stages. Issued with the Step 5 tooling (hard links, `run-retranscribe.ps1`, `sttpack compare`).*

---

## 1. What the system does

Three stages, each producing a file the next reads:

| Stage | Program | Input | Output |
|---|---|---|---|
| Transcribe | `transcriber.exe` | `.mp3` / `.wav` | `<stem>.stt.json` (a *pack*) |
| Review & repair | `sttpack.exe` | pack | corrected pack (+ derived formats) |
| Summarise | `summarise.exe` | pack | abstract attached inside the pack |

The pack is the unit of work and the single source of truth. Everything else — transcripts in six formats, audit reports, worklists, browser projections, abstracts — is derived from it or attached to it. No stage ever edits a derived file by hand.

Everything runs locally: whisper.cpp for speech-to-text, a local `llama-server` for abstracts. No cloud service is contacted at any point.

---

## 2. Two folders: the development repo and the runtime folder

**Development repo** (VS Code, GitHub) — source code and the source of truth for the operational scripts:

```text
C:\Users\Barbara\docker\stt\
  cmd\  internal\  third_party\  documentation\
  scripts\                  run-transcribe.ps1, run-summarise.ps1, start-llm.ps1,
                            verify-all.ps1, Sync-Mp3Directories.ps1,
                            Convert-CopiesToHardLinks.ps1, run-retranscribe.ps1,
                            build-all.ps1, loops.py, wer.py, archive\
  dist\corrections.txt      source of truth for the global correction rules
  models\ggml-small.en-q5_1.bin
```

**Runtime folder** (operations) — where the administrator works:

```text
C:\Users\Barbara\labri_audio_files\stt\
  transcriber.exe  sttpack.exe  summarise.exe
  run-transcribe.ps1  run-summarise.ps1  start-llm.ps1
  verify-all.ps1  Sync-Mp3Directories.ps1
  Convert-CopiesToHardLinks.ps1  run-retranscribe.ps1
  corrections.txt
  models\ggml-small.en-q5_1.bin
  batch_run\          MP3s for the transcription batch (hard links to master)
  batch_rerun\        candidate re-transcriptions (context lookahead off)
  batch_transcribed\  packs accepted for summarisation
  finalised\          packs whose abstract has been accepted
  finalised\text\     plain-text extracts of finalised lectures
```

`build-all.ps1` (run from the repo) builds the three executables straight into the runtime folder:

```powershell
cd C:\Users\Barbara\docker\stt
go test ./internal/... ./cmd/...
.\scripts\build-all.ps1
```

It writes `transcriber.exe`, `sttpack.exe` and `summarise.exe` into `C:\Users\Barbara\labri_audio_files\stt\`, prints their sizes, and refreshes the operational scripts. It never touches `batch_run\`, `batch_transcribed\`, `corrections.txt` or `models\`.

**All operational commands are run from the runtime folder**, with relative paths:

```powershell
cd C:\Users\Barbara\labri_audio_files\stt
```

---

## 3. The `out\` convention

Each working folder keeps the root clean — only `*.mp3` and `*.stt.json` (plus any requested derived formats) — and puts **shared, folder-level artefacts** in an `out\` subfolder:

```text
batch_run\
  <stem>.mp3  <stem>.stt.json
  out\
    file-sync-report.csv          (written by Sync-Mp3Directories.ps1)
    convert-links-report.csv      (written by Convert-CopiesToHardLinks.ps1)
    transcribe-20261222-101500.log
    transcripts.index.jsonl
    triage.csv
    triage-backups\triage-20261222-101500.csv
    corrections.csv
    corrections-backups\...
    summarise-queue.txt
```

Rule: **per-item artefacts go beside the pack** (`.txt`, `.timestamp.txt`, `.markers.txt`, `.srt`, `.vtt`, `.json`, `.audit.txt`, `.stats.json`, `.slim.json`); **shared artefacts go in `out\`**.

Of the files in out\, two are working records rather than regenerated output — triage.csv and corrections.csv, which hold administrator decisions and notes. Treat them as data, not as reports: do not delete or hand-edit them in a way the builder cannot re-read (builders read the existing sheet before rewriting it).

---

## 4. Prerequisites

| Item | Where | Notes |
|---|---|---|
| `transcriber.exe` | runtime folder | whisper.cpp, static, no DLLs |
| `sttpack.exe` | runtime folder | pack administration |
| `summarise.exe` | runtime folder | abstract generation |
| model | `models\ggml-small.en-q5_1.bin` | default for batch work |
| `llama-server` | `.\start-llm.ps1` | listens on `http://127.0.0.1:18432` |
| VLC | installed | played by `sttpack review` and `sttpack compare` |
| gVim | installed | the review editor |
| `corrections.txt` | runtime folder | global phrase rules |
| Kaspersky exclusion | `C:\Users\Barbara\labri_audio_files\stt\` | the `.exe` build path |

`summarise.exe` and `sttpack.exe` must always be built from the same working tree: `sttpack review-abstract` shows what the summariser will see, and the two agree only if both carry the same exclusion rule. Rebuild all three together with `build-all.ps1`.

**Never run `transcriber.exe` and `llama-server` at the same time.** Both want six cores; the transcriber drops from about 2.7× realtime to roughly 1× when they compete.

---

## 5. Quick start

```powershell
cd C:\Users\Barbara\labri_audio_files\stt

# 1. bring MP3s into batch_run as hard links to the master (add -Copy to act)
.\Sync-Mp3Directories.ps1 `
    -PathSource 'C:\Users\Barbara\labri_audio_files' `
    -PathExceptions 'finalised' `
    -PathDestination 'batch_run' `
    -CopyLimit 20 -HardLink -Copy

# 2. transcribe (resumes; skips files that already have a pack)
.\run-transcribe.ps1 -Dir batch_run

# 3. build the triage worklist and work through it
.\sttpack.exe triage-sheet --dir batch_run
.\sttpack.exe review --csv batch_run\out\triage.csv --row 1

# 4. summarise the accepted folder (resumable)
.\start-llm.ps1
.\run-summarise.ps1 -Dir batch_transcribed -Review batch_transcribed\out\review-all.md

# 5. review each abstract side by side with its transcript
.\sttpack.exe review-abstract --dir batch_transcribed
```

---

## 6. Stage 1 — transcription

### Folder mode

```powershell
.\run-transcribe.ps1 -Dir batch_run [-Force] [-NoContext] [-All]
```

Validates the folder and model, runs `transcriber.exe` in batch mode, then rebuilds `batch_run\out\transcripts.index.jsonl`.

| Flag | Effect |
|---|---|
| `-Force` | re-transcribe files that already have a pack |
| `-NoContext` | decode each window independently — the re-run mode for looping transcripts |
| `-All` | also write the six transcript formats beside the pack (default: pack only) |

The script passes `-m <model> -audit 0.2 -on-interrupt finish` (and `-corrections corrections.txt` when present). `-on-interrupt finish` is what makes an overnight run safe: on Ctrl+C the transcriber finishes the current file and writes its pack before exiting.

### Single file

```powershell
.\run-transcribe.ps1 -File "C:\some\folder\lecture.mp3"
```

Writes the pack beside the audio (`-pack auto` when `-All` is not given), then rebuilds the index for that folder if it already holds packs.

The batch log is written to `<folder>\out\transcribe-<yyyymmdd-hhmmss>.log`. The final line reads `batch complete: N done, N skipped, N failed, total …`.

### Deciding whether a transcript is trusted

- **`mean_token_confidence`** — the average token probability. Below about 0.90, look at the transcript.
- **`loop.density`** — the fraction of the transcript the repetition detector considers repeated. Above 0.05 the transcript is probably damaged; the abstract built from it will be distorted.

Read the loop warning first, then the transcript, then the abstract.

---

## 7. Stage 2 — review and repair

The order is fixed: **density first, transcript second, abstract third, sign-off last.**

### 7.1 Triage sheet

```powershell
.\sttpack.exe triage-sheet --dir batch_run
```

Writes `batch_run\out\triage.csv`, one row per loop span across the packs. Decisions and notes typed into the `decision`, `note` and `status` columns carry forward on every rebuild, so the sheet is the working record. Vanished spans are frozen at the tail as `resolved` or `removed`. A date-stamped backup is written to `out\triage-backups\` on every rebuild. If a rebuild finds no active rows while the sheet has rows, it refuses unless `--allow-empty` is passed. Field reference: `documentation\Triage-Sheet.md`.

### 7.2 `sttpack review` — the repair tool

```powershell
.\sttpack.exe review --csv batch_run\out\triage.csv --row 3
.\sttpack.exe review batch_run\lecture___625.stt.json --at 24:04
```

Plays the audio in VLC (10 s before, 20 s after the span by default) and opens the transcript in gVim with the cursor on the target segment.

**Reading the editor file**

| Prefix | Meaning | Colour |
|---|---|---|
| `-!` | excluded: repeated or unintelligible audio | dark red |
| `-M` | excluded: music | blue |
| `-L` | excluded: laughter / audience noise | yellow |
| *(none)* | **included in the abstract** | normal |

The markers are exactly the rule the summariser applies: a marked line never reaches the model; an unmarked line does. The target segment is reversed.

**Editing the abstract's input**

- **Delete** a `-M` / `-L` / `-!` marker to bring that line back into the abstract.
- **Add** `-M`, `-L` or `-!` immediately before `[` to exclude a line the detector missed.

Leave everything to the right of `]` alone unless correcting text. Never delete, add, reorder or retype an `[index mm:ss]` prefix. Save and quit (`:wq`); the tool previews every change and asks `[y]es / [N]o / [e]dit again`.

| Markers as edited | Recorded in the pack |
|---|---|
| marker deleted inside a detected span | `loop.included` range |
| marker added outside any span | `loop.manual_excluded` range with its letter |

Both survive later text edits: the loop detector re-runs, but the recorded lists are preserved.

**Vim notes**

- Vim counts the `#` header: **Vim line = header lines + segment index + 1**. The reliable guide is the `[0372 24:04]` prefix.
- `:set number` shows line numbers; `:372` jumps to a line.
- Removing a marker from a block: `Ctrl-V`, move down, `l`, `x`.

### 7.3 Text corrections

| Situation | Tool |
|---|---|
| Same mishearing across many lectures | add a rule to `corrections.txt`; `apply-corrections` retro-applies |
| One-off, context-sensitive error | `fix-transcript` |
| Name in transcript that looks wrong but may be right | **listen** in `review` first |
| Wrong name in the **abstract** the recording never says | `fix-abstract` |

```powershell
.\sttpack.exe fix-transcript <pack> --find "Sura" --replace "Surat"
.\sttpack.exe fix-transcript <pack> --find "Sura" --replace "Surat" --dry-run
.\sttpack.exe apply-corrections <pack> --rules corrections.txt
```

`fix-transcript` is whole-word by default; `--substring` opts into matching inside words. Every edit is written to `corrections.applied` with `manual:` provenance.

**Correct the pack, never re-transcribe for a typo.**

### 7.4 Corrections sheet

```powershell
.\sttpack.exe corrections-sheet --dir batch_run
```

Writes `batch_run\out\corrections.csv`, one row per applied correction with context and a VLC command. `status` and `note` carry forward; rows whose correction is gone freeze at the tail as `removed`. Backups in `out\corrections-backups\`. Field reference: `documentation\Corrections-Sheet.md`.

### 7.5 Grounding check

```powershell
.\sttpack.exe ungrounded --dir batch_transcribed --csv out\ungrounded.csv
```

Lists capitalised words in abstracts absent from both the transcript and the title. The defect it catches is a **fabricated name in an abstract**. Asymmetry:

- name in the **abstract** absent from the transcript → remove it;
- name in the **transcript** that looks wrong may be correct → listen first;
- a speaker's **self-correction** is faithful transcription → leave it;
- never supply a name from outside the recording.

### 7.6 Sign-off

```powershell
.\sttpack.exe mark-reviewed <pack>
.\sttpack.exe fix-abstract <pack> --editor "code --wait"
```

`mark-reviewed` sets `reviewed = true` and re-syncs `source_text_sha256`. From then on the abstract is protected: the summariser will not overwrite it unless `-regenerate-reviewed` is passed or the pack is queued. `fix-abstract` sets the same flag and re-syncs the hash.

**Read before you mark.**

### 7.7 Re-transcription and `sttpack compare` — when a loop cannot be repaired by editing

A transcript damaged by a decoder loop is sometimes better decoded again with context lookahead off. That is a separate, deliberate action: it re-runs Whisper on the same audio (`-no-context`), writes a **candidate** pack into `batch_rerun\`, and leaves the incumbent in `batch_run\` untouched. Nothing is promoted automatically.

**Prepare the candidate.** The candidate needs the MP3 beside it. Copy (or hard-link) the lecture's MP3 into `batch_rerun\`, then transcribe just that file:

```powershell
cd C:\Users\Barbara\labri_audio_files\stt
.\run-retranscribe.ps1          # default -Dir batch_rerun; -Force to redo an existing candidate
```

`run-retranscribe.ps1` runs the transcriber with `-no-context -audit 0.2 -on-interrupt finish`, writes the candidate pack beside the MP3, then rebuilds `batch_rerun\out\transcripts.index.jsonl`. It refuses to start if `-Dir` is empty or missing, if the model or binary is missing, or if the folder holds no MP3. A 90-minute lecture takes roughly 35 minutes at 2.7× realtime.

**Compare the candidate against the incumbent.** Advisory only; nothing changes.

```powershell
.\sttpack compare --dir batch_run --against batch_rerun
```

One row per candidate, sorted with the best candidates first:

```text
stem                                                          density         conf            words         spans   verdict   notes
20th Century American Novel (Part 2a) - Francis Schaeffer...  0.002 -> 0.002  0.929 -> 0.929  9530 -> 9530  0 -> 0  identical
```

| Verdict | Meaning |
|---|---|
| `promote?` | the candidate lowers the loop density (or the span count) without losing confidence — worth promoting |
| `no gain` | density, confidence and spans are effectively unchanged; leave the incumbent |
| `identical` | same words, spans, density and confidence — a re-run changed nothing |
| `pending` | an MP3 is staged in the candidate folder but has not been transcribed yet |
| `no incumbent` | a candidate pack exists for a lecture not present in `--dir` |

| Column | Reading |
|---|---|
| `density` | `incumbent -> candidate`; lower is better |
| `conf` | mean token confidence; higher is better |
| `words` | word count; unchanged means the transcript text is unchanged |
| `spans` | number of detected loop/music spans; fewer is usually better |
| `notes` | warnings that matter before promoting: `incumbent reviewed`, `incumbent tuned (n incl, m excl)` |

**The reviewed-incumbent warning.** If the incumbent abstract is marked `reviewed`, promoting a candidate discards it (the candidate carries no abstract). The table says so for that row. Promote only when the gain is real and you are willing to re-summarise and re-review.

**Inspect one candidate side by side.** `--stem` accepts the full stem, the filename, or any unique substring such as `___625`:

```powershell
.\sttpack compare --dir batch_run --against batch_rerun --stem "___625"
```

It prints a one-block summary, starts VLC on the candidate folder's MP3 (falling back to the incumbent folder's, and the `audio :` line names the file it used, with a window derived from the incumbent's spans: 10 s before, 20 s after), then opens a **read-only** side-by-side diff in gVim — incumbent on the left, candidate on the right, changed lines highlighted in both panes, and the same `-M`/`-L`/`-!` markers. Quit with `:qa!`. Flags: `--no-audio` to skip VLC, `--pad-before N` / `--pad-after N` to widen the window, `--editor "…"` to choose another editor.

**Promoting is manual** — on purpose. The tool prints the three commands at the end of the diff:

```powershell
Copy-Item -LiteralPath 'batch_rerun\<stem>.stt.json' -Destination 'batch_run\<stem>.stt.json' -Force
.\sttpack.exe verify 'batch_run\<stem>.stt.json'
.\sttpack.exe index --dir 'batch_run'
```

After promoting, the pack's summary is stale (or absent) — regenerate it with the summariser as usual (`run-summarise.ps1 -Dir batch_run` or `-Pack`), then re-review the abstract. To retreat, keep the old pack file before copying.

---

## 8. Stage 3 — summarisation

### Start the LLM first

```powershell
.\start-llm.ps1
Invoke-RestMethod "http://127.0.0.1:18432/health"      # expect: status ok
```

Port 18432 is deliberate: endpoint security resets idle loopback connections on some ports, and the default 8000 has aborted runs after ~30 s.

### Run

```powershell
# one pack
.\run-summarise.ps1 -Pack "batch_transcribed\lecture___223.stt.json" -Review "batch_transcribed\out\abstract-review.md"

# a folder (resumable)
.\run-summarise.ps1 -Dir batch_transcribed
```

Both forms are resume-safe, because the summariser works from pack state:

| Pack state | Action |
|---|---|
| no abstract | generate |
| abstract stale (transcript changed) | regenerate |
| abstract fresh | skip |
| abstract reviewed and stale | skip with a warning (guard) |

So the overnight cycle works: start in the evening, Ctrl+C in the morning, restart the same command — it re-scans, skips what is done, and continues. Each pack is written only when complete, so an interruption loses at most the pack in progress.

| Flag | Effect |
|---|---|
| `-Force` | regenerate regardless of state |
| `-Upgrade` | regenerate only where `prompt_version` differs from the current one |
| `-RegenerateReviewed` | allow overwriting a reviewed abstract |
| `-ChunkWords` | override the 3,500-word chunk size (overlap 150) |

The prompt version is `abstract-v9@3500`, frozen. `run-summarise.ps1 -Dir` defaults `-Review` to `<dir>\out\review-all.md`.

---

## 9. Abstract review — `sttpack review-abstract`

It walks a folder in **filename order** and, for each pack with an unreviewed abstract, opens **the abstract and the transcript side by side**:

```powershell
.\sttpack.exe review-abstract --dir batch_transcribed     # pending only (default)
.\sttpack.exe review-abstract --dir batch_transcribed --all
.\sttpack.exe review-abstract --pack batch_transcribed\lecture___223.stt.json
```

What you see:

- **Left:** the abstract, wrapped at 78 characters, with a `#` header block listing the **ungrounded terms** (computed when the file opens) and the review state.
- **Right:** the transcript, rendered exactly as `sttpack review` renders it — `[index mm:ss]` prefixes, `-M` / `-L` / `-!` coloured markers.
- In **both** windows the ungrounded terms are highlighted magenta; the cursor starts on the first occurrence.

Close the editor (`:wq`) and the pass prompts:

```text
Apply transcript edits? [y]es / [N]o / [e]dit again:          ← only if you edited the transcript
Regenerate the abstract at the next summariser run? [Y]es …   ← only if the transcript changed
[y]es sign off / [N]o keep unreviewed / [e]dit again / [s]kip / [q]uit pass:
```

- **`y`** — write any abstract edit, set `reviewed`, re-sync the hash, verify.
- **`N`** — write any abstract edit, leave `reviewed` false (it is picked up next `--pending` run).
- **`e`** — back into the editor.
- **`s`** — skip, no write. **`q`** — stop the pass.

**The transcript is editable here** because reviewing the abstract often takes you to a stretch where you notice a transcript error. If you change nothing, nothing happens. A deliberate transcript change is confirmed exactly as in `review` (cancel / save / re-edit) and re-runs the loop analysis and `verify`.

Packs with no abstract are listed with a warning and skipped. Re-running the same command resumes — reviewed packs are skipped. The end-of-pass line reports how many packs were visited, already reviewed, and without abstract.

### 9.1 Regeneration queue

When a transcript edit makes the abstract stale, the pass asks whether to queue a regeneration. The decision is made **now**, while the context is fresh; the work runs **later**, when `llama-server` is up.

- `Y` appends `regen` to `<dir>\out\summarise-queue.txt`; `n` appends `hold` (recorded, not run); `later` records nothing.
- Nothing runs at the prompt.

```text
<utc>  <stem>  <reason>  <regen|hold>
20261222T212157Z 1 Peter part 1_ Introduction - Richard Bradford___2 transcript-edit regen
```

Drain the queue when the server is running:

```powershell
.\summarise.exe -queue batch_transcribed\out\summarise-queue.txt -model qwen2.5-3b-instruct
```

- Only the queued `regen` packs are regenerated, overriding the reviewed guard **for those packs alone**.
- A pack whose regeneration succeeds has its line removed; `hold` lines stay as the record; a failed or missing pack keeps its line for the next run.
- Ends with `queue drained: N regenerated, N still queued (missing or failed), N on hold`.

**A transcript edit marks the summary stale; regeneration is a decision.** Stale is mechanical (the hash differs) and stays until the abstract is regenerated or edited. `reviewed` is the human's approval and is not cleared by `n`. `--pending` reports both.

---

## 10. Hard links and the master library

MP3s in `batch_run` are **hard links** to the master library under `C:\Users\Barbara\labri_audio_files`, so a lecture occupies disk space once and still appears in both places.

### How they are created

`Sync-Mp3Directories.ps1 -Copy -HardLink` links each newly-added file to its master instead of copying it. Without `-Copy` it is a dry run; without `-HardLink` it copies. The report, written to `<destination>\out\file-sync-report.csv`, records `Status` = `Linked` or `Copied` per file, and the console progress line carries the status in square brackets:

```text
     1/5  <filename>  [Linked]
```

Existing files are never overwritten: a file already present in `batch_run` is `AlreadyInDestination` and stays as it is.

### Converting earlier copies

To turn copies already in `batch_run` into links to their master:

```powershell
.\Convert-CopiesToHardLinks.ps1 -PathSource 'C:\Users\Barbara\labri_audio_files' -PathDestination batch_run
# dry run: WouldConvert N, AlreadyLinked M → then -Execute
.\Convert-CopiesToHardLinks.ps1 -PathSource 'C:\Users\Barbara\labri_audio_files' -PathDestination batch_run -Execute
```

It compares by name and size (add `-Hash` for MD5), creates the link under a temporary name first, verifies it, and only then removes the copy — a failure leaves the copy intact. Files with no master (`Skipped`) or with different content (`ContentDiffers`) are left as copies and listed in `<destination>\out\convert-links-report.csv`.

### Seeing whether an entry is a link

Windows Explorer cannot tell you; a hard link is a second name for the same file record.

```powershell
# one file: LinkType is HardLink when it has more than one name
Get-Item 'batch_run\<stem>.mp3' | Select-Object Name, LinkType, Target

# every name of that file (master + batch_run)
fsutil hardlink list 'batch_run\<stem>.mp3'

# whole-folder audit
Get-ChildItem 'batch_run\*.mp3' | Group-Object LinkType | Select-Object Name, Count
```

### The one caveat

Because a link and its master are the **same file**, editing a linked MP3 in place (an ID3 tag change in Mp3tag, say) changes the master too. Editing master and re-linking are the safe routes. Replacing a file by copying over it breaks the link (it becomes a copy); deleting it does not damage the master.

---

## 11. The pack file (`stt-pack/1`)

Authoritative, human-readable JSON. Only tools write it — never edit it by hand.

| Block | Holds |
|---|---|
| `source` | audio filename, hash, duration |
| `run` | model, threads, audio seconds, realtime factor, `condition_on_previous_text` |
| `transcript` | full text, `text_sha256`, segments with times, per-token probabilities |
| `statistics` | words, wpm, confidence, loop density, repetition seconds |
| `loop` | `spans[]`, `included[]`, `manual_excluded[]` |
| `summary` | abstract, model, `prompt_version`, `source_text_sha256`, `reviewed`, `ungrounded_terms` |
| `corrections` | applied rules ledger |
| `created_utc` (RFC 3339, immutable) / `updated_utc` (`yyyymmddhhmmss`, bumped by every tool write) | |

Derived, never authoritative — reconstructable from the pack alone, safe to delete:

.txt, .timestamp.txt, .markers.txt, .srt, .vtt, .json, .audit.txt, .stats.json, .slim.json (stt-slim/1), and in out\: transcripts.index.jsonl, summarise-queue.txt, file-sync-report.csv, convert-links-report.csv.

Write all nine derived files for one pack with:

```powershell
.\sttpack.exe extract <pack> --format all --out <folder>
```

Working records — not derivable

 Hand-entered content lives in them (the builders read the sheet before rewriting it, so the file must never be deleted or hand-edited in a way the builder cannot re-read):

out\triage.csv — decisions and notes per loop span; state transitions and frozen rows are the record of what was reviewed.

out\corrections.csv — status and notes per applied correction.
Both keep date-stamped backups under out\triage-backups\ and out\corrections-backups\.

**Maintenance invariant:** `sttpack verify <pack>` must print `pack is internally consistent` after every edit. `.\verify-all.ps1 -Dir batch_transcribed` checks a whole folder.

---

## 12. Command reference

### `sttpack`

| Command | Purpose |
|---|---|
| `info <pack>` | model, run, confidence, loop, summary state |
| `extract <pack> --format NAME [--out PATH]` | text, timestamp, markers, srt, vtt, json, all |
| `audit <pack> [--threshold F] [--out FILE]` | low-confidence tokens |
| `summary <pack>` | show the attached abstract |
| `set-summary <pack> --abstract FILE --model M --prompt-version V` | attach a summary |
| `verify <pack>` | every format regenerates identically |
| `apply-corrections <pack> [--rules FILE]` | apply the rule file (default: corrections.txt beside the exe) |
| `fix-transcript <pack> --find A --replace B [...]` | whole-word text replacement |
| `fix-abstract <pack> [--editor "..."]` | edit the abstract, set `reviewed` |
| `mark-reviewed <pack>` | sign off, re-sync hash |
| `ungrounded --dir DIR [--csv FILE]` | names absent from the transcript |
| `review [<pack> \| --csv FILE --row N] [...]` | audio + editor repair |
| `compare --dir DIR --against DIR [--stem STR] [...]` | advisory comparison of incumbent vs candidate packs; `--stem` opens the read-only diff |
| `review-abstract --dir DIR \| --pack PATH [--all]` | side-by-side abstract/transcript review |
| `slim <pack> [--out FILE]` | `stt-slim/1` projection |
| `index --dir DIR` | rebuild `out\transcripts.index.jsonl` |
| `triage-sheet --dir DIR [--allow-empty]` | rebuild `out\triage.csv` |
| `corrections-sheet --dir DIR [--allow-empty]` | rebuild `out\corrections.csv` |
| `recheck <pack>` | refresh derived statistics/loop fields |

`compare` flags: `--dir DIR`, `--against DIR`, `--stem STR`, `--no-audio`, `--pad-before N`, `--pad-after N`, `--editor "..."`.

### `summarise.exe`

`-dir` | `-pack` | `-queue FILE` (exactly one), `-model`, `-review-out`, `-chunk-words`, `-force`, `-upgrade`, `-regenerate-reviewed`.

### Scripts (runtime folder)

| Script | Purpose |
|---|---|
| `run-transcribe.ps1` | transcribe: `-File` or `-Dir` |
| `run-retranscribe.ps1` | re-transcribe candidates in `batch_rerun` with `-no-context` |
| `run-summarise.ps1` | summarise: `-Pack` or `-Dir` |
| `start-llm.ps1` | start `llama-server` on 18432 |
| `verify-all.ps1` | verify every pack in `-Dir` |
| `Sync-Mp3Directories.ps1` | reconcile master MP3s into `batch_run` (`-HardLink`, `-Copy`) |
| `Convert-CopiesToHardLinks.ps1` | convert existing copies in a folder into hard links |

Scripts anchor to their own folder (`$PSScriptRoot`), so they work from any directory; relative paths resolve against the current directory.

### Repo-only tools (`scripts\`)

`build-all.ps1`, `loops.py` (independent loop cross-check), `wer.py` (word error rate), `extract-keywords.ps1`, `archive\` (retired scripts).

---

## 13. Expected runtimes

*Intel i5-8400 @ 2.8 GHz, 16 GB RAM, no GPU.*

| Task | Setting | Rate | Examples |
|---|---|---|---|
| Transcribe | `small.en-q5_1`, 6 threads | 2.7–3.1× realtime | 45 min → 15 min; 80 min → 26 min; 92.6 min → 35 min |
| Transcribe (competing with LLM) | same | ~1× | wait for the LLM to finish |
| Summarise | `qwen2.5-3b-instruct`, chunk 3500/150 | ~50–68 s per call | 5,000 words → 3 calls ≈ 3 min; 7,600 → 4 calls ≈ 3.5 min; 12,000 → 5 calls ≈ 6 min; 24,000 → 9 calls ≈ 10 min; 41,000 → 14 calls ≈ 15 min |

244 packs of average length is roughly 20–30 hours of LLM time: plan several nights.

---

## 14. Troubleshooting

| Symptom | Cause | Remedy |
|---|---|---|
| Antivirus blocks an `.exe` | unsigned multi-MB Go binary | build with `-ldflags "-s -w"`, add an exclusion for `C:\Users\Barbara\labri_audio_files\stt\` |
| `summarise: pass exactly one of -dir, -pack or -queue` | wrong number of modes | pass exactly one |
| `summarise: queue … has no regen lines` | queue holds only `hold` lines | nothing to run; decide again via `review-abstract` |
| `sttpack: unknown command "-pack"` | `summarise.exe` built from `cmd\sttpack` | rebuild with `build-all.ps1` |
| summariser aborts with `wsarecv` after ~30 s | endpoint security resetting idle loopback HTTP | run the LLM on port 18432 |
| `invalid character 'ï' ... looking for beginning of value` | a CSV passed where a pack was expected | use `review --csv FILE --row N` |
| `invalid character 'I' ... looking for beginning of value` | an **`.mp3`** passed to `fix-transcript` (it read the `ID3` tag) | pass the `.stt.json` file, not the audio |
| `error: create log: open -all\transcribe-….log` | PowerShell 5.1 dropped an empty `$Dir` | check the variable is set |
| `files=0 skipped=N` | every file already has a pack | use `-Force` or another `-Dir` |
| Text looks glued together (`oftheir`) | console wrap at ~120 columns | check the file; if clean, ignore |
| VS Code shows `undefined: C.xxx` | stale gopls CGo cache | Developer: Reload Window |
| `SÃ¶lle` / `S├╢lle` when reading a file | `Get-Content -Raw` decoded UTF-8 as ANSI | use `[IO.File]::ReadAllText` or `-Encoding UTF8` |
| Music transcribed as lyrics and not excluded | detector recorded no span there | add `-M` markers in `review` |
| `A parameter cannot be found that matches parameter name 'HardLink'` | the runtime copy of the script is older than the repo copy | copy the script from the repo again with `-Force` and re-check with `Select-String … -Pattern HardLink` |
| `compare` says `identical` after a re-run | the re-run genuinely produced the same transcript | nothing to promote; leave the incumbent |
| VLC plays from `batch_run\…` not `batch_rerun\…` | candidate folder holds the pack but no MP3 | expected; the `audio :` line names the file it used |
| A hard-linked MP3 changed in the master | an in-place edit (ID3 tag) changes the shared file | delete and re-link, or edit the master deliberately |

---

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

## Appendix A — scripts retired to `scripts\archive\`

| Script | Replaced by |
|---|---|
| `build-triage.ps1` (archived as `build-triage-sheet.ps1`) | `sttpack triage-sheet --dir` |
| `build-corrections-sheet.ps1` | `sttpack corrections-sheet --dir` |
| `review-span.ps1` | `sttpack review --csv … --row N` (and `sttpack compare` for candidates) |
| abstract name-audit | `sttpack ungrounded --dir … --csv …` |
| `get-mp3info.ps1` | `sttpack info` |
| `dumpwav` / `mp3info` (Go diagnostics) | `sttpack extract --format all` |
| `run-batch.ps1` | `run-transcribe.ps1` |
| `summarise-one.ps1` | `run-summarise.ps1` |

Kept deliberately: `verify-all.ps1`, `Sync-Mp3Directories.ps1`, `start-llm.ps1`, `loops.py`, `wer.py`, `extract-keywords.ps1`, `build-all.ps1`.

---

## Appendix B — not yet built

1. `run-retranscribe.ps1` has been written and unit-checked but not yet exercised on a real candidate MP3.
2. Optional: `sttpack clean --dir` to remove derived per-item formats.
3. Shared-opening audit as a `sttpack` subcommand (currently a one-off script).
4. `sttpack recheck` housekeeping sweep across the corpus.
5. Keyword extraction run and its output documented.
6. R2 upload/sync tool (gzip packs, compare MD5 + `updated_utc`, update catalogue version).
7. `documentation\Technical.md` and the two sheet guides need the Step 5 material — issued with this guide.

---

*End of issue.*
