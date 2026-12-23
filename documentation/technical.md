# L'Abri STT — Technical Reference

*Issue of 23 December 2026. Covers the Step 5 toolchain: hard links, `run-retranscribe.ps1`, `sttpack compare`, the review-abstract pass, the regeneration queue, and the offline summariser.*

---

## 1. Purpose

A fully local speech-to-text and summarisation pipeline for the L'Abri Ideas Library: ~2,400 MP3 lectures, each transcribed to a JSON **pack**, reviewed and corrected, summarised to an abstract, and from there projected for the web catalogue. Nothing leaves the machine; no cloud service is ever contacted.

Three executables, one source of truth:

| Binary | Source | Role |
|---|---|---|
| `transcriber.exe` | `cmd\transcriber`, `internal\whisper`, `internal\audio`, `internal\corrections`, `internal\pack` | audio → pack (whisper.cpp via CGo, miniaudio decode) |
| `sttpack.exe` | `cmd\sttpack`, `internal\pack`, `internal\format`, `internal\corrections`, `internal\summary` | administration: review, correct, verify, compare, project |
| `summarise.exe` | `cmd\summarise`, `internal\summary` | pack → abstract via a local llama.cpp server |

The **pack** (`stt-pack/1`) is the unit of work and the only authoritative artefact. Formatted transcripts, audits, worklists, slim projections and abstracts are derived from it or attached to it.

---

## 2. Repository Layout

```text
C:\Users\Barbara\docker\stt\
  cmd\
    transcriber\      main.go, batch.go, packbuild.go, correct.go
    sttpack\          main.go, transcript.go, ground.go, rec.go, sheet_*.go, index.go,
                      review.go, review_abstract.go, compare.go
    summarise\        main.go
  internal\
    audio\            load.go, stt_audio.cpp            (miniaudio decode, UTF-8-safe)
    whisper\          whisper.go, stt_whisper.c, stt_whisper.h
    corrections\      corrections.go (+ tests)          (rule engine, shared by both binaries)
    format\           format.go                         (six transcript renderings)
    pack\             pack.go, loops.go, state.go, pack_test.go, loop_test.go, state_test.go
    summary\          summarise.go, client.go, prompt.go, clean.go, ground.go, ground_test.go
  scripts\
    run-transcribe.ps1, run-summarise.ps1, start-llm.ps1, verify-all.ps1,
    Sync-Mp3Directories.ps1, Convert-CopiesToHardLinks.ps1, run-retranscribe.ps1,
    build-all.ps1, loops.py, wer.py, extract-keywords.ps1, archive\
  dist\corrections.txt          (rule file source of truth; copied to runtime as corrections.txt)
  models\ggml-small.en-q5_1.bin
  documentation\
  third_party\whisper.cpp\      submodule, pinned 8bf716f
```

Runtime folder (separate, `C:\Users\Barbara\labri_audio_files\stt\`): the three `.exe`s, the operational scripts, `corrections.txt`, `models\`, and the four data folders `batch_run\`, `batch_rerun\`, `batch_transcribed\`, `finalised\`. Each data folder keeps only `*.mp3` and `*.stt.json` at its root; shared artefacts go in `out\` (log, index, sheets, queue, sync reports).

`scripts\build-all.ps1` builds all three binaries into the runtime folder and refreshes scripts; it never touches data folders, `corrections.txt` or `models\`.

---

## 3. Toolchain & Build

Go 1.26.3 windows/amd64, CGO_ENABLED=1, GCC 16.2.0 from w64devkit (`C:\Tools\w64devkit\bin`, x86_64-w64-mingw32), CMake 4.4.4, Ninja, Git 2.55. The Go binaries link only `ADVAPI32.dll`, `KERNEL32.dll`, `msvcrt.dll` — no MinGW DLLs, no `-extldflags=-static` needed.

Always build with `-ldflags "-s -w"`: it strips DWARF/symbols (Kaspersky false positive on GCC 8.3 output was content-based, tracked by DWARF; stripped builds run) and shrinks the binary.

### whisper.cpp static libraries

CMake flags:

```text
-DCMAKE_BUILD_TYPE=Release
-DCMAKE_C_COMPILER/CXX = w64devkit gcc/g++
-DWHISPER_BUILD_IS_DEV=OFF -DWHISPER_BUILD_EXAMPLES=ON
-DWHISPER_BUILD_TESTS=OFF -DWHISPER_BUILD_SERVER=OFF
-DBUILD_SHARED_LIBS=OFF -DGGML_STATIC=ON
-DGGML_NATIVE=OFF (release; ON for development max performance)
-DGGML_AVX=ON -DGGML_AVX2=ON -DGGML_FMA=ON -DGGML_F16C=ON
-DGGML_CPU_REPACK=OFF      (GCC 16 const-correctness error in repack.cpp)
```

Archives produced: `libwhisper.a`, `ggml.a`, `ggml-base.a`, `ggml-cpu.a`, `libparakeet.a`, `libcommon.a` (example-only — exception engine, `read_audio_data`; linked by `internal\audio`). No DLLs.

IMPORTANT: sources stay in `third_party\whisper.cpp`; never copy `.c/.cc/.cpp/.h` into a Go package (CGo would compile them into the package → `multiple definition of main`).

### Go binaries

```powershell
go test ./internal/... ./cmd/...
go build -ldflags "-s -w" -o dist\transcriber.exe .\cmd\transcriber
go build -ldflags "-s -w" -o dist\sttpack.exe     .\cmd\sttpack
go build -ldflags "-s -w" -o dist\summarise.exe   .\cmd\summarise
```

`build-all.ps1` does the same into the runtime folder. `sttpack.exe` and `summarise.exe` must be built from the same tree: the review-abstract preview and the summariser must share one exclusion rule.

Commands are dispatched in `cmd\sttpack\main.go`: `run()` parses flags (`--name value` or `--name=value`), then a `switch cmd` over subcommands; `usage()` lists them. New subcommands: dispatch in `run()`, usage lines in `usage()`, implementation in a new `cmd\sttpack\<name>.go`.

CGo notes: `internal\audio\load.go` has `#cgo CXXFLAGS: -I${SRCDIR}/../../third_party/whisper.cpp/examples -std=c++17` and `LDFLAGS: -L…/build/examples -lcommon`, with `stt_audio.cpp` wrapping `::read_audio_data`. `internal\whisper\whisper.go` links `-lwhisper -lggml -lggml-base -lggml-cpu` (see its `#cgo` block) and uses `stt_whisper.c` (C) as the C-visible shim. gopls can cache stale CGo info; fix with Developer: Reload Window.

---

## 4. Audio Decode Pipeline

### 4.1 Unicode-safe in-memory decode

MinGW's `fopen`/miniaudio mishandles non-ASCII UTF-8 paths on Windows. `internal\audio` therefore reads the file with Go's `os.ReadFile` (native UTF-16) and passes the bytes to the in-memory `read_audio_data(const char*, size_t, ...)` overload via `stt_read_audio_mem`. `read_audio_data` decodes and resamples to 16 kHz mono (`COMMON_SAMPLE_RATE`), returning `[]float32`. MP3 filenames are never renamed (R2 keys depend on exact names).

### 4.2 Inference

`internal\whisper` CGo wrapper: `Options{Threads, UseGPU, Quiet}`, `New(modelPath, opts)`; `stt_whisper.c` sets `WHISPER_SAMPLING_BEAM_SEARCH` with `p.beam_search.beam_size = 5`, `p.beam_search.best_of = 5` (inside the `beam_search` union member, not top-level), `language "en"`, print flags false, `single_segment=false`. `stt_silence_logs()` calls `whisper_log_set(ignore, NULL)`. A repetition-loop detector (see §6) flags damaged transcripts; `-no-context` re-runs decode windows independently (`condition_on_previous_text=false`).

### 4.3 Corrections engine (`internal\corrections`)

One engine, shared by `transcriber.exe` (live during transcription) and `sttpack apply-corrections` (retro). Rule file `corrections.txt`, one rule per line:

```text
# literal rule: whole-word match, case adapted to the source
Sura => Surat
# regex rule: Go regexp, matched case-insensitively, $1 group expansion
(\w+) Sole => $1 Sölle
```

Parsing: `From`, `To` (regex if `From` compiles with metacharacters, else literal); a `#` starts a comment; blank lines ignored. Literal rules are anchored with ASCII word boundaries adaptively (Go's `\b` is ASCII-only — a rule ending in an accented rune must not rely on `\b`, so the engine builds custom ASCII-word-boundary anchors around the pattern and treats `IsASCIIWordByte` for the adjacent runes). Regex rules compile case-insensitively and expand `$1` groups. Missing rule files are not fatal (optional `corrections.txt`).

Every application is audited: `CorrectionApplied{SegmentIndex, From, To, Rule, When}` recorded in the pack's `corrections.applied`; `fix-transcript` writes provenance `manual:` and does not record a rule.

Tests: `TestLoadAndApplyPackSegments`, `TestMissingOptionalFile`, `TestRuleEndingInAccentedLetterMatches`.

The file lives in the repo at `dist\corrections.txt` (source of truth, ~47 rules) and is copied to the runtime folder as `corrections.txt`.

---

## 5. Batch Execution

`transcriber.exe -dir DIR` walks `DIR` for audio files, skips those with a pack unless `-force`, logs to `<DIR>\out\transcribe-yyyymmdd-hhmmss.log`, and writes `<stem>.stt.json` beside each audio file (`-pack auto|NAME`). Flags: `-m model -model`, `-dir`, `-t threads`, `-all` (write the six formats as well), `-force`, `-no-context`, `-audit 0.2`, `-corrections FILE`, `-on-interrupt finish`, `-quiet`.

`-on-interrupt finish`: Ctrl+C lets the current file complete and be written, then exits — the property that makes the overnight batch safe.

`run-transcribe.ps1` wraps the CLI (validates `-Dir` / model / binary, never passes an empty `-Dir`, rebuilds `out\transcripts.index.jsonl` after the run). `run-retranscribe.ps1` is the `-no-context` variant for `batch_rerun` (requires an MP3 in the folder; refuses empty/missing dirs; default model `models\ggml-small.en-q5_1.bin`; `-Force`, `-All`).

`transcriber` and `llama-server` must not run together (both want 6 cores; ~2.7× vs ~1× realtime).

Concurrency is fixed at the wrapper level: 6 threads (`-t 6`). OpenMP from ggml is engaged (10 threads configured; `n_threads` set by the wrapper).

---

## 6. Pack Format (`stt-pack/1`)

```json
{
  "schema": "stt-pack/1",
  "created_utc": "2026-11-26T21:49:14Z",
  "updated_utc": "20261222T101500",
  "source": {"file": "…mp3", "audio_hash": "…", "duration_seconds": 4933.9},
  "model": {"name": "small.en-q5_1", …},
  "run": {"started_utc": "…", "finished_utc": "…", "wall_seconds": 0,
          "condition_on_previous_text": true, "truncated": false, …},
  "transcript": {"text": "…", "text_sha256": "…", "segments": [
      {"start": 0.0, "end": 11.0, "text": "…", "tokens": [{"p": 0.93, …}]}
  ]},
  "statistics": {"words": 9530, "wpm": 105, "mean_token_confidence": 0.929,
                 "loop_density": 0.002, "repetition_seconds": 110.56, …},
  "loop": {"density": 0.002, "flagged": false, "spans": [
      {"start": 1866.0, "end": 2016.0, "trigger": "music", "flagged": false}],
      "included": [{"start": …, "end": …, "source": "manual"}],
      "manual_excluded": [{"start": …, "end": …, "marker": "M"}]},
  "summary": {"abstract": "…", "model": "qwen2.5-3b-instruct",
              "prompt_version": "abstract-v9@3500",
              "source_text_sha256": "…", "reviewed": true, "reviewed_utc": "…",
              "ungrounded_terms": ["…"]},
  "corrections": {"applied": [{"segment": 3, "from": "Sura", "to": "Surat",
                               "rule": "manual:", "when_utc": "…"}]}
}
```

Schema notes:

- `created_utc` is RFC 3339 and immutable (provenance). `updated_utc` is `yyyymmddhhmmss` (layout `20060102150405`), stamped automatically inside `pack.WriteAtomic` on **every** tool write; commands never set it by hand.
- `source.audio_hash` — SHA-256 of the audio bytes (duplicate detection: `___50`/`___51`, `___59`/`___61`, `___100`/`___101` are duplicate pairs).
- Tokens carry per-token probability `p`; `mean_token_confidence` is the weighted mean. `statistics.repetition_seconds` (was `looped_seconds`) is populated for non-looping files with music spans too.
- `loop.spans` stores regions whether or not the transcript is flagged: `flagged` (on the region) distinguishes a region from a "transcript is looping" verdict. `Flagged` on the whole `Loop`, `IsLoop()` reads it. Spans are persisted even when not flagged so the summariser can exclude lyrics.
- `loop.included` / `loop.manual_excluded`: recorded by `sttpack review` when a person deletes or adds an exclusion marker. They survive later text edits via `recheck` and the loop detector re-run.
- `summary.source_text_sha256` — the transcript hash the abstract was written against; **staleness** is `source_text_sha256 != transcript.text_sha256`.
- `summary.reviewed` / `reviewed_utc` — human sign-off. `IsReviewed()` on the pack. `mark-reviewed` and `fix-abstract` set it and re-sync `source_text_sha256`.
- Verdict terms: a span with low wpm and `trigger` unknown may be an unrecoverable off-mic region; a `trigger=music` span with low wpm is music and should not be read as a loop.

### Integrity rules

`sttpack verify <pack>` re-renders every format and compares against the stored text form: the text is linked to segments, `text_sha256` matches the rebuilt `Transcript.Text`; every format is byte-identical to a fresh render; the rendered format outputs regenerated deterministically. Derived files (`.txt`, `.timestamp.txt`, `.markers.txt`, `.srt`, `.vtt`, `.json`, `.audit.txt`, `.stats.json`, `.slim.json`) are never authoritative. `triage.csv` and `corrections.csv` are **working records**, not reports: they carry administrator decisions and notes and are regenerated around them, never from scratch.

### `Pack.RefreshTranscript`

The single mutation point for transcript text. Given a pack and a list of applied corrections (or edits), it rebuilds `Transcript.Text` from the segments (joining with newline/spacing rules), recomputes `text_sha256`, the `statistics` (words, characters, tokens, mean confidence) and re-runs the loop detector, preserving `loop.included` / `loop.manual_excluded`. Every edit path (`apply-corrections`, `fix-transcript`, `review-abstract` transcript edits) ends here, then `WriteAtomic` and `verify`. The summary is not touched in a way that clears `reviewed`; instead staleness (hash mismatch) is what the summariser reads.

### Summary state (`pack.SummaryState`)

```go
SummaryMissing, SummaryFresh, SummaryStale, SummaryReviewed
```

`SummaryState()` (pack.go:442) computes: missing if `Summary == nil`; reviewed if `IsReviewed() && stale`; stale if `source_text_sha256 != transcript.text_sha256`; fresh otherwise. `summarise.exe` consults it: `reviewed` and not `-regenerate-reviewed` and not queued → skip with a warning; `stale` or `upgrade` → regenerate; `fresh` → skip.

### `sttpack compare` — advisory verdict rules (`cmd\sttpack\compare.go`)

Compares incumbent packs (`--dir`) against candidate packs (`--against`), both by stem. `compareVerdict(inc, cand)` classifies:

| Verdict | Condition (first match) |
|---|---|
| `identical` | same words, spans, |density| < 0.0005 and |conf| < 0.0005 |
| `promote?` | candidate density < incumbent − 0.005 and candidate conf ≥ incumbent − 0.015 |
| `promote?` | candidate spans < incumbent spans and candidate density ≤ incumbent + 0.005 and conf ≥ incumbent − 0.015 |
| `promote?` | |density change| ≤ 0.005 and candidate conf ≥ incumbent + 0.02 |
| otherwise | `no gain` |

`pending` = MP3 present in candidate, no pack yet; `no incumbent` = candidate pack has no match in `--dir`. Incumbent warnings: `incumbent reviewed` (promoting discards the reviewed abstract), `incumbent tuned (N incl, M excl)`. Sorting: promote? first, then density delta desc. `--stem` is read-only: VLC on the candidate folder's MP3 (falling back to incumbent), window = union of incumbent and candidate spans ± (10 s before, 20 s after), gVim `-O` incumbent left / candidate right with `diffthis`, `readonly nomodifiable`, `[mm:ss]` prefixes and `-M`/`-L`/`-!` markers. Promotion is manual (printed `Copy-Item` + `verify` + `index`).

---

## 7. Repetition & Music Span Detection

`internal\pack\loops.go`: `DetectLoops(segs, words)` quantised into 100-word windows; a window is a repetition candidate when the fraction of n-grams seen before exceeds a threshold; windows merge into spans. Density = repeated-word fraction, capped at 1.0 (overall and per-window; overlapping n-grams used to exceed 1.0 — e.g. 1.4 on `___64`). `flagged` = density > threshold (currently ~0.05 is the practical warning level; see `loop.flagged`).

- Trigger hints: `music`/`laughter` come from brackets `[Music]`/`[Laughter]`/`♪` in the text; `unknown` otherwise. The Go detector and `scripts\loops.py` must strip the same bracketed markers, or the two report different densities (apostrophe handling: Go keeps apostrophes; `loops.py` historically stripped them — align if a discrepancy shows).
- `last_seconds` bug fixed: the detector used to `break` after the first match (gave 8867.8 instead of 10237.8 s). It now scans all windows tracking `seenFirst`.
- `LoopSpan.Flagged` false means "region detected, transcript not looping" (e.g. music spans, `___28`, `___109`). `IsLoop()` reads `Flagged`, not span count.
- `loop.included` / `loop.manual_excluded` written by `review` (see §9) let a human re-include a detected span or exclude a line the detector missed; these lists are authoritative over the detector for the summariser's exclusion rule, which is exactly the `-M`/`-L`/`-!` markers.
- Empirical density after `-no-context` re-runs: `___0` 0.194 → 0, spans → none; `___146` 0.428 → 0.014. Density is the primary quality signal: "density first, transcript second, abstract third, sign-off last".
- Tests: `TestDetectLoopsLocalised` (400-word loop inside 15,400 words of clean speech); pack loop tests all pass.

---

## 8. Local Summariser (Phase 3)

### 8.1 Runtime

`llama-server` on `http://127.0.0.1:18432` (started by `scripts\start-llm.ps1`), default model `qwen2.5-3b-instruct` (GGUF, Q4_K_M), 7B available via `-Model "C:\models\Qwen2.5-7B-Instruct-Q4_K_M.gguf"` (measured worse on `___70` and ~2× wall time). Port 18432 is deliberate (endpoint security resets some ports after ~30 s idle → `wsarecv` abort).

`summarise.exe` flags: `-dir` | `-pack` | `-queue FILE` (exactly one), `-model`, `-endpoint` (loopback only unless `-allow-remote`), `-chunk-words` (3500), `-overlap-words` (150), `-temperature`, `-seed`, `-max-tokens`, `-timeout` (20 min), `-q`, `-upgrade` (regenerate if `prompt_version` differs), `-force`, `-regenerate-reviewed`, `-review-out FILE`.

### 8.2 Pipeline

Map-reduce, chunked:

1. **Clean** (`internal\summary\clean.go`): build the source text from segments, excluding any segment covered by a loop/music span (or with a marker), applying the same rule as `review`'s `-M`/`-L`/`-!` markers; record `ExcludedSpans`, `ExcludedSeconds`, `CleanedWords`.
2. **Map**: split into ~3,500-word chunks with 150-word overlap; prompt `mapRules`; one HTTP call per chunk, count in `Report.Calls`.
3. **Reduce**: combine chunk summaries with `abstractRules` into one `abstract`, target length 100–200 words (avg 145). Call count in `Report.Calls` includes map + reduce.
4. **Ground** (`UngroundedTerms`): capitalised words in the final abstract absent from both source text and title — stored in `summary.ungrounded_terms` for `sttpack ungrounded`.
5. **Write**: `p.SetSummary(...)` keeps `SourceTextSHA256 = p.Transcript.TextSHA256`; `WriteAtomic` bumps `updated_utc`. Skipped if state fresh (see §6).

`Report`: `Calls`, `Chunks`, `CleanedWords`, `ExcludedSpans`, `ExcludedSeconds`, `Elapsed`, `Truncated`. `run-summarise.ps1` wraps flags; `-Dir` resume is state-driven (table in §6).

### 8.3 Length enforcement

The prompt asks for 100–200 words; the reducer is instructed to compress, and `maxTokens` caps output. Outliers (75–245 words in the 111-pack run) are handled by `fix-abstract` rather than prompt churn; v5/v6 length regressions came from touching `abstractRules` — v9 keeps it frozen.

### 8.4 Prompt (`abstract-v9`)

`internal\summary\prompt.go`: `const PromptVersion = "abstract-v9"`; `sharedRules` carries an additive bullet requiring explicit attribution of multiple voices in review/intro lectures (Paris vs Harris vs Keyes); `abstractRules` untouched since v4. The chunked text is decorated with `[mm:ss]` markers for the excluded-span instructions. Version stored per abstract as `abstract-v9@3500`.

### 8.5 Output and staleness

- `summary.source_text_sha256` links abstract to transcript; a transcript edit makes the pack **stale** (mechanical, hash-based). `summary.reviewed` is the human's approval, not cleared by a stale edit.
- `reviewed` and stale with no `-regenerate-reviewed`: skip with the message "abstract is reviewed and the transcript has changed since; run fix-abstract to re-sync it, or pass -regenerate-reviewed to overwrite".
- **Regeneration queue** (`<dir>\out\summarise-queue.txt`): one line per decision:

```text
<utc>  <stem>  <reason>  <regen|hold>
20261222T212157Z 1 Peter part 1_ Introduction - Richard Bradford___2 transcript-edit regen
```

`sttpack review-abstract` appends `regen` (answer `Y`) or `hold` (`n`) when a transcript edit makes the abstract stale; nothing runs at the prompt. `summarise.exe -queue FILE`: builds the pack list from `regen` lines (packs live one level above `out\`), bypasses the reviewed guard for those `queued[stem]` only, and **removes the pack's line when the write succeeds**; `hold` lines and failed/missing packs keep their line. The stem may contain spaces — `readQueue` parses from both ends (timestamp first, reason and action last, stem = fields 1..len−2). `removeQueueLine` rewrites the file atomically. Summary: `queue drained: N regenerated, N still queued (missing or failed), N on hold`.

---

## 9. Transcript Correction Workflow

Three tiers, each recorded in the pack:

1. **Global phrase-anchored rules** — `corrections.txt` applied live by `transcriber.exe` and retro by `sttpack apply-corrections <pack> --rules FILE`. Rules ending in accented runes were fixed (see §4.3): `Dorothea Sole => Dorothee Sölle`, `Suzanne => Cézanne` (21 occurrences across four packs, all correct), `Gogau => Gauguin`, `Sura => Surat`, `Deadliss => Dedalus`, `Paul Clay => Paul Klee`, `Rookmacher/Rupmacher => Rookmaaker`, `damas elves the vignon => Demoiselles d'Avignon`, `tridum => triduum`, `the fove => the Fauves`, `Herbert Reed => Herbert Read`, `Cezanne => Cézanne`.
2. **Per-pack edits** — `sttpack fix-transcript <pack> --find A --replace B [--case-sensitive] [--substring] [--dry-run]`. Whole-word by default (uses `IsASCIIWordByte` and custom boundaries, not `\b`); `--substring` opts into matching inside words; `find == replace` is rejected; a reviewed abstract triggers a warning. Provenance `manual:`. Used for context-sensitive errors: `___99` about Egypt 1900–1450 BC, `___123` (Mardei Keyes) OT women, `___72`/`___73` Cornelius, `___128` Spong/Sölle, `___146` Bach/Beethoven.
3. **Abstract edits** — `sttpack fix-abstract <pack> [--editor "..."]` edits the abstract (wrapped at 78 characters, `\r\n` endings), sets `reviewed=true`, re-syncs `source_text_sha256`. `mark-reviewed` is the same without text change.

Rules of evidence: a name in the **abstract** absent from the transcript is the defect (remove it); a name in the **transcript** may be correct (listen first); a speaker's **self-correction** is faithful (leave it, report intended form in the abstract); never supply a name from outside the recording; reproduce garbled speech exactly, do not substitute a better-known name.

**`sttpack review`** (repair tool, `cmd\sttpack\review.go`): plays VLC (10 s before / 20 s after the span; `--pad-before/--pad-after`), opens gVim with the transcript rendered as `[index mm:ss]` lines with `-M`/`-L`/`-!` markers (`-!` repeated/unintelligible dark red, `-M` music blue, `-L` laughter yellow); the target segment reversed; deleting a marker marks a span `included` (`loop.included`, `source: manual`), adding one marks a range `manual_excluded` with its marker letter. On save: preview all changes, prompt `[y]es / [N]o / [e]dit again`, then `Pack.RefreshTranscript`, `WriteAtomic`, `verify`, and rebuild the derived formats. `--csv FILE --row N` targets the numbered sheet row (row numbers are 1-based active rows, not spreadsheet rows). `review-abstract` is the abstract-first counterpart (§9.1 below).

**`sttpack review-abstract`** (`cmd\sttpack\review_abstract.go`): walks a folder in filename order (`--pending` default; `--all`; `--pack`), opens gVim two windows: abstract (wrapped 78, header with `#` lines carrying pack, model, count, `reviewed`, **ungrounded terms** list, first-occurrence note) on the left; transcript (as `review` renders) on the right; magenta `STTTerm` highlight on ungrounded terms in **both** windows; the pane order keeps the scrollbar on the transcript. The transcript is **editable here** (same confirm → `RefreshTranscript` → `verify` → loop analysis). After `:wq`: `Apply transcript edits? [y]es / [N]o / [e]dit again` → on a transcript change the **queue prompt** (`Regenerate the abstract at the next summariser run? [Y]es / [n]o, keep as approved / [l]ater`; default Y; `Y`/`n` append to the queue — nothing runs) → `[y]es sign off / [N]o keep unreviewed / [e]dit again / [s]kip / [q]uit pass`. `y` writes edits, sets `reviewed`, re-syncs, verifies; `N` writes edits, `reviewed` stays false; `e` reopens; `s` skip; `q` stop. End line counts visited / already reviewed / without abstract.

**`sttpack ungrounded --dir DIR [--csv FILE]`**: restricts to mid-sentence capitals plus a short vocabulary list; the first version flagged 104 of 111 (possessives, speaker's own name, sentence initials); the final form flagged 13 packs / 26 terms.

**`sttpack triage-sheet` / `corrections-sheet`**: Go rebuilds of the old scripts. Both read the existing CSV, carry `decision`/`status`/`note` forward, freeze vanished rows as `resolved`/`removed`, write a date-stamped backup under `out\*-backups\`, and refuse unless `--allow-empty` when a rebuild finds cycles resolved they have rows. Column reference: `documentation\Triage-Sheet.md`, `documentation\Corrections-Sheet.md`.

---

## 10. Versioning, Compression & R2 Sync

**Versioning**: `created_utc` (RFC 3339, immutable provenance) and `updated_utc` (14-digit UTC, bumped by `pack.WriteAtomic` on every tool write) are the pack's identity stamps. No tool sets `updated_utc` by hand — authors and administrators never hand-edit packs. `summary.prompt_version` (`abstract-v9@3500`) identifies the prompt that produced the abstract; `-upgrade` regenerates where it differs.

**Compression**: planned for R2 upload — `*.stt.json` gzipped to `*.stt.json.gz`.

**R2 sync design (not yet built)**: hybrid comparison — local MD5 vs R2 ETag (for single-part PUT, ETag = MD5), then compare `updated_utc`; carry `"v":"20261128091542"` in the MP3 `stt` metadata for browser-cache invalidation. Two-phase upload to the site: Phase 1 transcripts only; Phase 2 abstracts added. The publisher must handle `updated_utc` as the version and never rename objects (R2 keys equal exact filenames).

---

## 11. Empirical Findings (111 lectures, ~168 h audio)

**Transcription rate** (small.en-q5_1, 6 threads, i5-8400 2.8 GHz, 16 GB): ~2.7–3.1× realtime (45 min → 15 min; 92.6 min → 35 min). Upstream CLI base.en 7.15× (4 threads, beam 5/5); our wrapper base.en 12.07×. medium.en ~1.6× (3,112 s for 82 min); small.en 4.73×. Model behaviour: base.en vs medium.en ~1% WER on the 5-min clip (~6–8 word errors in 800); medium recovered "gong or a clanging cymbal" (1 Cor 13:1) and won most adjudicable disagreements (6–10 in 11,000 words) — but all three models miss "imperishable" → "perishable" (1 Peter 1:5, meaning inverted), and "unfading" → "unfailing"/"unfaming". Verse-accurate scripture transcription is out of reach for the CPU tier without human verification.

**Summarisation**: `qwen2.5-3b-instruct`, chunk 3500/150 → ~50–68 s per call. 111 × `abstract-v9@3500`, 0 failures; average 145.46 words, min 75, max 245 (93.7% within 100–200). ~5–6 h for the 111-pack corpus; 4 calls / 3m27s for a 7,624-word pack; 9 calls / 10m for 24,000 words.

**Loop detector**: found both damaged transcripts (`___0`, `___146` density 0.194 / 0.428, both `-no-context` re-runs → 0 / 0.014). `___64` (Keyes, 212 min) density 22% is genuine off-mic audience chatter (287/355 wpm), not a decoder loop; `___93` American Primitive has music spans. 4 music spans detected in Gospel Music `___28` (all genuine songs) and 0 false positives across 21.7 h. Duplicates by audio hash: `___50`/`___51`, `___59`/`___61`, `___100`/`___101`.

**Corrections/grounding**: 47 global rules, `Suzanne => Cézanne` fired 21× (all correct after listening). Grounding check (mid-sentence capitals) reduced 104 → 13 packs / 26 terms; real defects: fabricated names (`Cornelius` in `___72`/`___73`; `Hideo`/`Nakata`/`David`/`Fincher` in `___115`; `Heinrich Bock` in `___146`; "Mona Lisa Mustache" in `___145`), series boilerplate openings (4 Acts lectures), near-homophone ASR garbles. `___104` `God-focused` is benign (inflected form). Duplicate audio is a catalogue decision.

**Hard links**: `Sync-Mp3Directories.ps1` links new files to master; the 100 copies of 22/12 converted by `Convert-CopiesToHardLinks.ps1` (report `out\convert-links-report.csv`; verify with `fsutil hardlink list` or `Get-Item \| Select LinkType`; Explorer cannot tell). Caveat: an in-place edit (ID3) changes the master's bytes. Same-volume only (C:).

---

## 12. Known Limitations

- All validation is on one speaker/recording profile (L'Abri 22 kHz mono 32 kbps); `base.en` is not safe as a default without 2–3 other recordings.
- Repetition loops in genuinely noisy regions (off-mic audience discussion: `___64`) are not recoverable by re-transcribing; density stays high and spans are excluded from abstracts.
- `small.en-q5_1` under `-no-context` is the CPU quality ceiling; scripture proper nouns and rare words still need human review.
- `compare` is advisory only; promotion is a manual copy — the reviewed incumbent warning exists because promotion discards the reviewed abstract and tuning.
- `run-retranscribe.ps1` has not been exercised on a real candidate MP3 yet.
- The summary is one paragraph (the Gemini `abstract` shape); deeper keyword generation is planned (supplementary output, `extract-keywords.ps1`, ~30 min) and not built.
- `summarise.exe` and `sttpack.exe` must be rebuilt together; mismatched builds disagree about exclusion rules.
- Open: `sttpack clean --dir` (derived per-item cleanup), shared-opening audit subcommand, `recheck` corpus sweep, R2 upload tool.
- `scripts\loops.py` apostrophe handling differs from Go's `loops.go` — align or accept two numbers.
- Windows-specific toolchain quirks: GCC 16 needs `GGML_CPU_REPACK=OFF`; Kaspersky false-positives unstripped Go+CGo binaries; PowerShell 5.1 drops empty string arguments to native exes; `Get-Content -Raw` decodes UTF-8 as ANSI; gVim needs `-f` on Windows.
- Console wraps at ~120 columns producing apparent glued words (`oftheir`); the files are clean — check with a file reader, not the console.
- `review-abstract` and `compare` launch gVim with `-f`; `code --wait` for VS Code; no GPU anywhere on this workstation.
