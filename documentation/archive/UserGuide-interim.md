# STT Interim User Guide

*Interim issue — 21 December 2026. Covers transcription, review/repair and summarisation on the CPU workstation. To be reissued after the extract/keyword stage.*

---

## 1. What the system does

Three stages, each producing a file the next stage reads:

| Stage | Program | Input | Output |
|---|---|---|---|
| Transcribe | `transcriber.exe` | `.mp3` / `.wav` | `<stem>.stt.json` (a *pack*) |
| Review & repair | `sttpack.exe` | pack | corrected pack (+ derived formats) |
| Summarise | `summarise.exe` | pack | abstract attached inside the pack |

The pack is the unit of work and the single source of truth. Everything else — transcripts in six formats, audit reports, triage sheets, browser projections, abstracts — is derived from it or attached to it. No stage ever edits a derived file by hand.

Everything runs locally: whisper.cpp for speech-to-text, a local `llama-server` for abstracts. No cloud service is contacted at any point.

---

## 2. Folder structure and the life of a lecture

```text
C:\Users\Barbara\labri_audio_files\stt\
  batch_run\          copy MP3s here for the transcription batch
  batch_rerun\        re-transcription with context lookahead off;
                      if the result is better, copy the pack back to batch_run
  batch_transcribed\  packs accepted for summarisation
  finalised\          packs whose abstract has been accepted
  finalised\text\     plain-text extracts of finalised lectures
```

A lecture moves one way through the folders:

1. **`batch_run`** — transcription (`run-transcribe.ps1 -Dir`). Resume-safe: a file with a pack is skipped.
2. **`batch_rerun`** — only for lectures the loop detector flagged. Transcribe again with `-NoContext`, compare, and copy the pack back over the `batch_run` copy **only if it wins** (density down, text better). Judge on loop density, not on confidence.
3. **`batch_transcribed`** — copy the pack here once the transcript is acceptable. Summarisation runs against this folder.
4. **`finalised`** — move the pack here once the abstract has been read and accepted.

Rule of thumb: **the pack in the folder is the current truth for that folder**. Never leave two versions of a lecture in one folder.

---

## 3. Prerequisites

| Item | Where | Notes |
|---|---|---|
| `dist\transcriber.exe` | built | whisper.cpp, static, no DLLs |
| `dist\sttpack.exe` | built | pack administration |
| `dist\summarise.exe` | built | abstract generation |
| model | `models\ggml-small.en-q5_1.bin` | default for batch work |
| `llama-server` | `scripts\start-llm.ps1` | listens on `http://127.0.0.1:18432` |
| VLC | installed | played by `sttpack review` |
| gVim | `C:\Program Files (x86)\vim\vim81\gvim.exe` | the review editor |
| corrections file | `dist\corrections.txt` | global phrase rules |

Rebuild all three binaries whenever `internal\pack` or `internal\summary` changes:

```powershell
go build -ldflags "-s -w" -o dist\sttpack.exe   .\cmd\sttpack
go build -ldflags "-s -w" -o dist\summarise.exe .\cmd\summarise
go build -ldflags "-s -w" -o dist\transcriber.exe .\cmd\transcriber
```

`summarise.exe` and `sttpack.exe` must always be built from the same working tree: `sttpack review` shows what the summariser will see, and the two agree only if both carry the same exclusion rule.

**Never run `transcriber.exe` and `llama-server` at the same time.** Both want all six cores; the transcriber drops from ~2.7× realtime to about 1× when they compete.

---

## 4. Quick start

```powershell
# 1. transcribe everything in batch_run (resumes; skips files that have a pack)
.\scripts\run-transcribe.ps1 -Dir "C:\Users\Barbara\labri_audio_files\stt\batch_run"

# 2. build the triage sheet and work through it
.\dist\sttpack.exe triage --dir "C:\Users\Barbara\labri_audio_files\stt\batch_run"
.\scripts\run-review.ps1 -Csv "C:\Users\Barbara\labri_audio_files\stt\batch_run\triage.csv" -Row 1

# 3. start the LLM and summarise the accepted folder
.\scripts\start-llm.ps1
.\scripts\run-summarise.ps1 -Dir "C:\Users\Barbara\labri_audio_files\stt\batch_transcribed" `
                           -Review "C:\Users\Barbara\labri_audio_files\stt\batch_transcribed\out\review-all.md"
```

---

## 5. Stage 1 — transcription

### Folder mode

```powershell
.\scripts\run-transcribe.ps1 -Dir "<folder>" [-Force] [-NoContext] [-All]
```

`run-transcribe.ps1` validates the folder and model, calls `transcriber.exe` in batch mode, then rebuilds `transcripts.index.jsonl` in that folder.

| Flag | Effect |
|---|---|
| `-Force` | re-transcribe files that already have a pack |
| `-NoContext` | disable conditioning on previous text — the re-run mode for looping transcripts |
| `-All` | also write the six transcript formats beside the pack (default: pack only) |

Transcriber flags set by the script: `-m <model>`, `-audit 0.2`, `-corrections dist\corrections.txt`, `-on-interrupt finish`.

`-on-interrupt finish` is what makes an overnight run safe: on Ctrl+C the transcriber finishes the current file and writes its pack before exiting.

### Single file

```powershell
.\scripts\run-transcribe.ps1 -File "<path>\lecture.mp3"
```

Passes the audio path positionally. The pack is written beside the audio; if the folder already holds packs, the script rebuilds that folder's index.

### After a transcription run

Every batch logs to `<folder>\transcribe-<yyyymmdd-hhmmss>.log`. The final line reads `batch complete: N done, N skipped, N failed, total …`.

Two numbers decide whether a transcript is trusted:

- **`mean_token_confidence`** — the average token probability. Below about 0.90 on a lecture this length, look at the transcript.
- **`loop.density`** — the fraction of the transcript the repetition detector considers repeated. Above 0.05 the transcript is probably damaged; the abstract built from it will be distorted.

Read the loop warning first, then the transcript, then the abstract.

---

## 6. Stage 2 — review and repair

The order is fixed: **density first, transcript second, abstract third, sign-off last.** Get it wrong and the `reviewed` guard protects a defect instead of the work.

### 6.1 Triage

The triage sheet lists every pack with a loop or confidence warning, one row per span, with the audio window and a note. Work row by row.

```powershell
.\dist\sttpack.exe triage --dir "<folder>"
```

### 6.2 `sttpack review` — the repair tool

```powershell
.\dist\sttpack.exe review --csv "<folder>\triage.csv" --row 3
.\dist\sttpack.exe review "<folder>\lecture___625.stt.json" --at 24:04
```

It plays the audio in VLC (10 s before, 20 s after the span by default) and opens the transcript in gVim with the cursor on the target segment.

**Reading the editor file**

| Prefix | Meaning | Colour |
|---|---|---|
| `-!` | excluded: repeated or unintelligible audio | dark red |
| `-M` | excluded: music | blue |
| `-L` | excluded: laughter / audience noise | yellow |
| *(none)* | **included in the abstract** | normal |

The markers are not decoration: they are exactly the rule `internal/summary.Clean` applies. A marked line never reaches the model; an unmarked line does. The target segment is shown reversed.

**Editing the abstract's input**

- **Delete** a `-M` / `-L` / `-!` marker to bring that line back into the abstract.
- **Add** `-M`, `-L` or `-!` immediately before `[` to exclude a line that the detector missed — for example a stretch of music transcribed as lyrics.

Leave everything to the right of `]` alone unless you are correcting text. Never delete, add, reorder or retype an `[index mm:ss]` prefix.

**Saving**

Save and quit (`:wq`); the tool preview every change and asks [y]es / [N]o / [e]dit again. On y it writes the pack atomically, bumps updated_utc, drops any stale .markers.txt, runs verify, and reports whether the summary is now stale.

| Markers as edited | Recorded in the pack |
| --- | --- |
| marker deleted inside a detected span | loop.included range |
| marker added outside any span | loop.manual\_excluded range with its letter |
| everything else | unchanged |

Both lists survive later text edits: RefreshTranscript preserves them when a typo correction re-runs the loop detector.

Vim tips

:385 jumps to Vim line 385. Vim counts the # header too

: Vim line = header lines + segment index + 1. The reliable guide is the [0372 24:04] prefix, not the Vim number.

:set number shows line numbers.
To remove a marker from a block: cursor on the - of the first line, Ctrl-V, move down, l, then x.

# 6.3 Text corrections

| Situation | Tool |
| --- | --- |
| The same mishearing occurs across many lectures (a name, a technical term) | add a rule to dist\\corrections.txt; applied on transcription and retro-applied with apply-corrections |
| A one-off, context-sensitive error | fix-transcript |
| A wrong name in the transcript that may be right (speaker self-correction, unusual name) | listen in review first; do not change by ear alone |
| A wrong name in the abstract that the recording never says | fix-abstract |

.\dist\sttpack.exe fix-transcript <pack> --find "Sura" --replace "Surat"
.\dist\sttpack.exe fix-transcript <pack> --find "Sura" --replace "Surat" --dry-run
.\dist\sttpack.exe apply-corrections <pack> --rules dist\corrections.txt

fix-transcript is whole-word by default; --substring opts into matching inside words. It refuses --find equal to --replace. Every edit is written to corrections.applied with a manual: provenance entry.

Correct the pack, never re-transcribe for a typo. A re-run takes 20–35 minutes and usually reproduces the same mishearing.

# 6.4 Grounding check

.\dist\sttpack.exe ungrounded --dir "<folder>" --csv "out\ungrounded.csv"

Lists capitalised words in abstracts that appear in neither the transcript nor the title. The defect it exists for is a fabricated name in an abstract. Note the asymmetry:
- a name in the abstract absent from the transcript is a defect → remove it;
- a name in the transcript that looks wrong may be correct → listen before changing;
- a speaker's self-correction is faithful transcription → leave it, and use the intended form in the abstract;
- never supply a name from outside the recording.

# 6.5 Sign-off

.\dist\sttpack.exe mark-reviewed <pack>     # abstract is good as it stands
.\dist\sttpack.exe fix-abstract <pack> --editor "code --wait"   # abstract needs an edit

mark-reviewed sets reviewed = true and re-syncs source_text_sha256. From then on the abstract is protected: summarise.exe will not overwrite it unless -regenerate-reviewed is passed. fix-abstract sets the same flag and re-syncs the hash, so the guard follows the edit.

Read before you mark. mark-reviewed is an assertion of human verification. Read the abstract first; mark the transcript's loop density first.

## 7. Stage 3 — summarisation

Start the LLM first

.\scripts\start-llm.ps1
Invoke-RestMethod "http://127.0.0.1:18432/health"      # expect: status ok

## Run ##
- one pack

.\scripts\run-summarise.ps1 -Pack "<pack>" -Review "<out>\abstract-review.md"

- a folder (resumable)

.\scripts\run-summarise.ps1 -Dir "<folder>" -Review "<out>\review-all.md"

Both forms are resume-safe, because summarise.exe works from pack state, not from a progress file:

| Pack state | Action |
| --- | --- |
| no abstract | generate |
| abstract stale (transcript changed) | regenerate |
| abstract fresh | skip |
| abstract reviewed and stale | skip with a warning (guard) |

So the overnight cycle works: start in the evening, Ctrl+C in the morning, restart the same command next evening — it re-scans, skips what is done, and continues. Each pack is written only when complete, so an interruption loses at most the pack in progress.

| Flag | Effect |
| --- | --- |
| -Force | regenerate regardless of state |
| -Upgrade | regenerate only where prompt\_version differs from the current one |
| -RegenerateReviewed | allow overwriting a reviewed abstract |
| -ChunkWords | override the 3,500-word chunk size (overlap 150) |

The current prompt version is abstract-v9@3500, frozen.

# After each pack: accept or repair

- Read the abstract in the review file, or sttpack summary <pack>.
- Check the word count — the corpus norm is 100–200 words (average ~145).
- Run the grounding check on the folder.
- mark-reviewed or fix-abstract.
- Move the pack to finalised only when accepted.

## 8. The pack file (stt-pack/1)

Authoritative, human-readable JSON. Only tools write it — never edit it by hand.

| Block | Holds |
| --- | --- |
| source | audio filename, hash, duration |
| run | model, threads, audio seconds, realtime factor, condition\_on\_previous\_text |
| transcript | full text, text\_sha256, segments with times, per-token probabilities |
| statistics | words, wpm, confidence, loop density, repetition seconds |
| loop | spans\[\], included\[\], manual\_excluded\[\] |
| summary | abstract, model, prompt\_version, source\_text\_sha256, reviewed |
| corrections | applied rules ledger |
| created\_utc (RFC3339, immutable) | updated\_utc (yyyymmddhhmmss, bumped by every tool write) |

Derived, never authoritative: .txt (text), .timestamp.txt, .markers.txt, .srt, .vtt, .json, .audit.txt, .stats.json, .slim.json (stt-slim/1, the browser projection), transcripts.index.jsonl, triage.csv, corrections.csv.

Write all nine derived files for one pack with:

.\dist\sttpack.exe extract "< pack >" --format all --out "< folder >"

Maintenance invariant: sttpack verify <pack> must print pack is internally consistent after every edit. scripts\verify-all.ps1 checks a whole folder.

# 9. Command reference

sttpack — pack administration

| Command | Purpose |
| --- | --- |
| info &lt;pack&gt; | model, run, confidence, loop, summary state |
| extract &lt;pack&gt; --format NAME \[--out PATH\] | text, timestamp, markers, srt, vtt, json, all |
| audit &lt;pack&gt; \[--threshold F\] \[--out FILE\] | low-confidence tokens |
| summary &lt;pack&gt; | show the attached abstract |
| set-summary &lt;pack&gt; --abstract FILE --model M --prompt-version V | attach a summary |
| verify &lt;pack&gt; | every format regenerates identically |
| apply-corrections &lt;pack&gt; \[--rules FILE\] | apply the rule file |
| fix-transcript &lt;pack&gt; --find A --replace B \[...\] | whole-word text replacement |
| fix-abstract &lt;pack&gt; \[--editor "..."\] | edit the abstract, set reviewed |
| mark-reviewed &lt;pack&gt; | sign off, re-sync hash |
| ungrounded --dir DIR \[--csv FILE\] | names absent from the transcript |
| review \[&lt;pack&gt; \\\| --csv FILE --row N\] \[...\] | audio + editor repair |
| slim &lt;pack&gt; \[--out FILE\] | stt-slim/1 projection |
| index --dir DIR | rebuild transcripts.index.jsonl |
| triage --dir DIR | build the triage worklist (Go port pending) |
| corrections-sheet --dir DIR | build the corrections worklist (Go port pending) |

summarise.exe
-dir│-pack, -model, -review-out, -chunk-words, -force, -upgrade, -regenerate-reviewed.

# Scripts

| Script | Purpose |
| --- | --- |
| scripts\\run-transcribe.ps1 | transcribe: -File or -Dir |
| scripts\\run-summarise.ps1 | summarise: -Pack or -Dir |
| scripts\\start-llm.ps1 | start llama-server on 18432 |
| scripts\\verify-all.ps1 | verify every pack in a folder |
| scripts\\loops.py | independent Python loop cross-check |
| scripts\\wer.py | word error rate against a golden transcript |
| scripts\\extract-keywords.ps1 | keyword extraction (\~30 min, not yet run) |

# 10. Expected runtimes
Intel i5-8400 @ 2.8 GHz, 16 GB RAM, no GPU.

| Task | Setting | Rate | Examples |
| --- | --- | --- | --- |
| Transcribe | small.en-q5\_1, 6 threads | 2.7–3.1× realtime | 45 min → 15 min; 80 min → 26 min; 92.6 min → 35 min |
| Transcribe (competing with LLM) | same | \~1× | wait for the LLM to finish |
| Summarise | qwen2.5-3b-instruct, chunk 3500/150 | \~68 s per call | 5,000 words → 3 calls ≈ 3 min; 12,000 → 5 calls ≈ 6 min; 16,000 → 6 calls ≈ 7 min; 24,000 → 9 calls ≈ 10 min; 41,000 → 14 calls ≈ 15 min |

244 packs of average length is roughly 20–30 hours of LLM time: plan several nights.

# 11. Troubleshooting

| Symptom | Cause | Remedy |
| --- | --- | --- |
| Antivirus blocks transcriber.exe on another PC | unsigned multi-MB Go binary | build with -ldflags "-s -w", add an exclusion for dist\\, code-sign for distribution |
| summarise: pass exactly one of -dir or -pack | script passed neither or both | use -Pack or -Dir, not both |
| sttpack: unknown command "-pack" | summarise.exe was built from cmd\\sttpack | rebuild: go build -o dist\\summarise.exe .\\cmd\\summarise |
| summariser aborts with wsarecv after \~30 s | endpoint security resetting idle loopback HTTP | run the LLM on port 18432 (start-llm.ps1) |
| invalid character 'ï' looking for beginning of value | a CSV passed where a pack was expected (UTF-8 BOM read as JSON) | use review --csv FILE --row N |
| error: create log: open -all\\transcribe-….log | PowerShell 5.1 dropped an empty $Dir and bound the flag value to the next flag | check the variable is set; the script now guards empty -Dir |
| files=0 skipped=N | every file already has a pack | use -Force, or another -Dir |
| Text looks glued together (oftheir) | console wrap at \~120 columns | check the file; if the file is clean, ignore |
| VS Code shows undefined: C.xxx | stale gopls CGo cache | Developer: Reload Window |
| SÃ¶lle / S├╢lle when reading a file | Get-Content -Raw decoded UTF-8 as ANSI | use \[IO.File\]::ReadAllText or -Encoding UTF8 |
| Music section transcribed as lyrics and not excluded | the detector recorded no span there | add -M markers in review |
| An exclusion or inclusion did not take | marker added outside a span before loop.manual\_excluded existed | redo in review; both directions are now recorded |

# Appendix A — scripts superseded by sttpack tools
Move these to scripts\archive\ (or delete). Keep any marked keep until the named replacement is confirmed in daily use.

| Script | Replaced by | Disposition |
| --- | --- | --- |
| run-batch.ps1 | renamed run-transcribe.ps1 (-File / -Dir) | migrated — delete old name |
| summarise-one.ps1 | renamed run-summarise.ps1 (-Pack / -Dir) | migrated — delete old name |
| review-span.ps1 | sttpack review --csv … --row N | delete |
| abstract name-audit (PowerShell) | sttpack ungrounded --dir … --csv … | delete |
| get-mp3info.ps1 | sttpack info, scripts\\mp3info | delete |
| scripts\\dumpwav, scripts\\mp3info (Go diagnostics) | sttpack extract --format all | archive |
| build-triage.ps1 | sttpack triage --dir | keep until Go port lands |
| build-corrections-sheet.ps1 | sttpack corrections-sheet --dir | keep until Go port lands |
| shared-opening check (one-off) | sttpack subcommand | keep until implemented |

Not superseded — keep deliberately: verify-all.ps1 (folder-level sweep), loops.py (independent cross-check of the Go detector), wer.py, start-llm.ps1, extract-keywords.ps1, run-transcribe.ps1, run-summarise.ps1.

Before archiving, check nothing else calls them:

Select-String -Path scripts\*.ps1, scripts\*.py -Pattern 'run-batch|summarise-one|review-span|build-triage|build-corrections' 

# Appendix B — outstanding items before the final documentation set
- Go ports of triage and corrections-sheet; retire the two PowerShell scripts.
- Move dist\corrections.txt to data\corrections.txt and update default paths.
- Shared-opening audit as a sttpack subcommand, wired into the batch workflow.
- Keyword extraction run and its output documented.
- scripts\build-all.ps1 so the three binaries are always rebuilt together.
- Final documentation issue after the extract/keyword stage, with the interim guide replaced rather than appended to.

--- End of interim issue.---
