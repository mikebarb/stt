# L'Abri STT — Technical Reference

## 1. Purpose

A fully local, zero-cloud speech-to-text and summarisation pipeline for long-form lecture recordings (45–210 minute MP3s), targeting Windows PCs.

| Phase | Deliverable | Status |
|---|---|---|
| **1. CPU Transcriber & Pack Tooling** | Standalone Go + CGo binaries (`transcriber.exe`, `sttpack.exe`), `stt-pack/1` archive format, batch runner, loop/music detection, corrections engine | **Complete & validated on 111 lectures** |
| **2. GPU Transcriber** | NVIDIA transcription pipeline emitting an identical `stt-pack/1` schema | Planned |
| **3. Local Summariser** | Local LLM (`llama-server`) generating catalogue abstracts into the packs | **Complete — `abstract-v9` on 111 lectures** |

Privacy is a design constraint, not an accident: no lecture text ever leaves the machine. The LLM server binds to loopback, and a non-loopback endpoint requires an explicit `-allow-remote` flag.

---

## 2. Repository Layout

```text
stt/
├── cmd/
│   ├── transcriber/        # Transcription CLI (single file & batch), pack builder
│   ├── sttpack/            # Pack admin: info, verify, recheck, summary, set-summary,
│   │                       #   fix-abstract, apply-corrections, fix-transcript
│   └── summarise/          # Phase 3: writes abstracts into packs via a local LLM
├── internal/
│   ├── audio/              # Go UTF-16 file read + C++ in-memory miniaudio decode bridge
│   ├── audiohash/          # Frame-level MD5 of the audio (ID3 ignored)
│   ├── corrections/        # Shared phrase/regex correction engine (pure Go)
│   ├── format/             # Renderers: txt, timestamp, markers, srt, vtt, json + audit
│   ├── pack/               # stt-pack/1 schema, atomic I/O, verify, loop detection,
│   │                       #   RefreshTranscript, summary staleness
│   ├── summary/            # Span excision, chunking, prompts, llama.cpp client, map-reduce
│   └── whisper/            # CGo wrapper over whisper.cpp static libraries
├── third_party/whisper.cpp/  # Submodule pinned at 8bf716f9 (v1.9.6 / ggml 1.0.0)
├── scripts/
│   ├── run-batch.ps1       # Production batch launcher (-Force, -NoContext)
│   ├── start-llm.ps1       # Starts llama-server for the summariser
│   ├── summarise-one.ps1   # Safe single-pack invocation
│   ├── classify.ps1        # Genre classification against a fixed taxonomy
│   ├── extract-keywords.ps1# Free keyword extraction from stored abstracts
│   ├── list-drive.ps1      # Drive folder listing via rclone
│   ├── dumpwav/, mp3info/, loops.py, wer.py
├── data/                   # genres.txt, keywords.txt, genre-truth.csv
├── docs/                   # This document and the User Guide
├── models/                 # GGML models (gitignored)
└── dist/                   # Built binaries + corrections.txt (gitignored)
```

---

## 3. Toolchain & Build

**Verified environment (Windows 10 x64)**

- Go 1.26.3 (`windows/amd64`), `CGO_ENABLED=1`, `GO111MODULE=on`
- w64devkit x64 at `C:\Tools\w64devkit\bin` — GCC/G++ 16.2.0 (`x86_64-w64-mingw32`)
- CMake 4.4.4, Ninja 1.13.2

```powershell
go env -w CC="C:\Tools\w64devkit\bin\gcc.exe"
go env -w CXX="C:\Tools\w64devkit\bin\g++.exe"
go env -w GO111MODULE=on
```

### whisper.cpp static libraries

```powershell
cmake -S third_party\whisper.cpp -B third_party\whisper.cpp\build `
  -DCMAKE_BUILD_TYPE=Release `
  -DCMAKE_C_COMPILER="C:\Tools\w64devkit\bin\gcc.exe" `
  -DCMAKE_CXX_COMPILER="C:\Tools\w64devkit\bin\g++.exe" `
  -DBUILD_SHARED_LIBS=OFF -DGGML_STATIC=ON `
  -DWHISPER_BUILD_EXAMPLES=ON -DWHISPER_BUILD_TESTS=OFF -DWHISPER_BUILD_SERVER=OFF `
  -DGGML_AVX=ON -DGGML_AVX2=ON -DGGML_FMA=ON -DGGML_F16C=ON `
  -DGGML_CPU_REPACK=OFF `
  -DGGML_NATIVE=OFF
```

- `GGML_CPU_REPACK=OFF` is **required** — GCC 16.2 hits a const-correctness error in `repack.cpp`.
- `WHISPER_BUILD_EXAMPLES=ON` is **required** — `libcommon.a` provides `read_audio_data`.
- `GGML_NATIVE=OFF` for portable release builds; `ON` for a single-machine dev build.
- Produces static archives only. No DLLs.

### Go binaries

```powershell
go test ./internal/... -v
go build -ldflags "-s -w" -o dist\transcriber.exe .\cmd\transcriber
go build -o dist\sttpack.exe .\cmd\sttpack
go build -o dist\summarise.exe .\cmd\summarise
```

`-ldflags "-s -w"` strips DWARF/symbols: smaller binary, and it avoids antivirus false positives (Kaspersky flagged unstripped CGo output as `Trojan-PSW.Win32.Convagent.gen`).

`transcriber.exe` imports only `ADVAPI32.dll`, `KERNEL32.dll`, `msvcrt.dll`. No Python, no ffmpeg, no MinGW runtime DLLs.

---

## 4. Audio Decode Pipeline

### 4.1 Unicode-safe in-memory decode

MinGW's `fopen`/`std::ifstream` interpret `const char*` using the Windows ANSI codepage, so non-ASCII paths fail. The pipeline avoids this entirely:

1. `audio.Load(path)` reads bytes via Go's `os.ReadFile` (native `CreateFileW`, UTF-16).
2. `internal/audio/stt_audio.cpp` passes the buffer to `read_audio_data(const char*, size_t, ...)`.
3. miniaudio detects the format from the bytes, decodes and resamples to **16 kHz mono float32**.

This replaced a `go-mp3` path that silently distorted audio (peak pinned at exactly 1.0000, RMS −20.8 dBFS, speech unintelligible) and produced false repetition loops. The decoder, not the model, was the original problem.

### 4.2 Inference

- Beam search: `WHISPER_SAMPLING_BEAM_SEARCH`, `beam_size = 5`, `best_of = 5`.
- Rolling context on by default; `-no-context` disables it.
- Token probabilities retained for mean/min confidence and the low-confidence audit sidecar.

### 4.3 Corrections engine (`internal/corrections`)

One engine, shared by `transcriber.exe` and `sttpack.exe`. Rule file format (`dist/corrections.txt`):

```text
# literal rule: whole-word match, case adapted to the source
sensorous => censorious
5th Jubilee => Fisk Jubilee

# regex rule: Go regexp, matched case-insensitively, $1 group expansion
regex: (contracts? and )lessons\b => ${1}lessens
```

Rules apply in file order, once each, so later rules see earlier output. The file's SHA-256 is recorded in every pack that used it.

---

## 5. Batch Execution

- **Discovery & resume:** skips any MP3 whose expected outputs and pack are complete, unless `-force`.
- **Atomic writes:** every artefact written via temp-file + rename.
- **Graceful interrupt:** `-on-interrupt finish` completes the active lecture, writes all artefacts, then exits.
- **Diagnostics:** timestamped log plus a JSONL stats file appended per lecture.

---

## 6. Pack Format (`stt-pack/1`)

One file per lecture: `<stem>_<model-tag>.stt.json`.

| Section | Contents |
|---|---|
| `schema` | `"stt-pack/1"` |
| `created_utc` | Immutable RFC3339 UTC of first transcription |
| `updated_utc` | 14-digit UTC `yyyymmddhhmmss`; advanced automatically by every `WriteAtomic` |
| `tool` / `model` / `run` | Tool version, GGML model identity, timings, threads, sampling, context flag |
| `source` | MP3 filename, frame-level MD5 `audio_hash`, size, duration |
| `corrections` | Rules file path + SHA-256, and every replacement with its segment index |
| `statistics` | Words, characters, segments, tokens, WPM, seg/min, mean/min token confidence, low-confidence count, `loop_density`, `repetition_seconds` |
| `audit` | Low-confidence tokens below threshold (default 0.2) |
| `loop` | Repetition and music span analysis (§7) |
| `transcript` | Prose `text`, `text_sha256`, timestamped `segments`, per-token probabilities |
| `summary` | Phase 3 abstract + provenance (§8) |

### Integrity rules

- `transcript.text` must equal the text rendered from `transcript.segments` — `sttpack verify` enforces this across all six output formats.
- Packs are **never hand-edited.** All mutation goes through `transcriber`, `sttpack` or `summarise`, so `updated_utc`, `text_sha256` and statistics stay consistent.
- `summary.source_text_sha256` links an abstract to the exact transcript it was written from. `Pack.IsSummaryStale()` compares it against `transcript.text_sha256`; a transcript edit flips the flag automatically.

### `Pack.RefreshTranscript`

Rebuilds every transcript-derived field after an edit: `Transcript.Text` (via `RenderSegments`, byte-identical to what `verify` expects), `TextSHA256`, word/character/WPM counts, loop analysis, and `Corrections.Applied`. Acoustic fields (`tokens`, confidences, audit) are left untouched as the raw Whisper record. The attached summary is **not** modified — it goes stale by design.

---

## 7. Repetition & Music Span Detection

Whisper's rolling context can lock into a repetition loop while reporting normal confidence (0.93+). Confidence alone cannot detect loops.

1. Normalise words — lowercase, strip punctuation and `♪`, keep internal apostrophes.
2. **Global 10-gram count** → `count`, `density` (capped at 1.0), `first_seconds`, `last_seconds`.
3. **Sliding window** — 200-word windows stepped by 100 words — locates localised repetition. Adjacent flagged windows merge into `spans` with `start`, `end`, `phrase`, `density` (≤ 1.0), `words_per_minute`, `trigger` (`music`, `laughter`, `unknown`).
4. Two distinct signals:
   - `loop.flagged == true` — the whole transcript exceeded the threshold. The batch runner prints a warning recommending `-no-context`.
   - `loop.flagged == false` with spans — a clean transcript containing localised repetition (songs, choral excerpts). Spans persist so the summariser can exclude lyrics.

Density can exceed 1.0 from overlapping n-grams and is capped at 1.0 both overall and per window.

---

## 8. Local Summariser (Phase 3)

### 8.1 Runtime

`llama-server` (llama.cpp), bound to `127.0.0.1`, serving a GGUF model over an OpenAI-compatible API. No telemetry, no cloud, no model updates — the weights are bit-identical before and after every run.

**Port 18432, not 8080.** Endpoint-security HTTP monitors (Kaspersky) proxy standard HTTP ports and reset idle sockets after 30 seconds of silence. During CPU prefill the server sends nothing for 30–60 seconds, so the connection was killed mid-request. A non-standard port bypasses the proxy entirely with no antivirus weakening.

**`--parallel 1` is required.** The default of 4 slots divides the context: with `--ctx-size 8192`, each slot gets only 2048 tokens, smaller than one lecture chunk.

```powershell
.\scripts\start-llm.ps1                                          # 3B
.\scripts\start-llm.ps1 -Model "C:\models\Qwen2.5-7B-Instruct-Q4_K_M.gguf"
```

### 8.2 Pipeline

1. **Span excision** — every `loop.spans` region is removed and replaced with an inline marker (`[... 3m10s of music omitted ...]`). Removed spans are excluded from the word count, so the marker never counts as content.
2. **Chunking** — sections are cut at segment boundaries at ~3,500 words, with 150 words of overlap so an argument crossing a seam is visible in full to one of the two calls.
3. **Map pass** — one call per chunk, producing 3–5 factual bullets (~80 words) per chunk.
4. **Reduce pass** — one call over all the notes, producing the abstract.

A single chunk skips the map pass and goes direct.

### 8.3 Length enforcement

Length is enforced **in code**, never requested in prose. Small models cannot count words reliably, and six prompt versions proved it: asking for a word range produced 43–103 words regardless of the instruction. The final paragraph is checked, and below `minAbstractWords` (100) one **extend** call asks the model to lengthen the paragraph using the notes already in hand — a task a 3B performs reliably. A short output is therefore rare and flagged.

### 8.4 Prompt (`abstract-v9`)

`sharedRules` governs the map, reduce and direct calls alike:

- use only what the source states; no outside biography, history or theology;
- never invent a scripture reference, name, date or historical detail — a vague sentence beats a fabricated citation;
- copy every personal name, place and title exactly as written, even if oddly spelled; never complete or reconstruct one from memory;
- distinguish the speaker's own position from views they describe in order to answer them — attribute opposing views to their holders;
- do not quote Scripture verbatim (ASR renders *"imperishable"* as *"perishable"*);
- omission markers were removed before the model saw them — never speculate about their contents.

`abstractRules` governs the final paragraph: open on the subject with an exemplar shape, name the passages and thinkers, reach the lecture's constructive conclusion, report signs as signs, keep qualifications attached to the claims they qualify, synthesise rather than enumerate sections, and avoid filler phrasing.

**`abstract-v8` fixed attribution inversions.** v7 produced *"Keyes argues that sacred activities are more spiritually important than secular activities"* for a lecture whose title is *All of Life Under the Lordship of Christ* — the position being dismantled. v9 produces *"Keyes challenges the traditional sacred/secular dichotomy"*.

**`abstract-v9` fixed review-format conflation.** For a lecture reviewing Jenell Williams Paris's book, v7 merged the author and the reviewer into one subject. v9 attributes each claim to the right voice.

`PromptVersion` is stamped as `abstract-v9@3500`, combining the prompt version with the chunk size so abstracts from different configurations are never confused.

### 8.5 Output and staleness

The abstract is written into `pack.summary` with `model`, `prompt_version`, `generated_utc`, `source_text_sha256` and `reviewed=false`. `summarise.exe` skips any pack whose summary is present and fresh.

- `-force` — regenerate everything.
- `-upgrade` — regenerate only packs whose `prompt_version` differs from the current one. This is the correct flag for a version migration, because it resumes cleanly after an interruption.

---

## 9. Transcript Correction Workflow

Three tiers, by blast radius:

| Tier | Scope | Mechanism | Tool |
|---|---|---|---|
| **1. Global rules** | Unambiguous ASR errors safe across the corpus | `dist/corrections.txt`, phrase-anchored | `sttpack apply-corrections` |
| **2. Single-pack edit** | Context-sensitive errors that would break ordinary English if global | Per-match interactive confirmation | `sttpack fix-transcript` |
| **3. Abstract-only** | LLM phrasing, emphasis or invented names | Edit the paragraph, mark reviewed | `sttpack fix-abstract` |

Rules must be **phrase-anchored**. A rule `solely => Sölle` would corrupt every ordinary use of the adverb; `Dorothy Sares => Dorothee Sölle` is safe.

`apply-corrections` skips packs with zero matches, leaving their `updated_utc` untouched. `fix-transcript` matches **whole words by default** (`--substring` overrides) and prompts per match with the segment index and timestamp, because a substring match inside `imperishable` otherwise produces `imimperishable`.

After any transcript edit the affected summary goes stale automatically and is regenerated by a plain `summarise.exe -dir` run.

---

## 10. Versioning, Compression & R2 Sync

1. **Local** — packs stay plain uncompressed `<stem>_<model>.stt.json`, readable in any editor.
2. **R2** — the uploader gzips with Go's standard `compress/gzip` (matching `catalog.json.gz` in `crawlworker`) and uploads `<stem>.stt.json.gz`.
3. **Catalogue** — the MP3's `stt` metadata records the model name and the pack's `updated_utc` as `"v"`. No hashes in the catalogue. This drives browser cache invalidation when a pack is enriched.
4. **Sync check** — the uploader compares the local MD5 against the R2 object's `ETag`/metadata:
   - identical → skip;
   - different and local `updated_utc` newer → upload and update `"v"`;
   - different and local `updated_utc` not newer → stop and warn.

Because R2 stores gzipped bytes whose `ETag` is the MD5 of the *compressed* payload, the uploader should compare against an uncompressed-content MD5 carried as R2 object metadata.

---

## 11. Empirical Findings (111 lectures, ~168 h audio)

**Throughput.** `small.en-q5_1`, 6 threads: 2.83–3.52× realtime, mean ≈ 3.15. Mean token confidence 0.903–0.966.

**Model performance (6 threads, AVX2/FMA/F16C)**

| Model | Size | Speed | Role |
|---|---|---|---|
| `ggml-base.en.bin` | ~141 MB | ~12× | Smoke tests, previews |
| `ggml-small.en-q5_1.bin` | ~190 MB | **~3.1×** | **Production CPU default** |
| `ggml-medium.en.bin` | ~1.5 GB | ~1.6× | Spot checks, difficult recordings |

**LLM throughput on an i5-8400** — 3B Q4_K_M: **prefill ~75–78 tok/s**, **generation ~11.3–12.3 tok/s**. Prefill dominates cost. 7B is roughly 2× slower per call.

**Key lessons**

1. *The decoder mattered more than the model.* Replacing `go-mp3` with miniaudio eliminated distortion and false loops entirely.
2. *Loop density can exceed 1.0* from overlapping n-grams; cap at 1.0.
3. *Low confidence plus high density indicates a decoder lock-up in real speech.* `___146` at conf 0.860 with 42.8% density is recoverable with `-no-context`; off-mic chatter (`___64`) and sung music (`___93`) are not.
4. *Scripture accuracy has a hard limit.* On 1 Peter 1:5 every model tested — including `medium.en` — rendered *"imperishable"* as *"perishable"*, inverting the verse. Abstracts must not quote Scripture verbatim.
5. *The LLM will invent scripture from a title alone.* Given only "Why Were Tongues Given", the 3B produced a fluent paragraph citing "Acts 2:4 and 10:44-45" — neither of which appeared. Given real transcript text it cited only passages actually present. The grounding rules work on real input.
6. *A single sample carries roughly a 50% chance of the specific defects found.* Two runs over identical audio produced one faithful abstract and one that invented a theological position. Reviews should not assume a sample is representative.
7. *Summariser output is not deterministic.* Identical transcript, model, seed and chunking produced different abstracts across runs, because llama-server's KV cache reuse changes the prefill path. Plan for variance; a single abstract is one sample, not an artefact.
8. *Duplicates exist.* `audio_hash` identified exact duplicate recordings under different catalogue IDs. A hash pre-check in `discover` would avoid the wasted compute.
9. *Merged words in transcripts are a console artefact, not a defect.* PowerShell wraps long lines and drops the space at the wrap boundary when copying.
10. *Proper nouns invented from low-confidence regions are the hardest abstract defect to spot*, because they read as plausible and appear nowhere in the abstract's neighbours for comparison. Before trusting an unfamiliar name, check the segment's token confidence and the surrounding text. The garbled string may not be a name at all.

---

## 12. Known Limitations

- Word-count statistics inside `statistics` are computed from the segment list, not the prose `text`.
- `sttpack extract` re-renders from the pack; it cannot compare against the original MP3.
- The genre classifier is stable on fixed input (3/3 identical primaries) but has a ~25% error rate driven by world knowledge, not reasoning — Psalm 8 filed as New Testament, Gillian Welch filed as literature. A larger model or a title-and-content control run is required.
- The taxonomy has gaps: `04e`, `08h` and `10e` are absent, and there is no home for Christian thought about feminism (the classifier invented `04g` to reach for one).
- `fix-abstract` requires an external editor; Notepad is the zero-install default, with `--editor` for gVim or VS Code.
- `Literal rules` are anchored with Go's \b, which is ASCII-only. Before the wordGuard fix, a rule whose pattern ended in an accented letter or a punctuation mark compiled successfully and then never matched, with no warning. Rules are now anchored only where the adjacent character is an ASCII word byte.
