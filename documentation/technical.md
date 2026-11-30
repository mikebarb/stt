# L'Abri STT — Technical Reference

## 1. Purpose & System Scope

A fully local, zero-cloud speech-to-text and archive pipeline for long-form lecture recordings (typically 45–210 minute MP3s) targeting Windows PCs.

### Three-Phase Roadmap

| Phase | Deliverable | Status |
|---|---|---|
| **1. CPU Transcriber & Pack Tooling** | Standalone Go + CGo Windows binaries (`transcriber.exe`, `sttpack.exe`), archive pack format (`stt-pack/1`), batch runner, loop/music detector | **Complete & validated** |
| **2. GPU Transcriber** | Dedicated NVIDIA GPU transcription pipeline (Python / `faster-whisper`) emitting the identical `stt-pack/1` schema | Planned |
| **3. Local Summariser** | Local LLM tool (Go client) generating lecture abstracts from verified packs and writing results back atomically | Next |

---

## 2. Repository Layout

```text
stt/
├── cmd/
│   ├── transcriber/        # Main CLI (single-file & batch transcription, corrections, pack builder)
│   └── sttpack/            # Pack admin tool (info, verify, recheck, extract, set-summary)
├── internal/
│   ├── audio/              # Go UTF-16 file reader + C++ in-memory miniaudio decode bridge
│   ├── audiohash/          # Frame-level MD5 audio hash (ignores ID3 tags; matches publisher tools)
│   ├── format/             # Transcript formatters (txt, timestamp, srt, json, etc.) & audit sidecar
│   ├── pack/               # stt-pack/1 schema, atomic I/O, verification, loop/music span detector
│   └── whisper/            # CGo wrapper around whisper.cpp static libraries
├── third_party/
│   └── whisper.cpp/        # Git submodule pinned at commit 8bf716f9 (v1.9.6 / ggml 1.0.0)
├── scripts/
│   ├── run-batch.ps1       # Production PowerShell batch launcher
│   ├── dumpwav/            # Diagnostic: decode via audio.Load() and inspect peak/RMS/WAV
│   ├── mp3info/            # Diagnostic: inspect MP3 frame properties
│   ├── loops.py            # Independent Python cross-check for repetition loop detection
│   └── wer.py              # WER comparison script (jiwer)
├── testdata/golden/        # Upstream whisper-cli golden reference transcript
├── models/                 # Local GGML models (gitignored)
├── dist/                   # Built executables & corrections.txt (gitignored)
└── docs/                   # Technical and user documentation
```

---

## 3. Toolchain & Build

### Verified Build Environment (Windows 10 x64)

- **Go:** 1.26.3 (`windows/amd64`), `CGO_ENABLED=1`, `GO111MODULE=on`
- **C/C++ Compiler:** w64devkit x64 (`C:\Tools\w64devkit\bin`), GCC/G++ 16.2.0 (`x86_64-w64-mingw32`)
- **Build Tools:** CMake 4.4.4, Ninja 1.13.2
- **Go env:**

```powershell
go env -w CC="C:\Tools\w64devkit\bin\gcc.exe"
go env -w CXX="C:\Tools\w64devkit\bin\g++.exe"
go env -w GO111MODULE=on
```

### Building `whisper.cpp` Static Libraries

`whisper.cpp` is compiled once as static libraries (`libwhisper.a`, `ggml.a`, `ggml-base.a`, `ggml-cpu.a`, `libcommon.a`). No DLLs are produced.

Required CMake flags:

- `-DCMAKE_BUILD_TYPE=Release`
- `-DBUILD_SHARED_LIBS=OFF -DGGML_STATIC=ON`
- `-DWHISPER_BUILD_EXAMPLES=ON` *(required so `libcommon.a` is built for `read_audio_data`)*
- `-DWHISPER_BUILD_TESTS=OFF -DWHISPER_BUILD_SERVER=OFF`
- `-DGGML_AVX=ON -DGGML_AVX2=ON -DGGML_FMA=ON -DGGML_F16C=ON`
- `-DGGML_CPU_REPACK=OFF` *(required workaround for a GCC 16.2 const-correctness error in `repack.cpp`)*
- `-DGGML_NATIVE=OFF` for portable release builds (`ON` may be used for single-machine dev builds)

### Building Go Binaries

```powershell
go build -ldflags "-s -w" -o dist\transcriber.exe .\cmd\transcriber
go build -o dist\sttpack.exe .\cmd\sttpack
go test ./internal/... ./cmd/transcriber -v
```

**Why `-ldflags "-s -w"`:** strips DWARF/symbol tables, reduces binary size, and avoids antivirus false positives (Kaspersky flagged unstripped CGo output).

**Runtime dependencies:** `dist\transcriber.exe` imports only standard Windows system DLLs (`ADVAPI32.dll`, `KERNEL32.dll`, `msvcrt.dll`). No Python, no `ffmpeg`, and no MinGW runtime DLLs are required on target PCs.

> **Pre-distribution checklist:** Before shipping `transcriber.exe` to other PCs, ensure `whisper.cpp` was built with `-DGGML_NATIVE=OFF` (targeting AVX2/FMA/F16C baseline), test on a non-AVX-512 machine, and digitally sign the executable.

---

## 4. Audio Decode & Transcription Pipeline

### 4.1 Unicode-Safe In-Memory Audio Decoding (`internal/audio`)

MinGW C/C++ file-open calls (`fopen` / `std::ifstream`) interpret `const char*` using the Windows ANSI codepage rather than UTF-8, causing path-based decoding to fail on filenames containing non-ASCII characters (e.g. accented letters, curly quotes, mojibake).

To eliminate this permanently without renaming archive MP3s:

1. `audio.Load(path)` reads the raw file bytes in Go using `os.ReadFile` (native Windows UTF-16 `CreateFileW`).
2. `stt_audio.cpp` passes the byte buffer to `whisper.cpp`'s in-memory overload: `read_audio_data(const char * buffer, size_t buffer_size, pcmf32, pcmf32s, false)`.
3. `miniaudio` detects the format (MP3, WAV, FLAC, OGG) from the bytes and decodes + resamples cleanly to **16 kHz mono float32 PCM**.

### 4.2 Whisper Inference (`internal/whisper`)

- Sampling strategy: **Beam search** (`WHISPER_SAMPLING_BEAM_SEARCH`, `beam_size = 5`, `best_of = 5`).
- Token-level probabilities are retained for mean/min confidence calculation and low-confidence audit sidecars.
- Rolling decoder context is enabled by default and can be disabled per run via `-no-context` to break repetition loops.
- Deterministic output: identical audio, model and parameters produce byte-identical transcripts across runs and thread counts.

### 4.3 Corrections Engine (`cmd/transcriber`)

- Applies explicit rule replacements loaded from a rules file (e.g. `dist\corrections.txt`).
- Records rule file path, SHA-256 and every fired replacement in the pack, and writes a `.corrections.log` sidecar only when at least one rule fires.

### 4.4 Batch Execution, Resume & Interrupts

- **Discovery & resume:** scans the target directory and skips any MP3 whose expected outputs and pack are already complete (unless `-force` is set).
- **Atomic writes:** outputs and packs are written via temp-file rename so an interrupted run never leaves half-written files.
- **Graceful interrupt (`-on-interrupt finish`):** `Ctrl+C` finishes the active lecture, writes all artefacts, logs completion, and exits before starting the next file.
- **Diagnostics:** writes a timestamped batch log (`transcribe-YYYYMMDD-HHMMSS.log`) and appends per-lecture telemetry to a JSONL stats file.

---

## 5. Archive Pack Format (`stt-pack/1`)

Each transcribed lecture produces a self-contained archive record: `<stem>_<model-tag>.stt.json`.

### Key Top-Level Fields

| Section | Contents |
|---|---|
| `schema` | `"stt-pack/1"` |
| `created_utc` | Immutable RFC3339 UTC timestamp of initial transcription |
| `updated_utc` | 14-digit UTC `yyyymmddhhmmss` version stamp; automatically advanced on every `pack.Build` and `pack.WriteAtomic` |
| `tool` / `model` / `run` | Tool version, GGML model identity, thread count, sampling & context flags |
| `source` | Original MP3 filename, `audio_hash` (frame MD5 ignoring ID3), duration in seconds |
| `corrections` | Corrections file SHA-256 and list of applied substitutions |
| `statistics` | Word/char/segment/token counts, WPM, segments/min, mean/min token confidence, low-confidence count, `loop_density`, `repetition_seconds` |
| `audit` | Low-confidence tokens below threshold (default `0.2`) |
| `loop` | Repetition & music span analysis (see §6) |
| `transcript` | Exact prose `text`, `text_sha256`, timestamped `segments`, per-token probabilities |
| `summary` | Reserved slot for Phase 3 abstract metadata, populated via admin tooling |

### Integrity & Mutation Discipline

- **Single source of truth:** all derived text/subtitle formats can be regenerated byte-identically from the pack, verified by `sttpack verify`.
- **No hand-editing:** packs must only be mutated through administrator tools (`transcriber`, `sttpack`, future summariser) so `updated_utc`, `text_sha256` and statistics remain strictly consistent.

---

## 6. Repetition Loop & Music Span Detection (`internal/pack/loops.go`)

Whisper's rolling decoder context can lock into a repetition loop while reporting normal token confidence (`0.93+`). Confidence scores alone cannot detect loops.

### Algorithm

1. Normalise words (lowercase, strip surrounding punctuation and `♪`, preserve internal apostrophes).
2. **Global n-gram check:** count 10-grams across the transcript to compute `count`, `density` (capped at `1.0`), `first_seconds` and `last_seconds`.
3. **Sliding-window scan:** 200-word windows stepped by 100 words locate localised repetition even when overall transcript density stays below the global loop threshold. Adjacent flagged windows merge into `spans`, each tagged with `start`, `end`, `phrase`, `density` (≤ 1.0), `words_per_minute` and `trigger` (`music`, `laughter` or `unknown`).
4. **Two distinct signals:**
   - `loop.flagged == true`: whole transcript exceeded the loop threshold → batch runner prints a `WARNING` recommending `-no-context`.
   - `loop.flagged == false` with non-empty `loop.spans`: clean transcript containing localised repeated regions (typically songs, hymns or choral excerpts). Spans are persisted so the Phase 3 summariser can exclude lyrics / unrecoverable repetition before prompting an LLM.

---

## 7. Versioning, Compression & R2 Sync Contract

This contract bridges the local `stt` repo with the L'Abri publisher / R2 storage / Svelte browser stack:

1. **Local storage:** packs remain plain, uncompressed `<stem>_<model>.stt.json` locally for easy inspection and tool interoperability.
2. **R2 storage:** on upload, the uploader compresses the pack with Go's standard `compress/gzip` (matching `catalog.json.gz` in `crawlworker`) and uploads `<stem>.stt.json.gz`.
3. **Catalogue entry:** the MP3's R2 `stt` metadata records the model name and the pack's `updated_utc` version (e.g. `"v": "20261128015200"`), enabling client-side IndexedDB cache invalidation when a pack is enriched (such as adding an abstract) without changing the Whisper model. No file hashes are stored in the catalogue.
4. **Local-vs-server sync check (uploader):**
   - Uploader computes local MD5 of the pack and compares against R2 `HEAD` metadata (`updated_utc` + content MD5 / `ETag`).
   - Same hash → skip upload.
   - Different hash + `local updated_utc > server updated_utc` → upload and update catalogue `"v"`.
   - Different hash + `local updated_utc <= server updated_utc` → halt and warn (prevents an older local copy overwriting a newer server copy).

---

## 8. Empirical Findings from Real Lecture Corpus (32+ Lectures)

### Model Performance (6 CPU Threads, AVX2/FMA/F16C)

| Model | File Size | Typical Speed | Role |
|---|---|---|---|
| `ggml-base.en.bin` | ~141 MB | ~12× realtime | Fast smoke testing & quick previews |
| `ggml-small.en-q5_1.bin` | ~190 MB | **3.0–3.3× realtime** | **Production CPU default** |
| `ggml-medium.en.bin` | ~1.5 GB | ~1.6× realtime | Spot checks / difficult recordings |

### Key Real-World Lessons

1. **Audio decoder matters more than model size:** switching from `go-mp3` to `whisper.cpp`'s `miniaudio` path eliminated audio distortion and false repetition loops completely.
2. **Two classes of repetition loops:**
   - *Recoverable (short media clip followed by clean speech):* e.g. Danny Burbeck (`___0`) dropped from 19.4% density (294×) to 0.2% (3×) when re-run with `-no-context`, recovering 9 minutes of lecture.
   - *Unrecoverable (off-mic competing audience voices):* e.g. Dick Keyes (`___64`, 212 min) entered off-mic group chatter after 2:25. Re-running cannot make competing off-mic chatter legible; instead `loop.spans` isolates the 62-minute damaged tail so the summariser ignores it.
3. **Music span detection works with zero false positives:** across 32 verified lectures, Ben Keyes' *Gospel Music* (`___28`) isolated 4/4 song passages and Haydn's *Creation* (`___60`) isolated a 3-minute choral excerpt, both cleanly marked `flagged: false`.
4. **Scripture accuracy limit:** on Richard Bradford's 1 Peter 1:5, all tested CPU models (including `medium.en`) transcribed *"imperishable"* as *"perishable"* (meaning inversion). Verse-accurate scripture requires human verification, and summaries must not quote scripture verbatim as authoritative.
5. **Corpus duplicates:** `audio_hash` comparison revealed exact duplicate recordings under different catalogue IDs (`___50`/`___51` and `___59`/`___61`). Pre-checking `audio_hash` before large bulk runs avoids duplicate compute.
