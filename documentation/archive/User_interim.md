# STT User Guide

*Interim issue — 23 December 2026. Covers transcription, review/repair, summarisation and abstract review on the CPU workstation. To be reissued as the final documentation set after the extract/keyword stage.*

---

## 1. What the system does

Three stages, each producing a file the next stage reads:

| Stage | Program | Input | Output |
|---|---|---|---|
| Transcribe | `transcriber.exe` | `.mp3` / `.wav` | `<stem>.stt.json` (a *pack*) |
| Review & repair | `sttpack.exe` | pack | corrected pack (+ derived formats) |
| Summarise | `summarise.exe` | pack | abstract attached inside the pack |

The pack is the unit of work and the single source of truth. Everything else — transcripts in six formats, audit reports, worklists, browser projections, abstracts — is derived from it or attached to it. No stage ever edits a derived file by hand.

Everything runs locally: whisper.cpp for speech-to-text, a local `llama-server` for abstracts. No cloud service is contacted at any point.

---

## 2. Two folders: the development repo and the runtime folder

There are two directories, and they are separate on purpose.

**Development repo** (VS Code, GitHub) — source code and the source of truth for the operational scripts:

```text
C:\Users\Barbara\docker\stt\
  cmd\  internal\  third_party\  docs\
  scripts\                  run-transcribe.ps1, run-summarise.ps1, start-llm.ps1,
                            verify-all.ps1, Sync-Mp3Directories.ps1, build-all.ps1,
                            loops.py, wer.py, archive\
  dist\corrections.txt      source of truth for the global correction rules
  models\ggml-small.en-q5_1.bin
```

**Runtime folder** (operations) — where the administrator works:

```text
C:\Users\Barbara\labri_audio_files\stt\
  transcriber.exe  sttpack.exe  summarise.exe
  run-transcribe.ps1  run-summarise.ps1  start-llm.ps1
  verify-all.ps1  Sync-Mp3Directories.ps1
  corrections.txt
  models\ggml-small.en-q5_1.bin
  batch_run\          copy MP3s here for the transcription batch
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

It writes `transcriber.exe`, `sttpack.exe` and `summarise.exe` into `C:\Users\Barbara\labri_audio_files\stt\`, prints their sizes, and (when the script list is included) refreshes the five operational scripts there. It never touches `batch_run\`, `batch_transcribed\`, `corrections.txt` or `models\`, so runtime data is safe.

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
    transcribe-20261222-101500.log
    transcripts.index.jsonl
    triage.csv
    triage-backups\triage-20261222-101500.csv
    corrections.csv
    corrections-backups\...
    summarise-queue.txt
```

Rule: **per-item artefacts go beside the pack** (`.txt`, `.timestamp.txt`, `.markers.txt`, `.srt`, `.vtt`, `.json`, `.audit.txt`, `.stats.json`, `.slim.json`); **shared artefacts go in `out\`**. Logs, index, worklists and the regeneration queue are shared — they belong to the whole folder.

---

## 4. Prerequisites

| Item | Where | Notes |
|---|---|---|
| `transcriber.exe` | runtime folder | whisper.cpp, static, no DLLs |
| `sttpack.exe` | runtime folder | pack administration |
| `summarise.exe` | runtime folder | abstract generation |
| model | `models\ggml-small.en-q5_1.bin` | default for batch work |
| `llama-server` | `.\start-llm.ps1` | listens on `http://127.0.0.1:18432` |
| VLC | installed | played by `sttpack review` |
| gVim | installed | the review editor |
| `corrections.txt` | runtime folder | global phrase rules |
| Kaspersky exclusion | add `C:\Users\Barbara\labri_audio_files\stt\` | the `.exe` build path |

`summarise.exe` and `sttpack.exe` must always be built from the same working tree: `sttpack review-abstract` shows what the summariser will see, and the two agree only if both carry the same exclusion rule. Rebuild all three together with `build-all.ps1`.

**Never run `transcriber.exe` and `llama-server` at the same time.** Both want six cores; the transcriber drops from about 2.7× realtime to roughly 1× when they compete.

---

## 5. Quick start

```powershell
cd C:\Users\Barbara\labri_audio_files\stt

# 1. copy MP3s into batch_run, then transcribe (resumes; skips files that have a pack)
.\run-transcribe.ps1 -Dir batch_run

# 2. build the triage worklist and work through it
.\sttpack.exe triage-sheet --dir batch_run
.\sttpack.exe review --csv batch_run\out\triage.csv --row 1

# 3. summarise the accepted folder (resumable)
.\start-llm.ps1
.\run-summarise.ps1 -Dir batch_transcribed -Review batch_transcribed\out\review-all.md

# 4. review each abstract side by side with its transcript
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

Writes `batch_run\out\triage.csv`, one row per loop span across the packs. Decisions and notes typed into the `decision`, `note` and `status` columns carry forward on every rebuild, so the sheet is the working record. Vanished spans are frozen at the tail as `resolved` or `removed`. A date-stamped backup is written to `out\triage-backups\` on every rebuild. If a rebuild finds no active rows while the sheet has rows, it refuses unless `--allow-empty` is passed.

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

Writes `batch_run\out\corrections.csv`, one row per applied correction with context and a VLC command. `status` and `note` carry forward; rows whose correction is gone freeze at the tail as `removed`. Backups in `out\corrections-backups\`.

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

The pass you use for the 145 abstracts. It walks a folder in **filename order** and, for each pack with an unreviewed abstract, opens **the abstract and the transcript side by side**:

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

Packs with no abstract are listed with a warning and skipped. Re-running the same command resumes — reviewed packs are skipped.

### 9.1 Regeneration queue

When a transcript edit makes the abstract stale, the pass asks whether to queue a regeneration. The decision is made **now**, while the context is fresh; the work runs **later**, when `llama-server` is up, because the administrator does not want to wait.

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

## 10. The pack file (`stt-pack/1`)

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

Derived, never authoritative: `.txt`, `.timestamp.txt`, `.markers.txt`, `.srt`, `.vtt`, `.json`, `.audit.txt`, `.stats.json`, `.slim.json` (`stt-slim/1`), and in `out\`: `transcripts.index.jsonl`, `triage.csv`, `corrections.csv`, `summarise-queue.txt`.

Write all nine derived files for one pack with:

```powershell
.\sttpack.exe extract <pack> --format all --out <folder>
```

**Maintenance invariant:** `sttpack verify <pack>` must print `pack is internally consistent` after every edit. `.\verify-all.ps1 -Dir batch_transcribed` checks a whole folder.

---

## 11. Command reference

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
| `review-abstract --dir DIR \| --pack PATH [--all]` | side-by-side abstract/transcript review |
| `slim <pack> [--out FILE]` | `stt-slim/1` projection |
| `index --dir DIR` | rebuild `out\transcripts.index.jsonl` |
| `triage-sheet --dir DIR [--allow-empty]` | rebuild `out\triage.csv` |
| `corrections-sheet --dir DIR [--allow-empty]` | rebuild `out\corrections.csv` |
| `recheck <pack>` | refresh derived statistics/loop fields |

### `summarise.exe`

`-dir` | `-pack` | `-queue FILE` (exactly one), `-model`, `-review-out`, `-chunk-words`, `-force`, `-upgrade`, `-regenerate-reviewed`.

### Scripts (runtime folder)

| Script | Purpose |
|---|---|
| `run-transcribe.ps1` | transcribe: `-File` or `-Dir` |
| `run-summarise.ps1` | summarise: `-Pack` or `-Dir` |
| `start-llm.ps1` | start `llama-server` on 18432 |
| `verify-all.ps1` | verify every pack in `-Dir` |
| `Sync-Mp3Directories.ps1` | reconcile master MP3s into `batch_run` |

Scripts anchor to their own folder (`$PSScriptRoot`), so they work from any directory; `-Dir`, `-File`, `-Pack` and `--csv` accept relative or absolute paths and resolve against the current directory.

### Repo-only tools (`scripts\`)

`build-all.ps1`, `loops.py` (independent loop cross-check), `wer.py` (word error rate), `extract-keywords.ps1`, `archive\` (retired scripts).

---

## 12. Expected runtimes

*Intel i5-8400 @ 2.8 GHz, 16 GB RAM, no GPU.*

| Task | Setting | Rate | Examples |
|---|---|---|---|
| Transcribe | `small.en-q5_1`, 6 threads | 2.7–3.1× realtime | 45 min → 15 min; 80 min → 26 min; 92.6 min → 35 min |
| Transcribe (competing with LLM) | same | ~1× | wait for the LLM to finish |
| Summarise | `qwen2.5-3b-instruct`, chunk 3500/150 | ~50–68 s per call | 5,000 words → 3 calls ≈ 3 min; 7,600 → 4 calls ≈ 3.5 min; 12,000 → 5 calls ≈ 6 min; 24,000 → 9 calls ≈ 10 min; 41,000 → 14 calls ≈ 15 min |

244 packs of average length is roughly 20–30 hours of LLM time: plan several nights.

---

## 13. Troubleshooting

| Symptom | Cause | Remedy |
|---|---|---|
| Antivirus blocks an `.exe` | unsigned multi-MB Go binary | build with `-ldflags "-s -w"`, add an exclusion for `C:\Users\Barbara\labri_audio_files\stt\` |
| `summarise: pass exactly one of -dir, -pack or -queue` | wrong number of modes | pass exactly one |
| `summarise: queue … has no regen lines` | queue holds only `hold` lines | nothing to run; decide again via `review-abstract` |
| `sttpack: unknown command "-pack"` | `summarise.exe` built from `cmd\sttpack` | rebuild with `build-all.ps1` |
| summariser aborts with `wsarecv` after ~30 s | endpoint security resetting idle loopback HTTP | run the LLM on port 18432 |
| `invalid character 'ï' looking for beginning of value` | a CSV passed where a pack was expected | use `review --csv FILE --row N` |
| `error: create log: open -all\transcribe-….log` | PowerShell 5.1 dropped an empty `$Dir` | check the variable is set |
| `files=0 skipped=N` | every file already has a pack | use `-Force` or another `-Dir` |
| Text looks glued together (`oftheir`) | console wrap at ~120 columns | check the file; if clean, ignore |
| VS Code shows `undefined: C.xxx` | stale gopls CGo cache | Developer: Reload Window |
| `SÃ¶lle` / `S├╢lle` when reading a file | `Get-Content -Raw` decoded UTF-8 as ANSI | use `[IO.File]::ReadAllText` or `-Encoding UTF8` |
| Music transcribed as lyrics and not excluded | detector recorded no span there | add `-M` markers in `review` |
| `review-abstract`: abstract on the wrong side, no scrollbar | gVim layout | transcript opens on the right (scrollbar shows) |
| Transcript edit did not create a queue line | queue prompt answered `n` (hold) or `later` | expected; answer `Y` next time |

---

## Appendix A — scripts retired to `scripts\archive\`

| Script | Replaced by |
|---|---|
| `build-triage.ps1` (archived as `build-triage-sheet.ps1`) | `sttpack triage-sheet --dir` |
| `build-corrections-sheet.ps1` | `sttpack corrections-sheet --dir` |
| `review-span.ps1` | `sttpack review --csv … --row N` |
| abstract name-audit | `sttpack ungrounded --dir … --csv …` |
| `get-mp3info.ps1` | `sttpack info` |
| `dumpwav` / `mp3info` (Go diagnostics) | `sttpack extract --format all` |
| `run-batch.ps1` | `run-transcribe.ps1` |
| `summarise-one.ps1` | `run-summarise.ps1` |

Kept deliberately: `verify-all.ps1`, `Sync-Mp3Directories.ps1`, `start-llm.ps1`, `loops.py`, `wer.py`, `extract-keywords.ps1`, `build-all.ps1`.

---

## Appendix B — outstanding before the final documentation set (Step 6)

1. Step 5: `-HardLink` in `Sync-Mp3Directories.ps1`; `run-retranscribe.ps1`; `sttpack compare` (report table; read-only VLC + gVim diff; advisory verdict; manual promotion).
2. Optional: `sttpack clean --dir` to remove derived per-item formats.
3. Shared-opening audit as a `sttpack` subcommand.
4. `sttpack recheck` housekeeping sweep.
5. Keyword extraction run and its output documented.
6. Final documentation issue after the extract/keyword stage.

---

*End of interim issue.*