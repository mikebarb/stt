# L'Abri STT — User & Operations Guide

## 1. Quick Start

Run all commands from the project root (`C:\Users\Barbara\docker\stt`).

**Required files**

- `dist\transcriber.exe` — transcription CLI
- `dist\sttpack.exe` — pack inspection and maintenance
- `dist\summarise.exe` — catalogue abstract generator
- `dist\corrections.txt` — domain spelling corrections
- `models\ggml-small.en-q5_1.bin` — default production model

**Download a model**

```powershell
.\third_party\whisper.cpp\models\download-ggml-model.cmd small.en-q5_1 C:\Users\Barbara\docker\stt\models
```

---

## 2. Running a Batch

```powershell
.\scripts\run-batch.ps1 -Dir "C:\Users\Barbara\labri_audio_files\stt\batch_run"
```

**Parameters**

| Parameter | Default | Purpose |
|---|---|---|
| `-Model` | `models\ggml-small.en-q5_1.bin` | GGML model |
| `-Dir` | `…\batch_run` | Folder of MP3s |
| `-Force` | Off | Re-transcribe files that already have complete output |
| `-NoContext` | Off | Disable rolling context — use for lectures with a repetition loop |

**Before an overnight run**

```powershell
powercfg /change standby-timeout-ac 0
powercfg /change hibernate-timeout-ac 0
```

Check the startup lines: correct model, thread count, expected `files=` and `skipped=` counts, and the number of correction rules loaded.

**Stopping and resuming**

- **Ctrl+C once** — the active lecture finishes, all artefacts are written, and the run exits before starting the next file.
- **Resume** — run the identical command again. Completed lectures are skipped.

**Where the log goes** 

The transcriber writes transcribe-<yyyymmdd-hhmmss>.log into the audio folder it was given, not into the working directory, and prints batch: log file <path> as the second line of every run. A batch run over batch_run leaves its log beside the MP3s; a run over redo_loops leaves it there.

---

## 3. Single-File Transcription

```powershell
.\dist\transcriber.exe -m models\ggml-small.en-q5_1.bin -audit 0.2 `
    -corrections dist\corrections.txt "C:\path\to\lecture.mp3"
```

Add `-no-context` to disable rolling context.

Add `-all` is opt-in and writes the derived formats (.txt, .markers.txt, .json, .srt, .vtt, .timestamp.txt, .audit.txt, .stats.json).

**Quick preview to console**

```powershell
.\dist\transcriber.exe -m models\ggml-base.en.bin -end 300 "C:\path\to\lecture.mp3"
```

---

## 4. Repetition Loop Warnings

The batch prints:

```text
WARNING: repetition loop detected (density 42.8%, 334x) - re-transcribe with -no-context
  loop span 983s - 1636s (64 wpm, trigger unknown)
```

The repetitions can be extracted using a powershell script.

```powershell
$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"

Get-ChildItem $dir -Filter "*.stt.json" -File | ForEach-Object {
    $p = [IO.File]::ReadAllText($_.FullName) | ConvertFrom-Json
    if (-not $p.loop -or -not $p.loop.spans -or $p.loop.spans.Count -eq 0) { return }

    "=== $($p.source.file)"
    "    density=$($p.loop.density)  flagged=$($p.loop.flagged)  repetition_sec=$($p.statistics.repetition_seconds)"
    foreach ($s in $p.loop.spans) {
        "    {0,8:N1}s - {1,8:N1}s  ({2,6:N0}s)  {3,4} wpm  density={4}  trigger={5}" -f `
            $s.start, $s.end, ($s.end - $s.start), $s.words_per_minute, $s.density, $s.trigger
    }
}
```

```Sample Output
=== 1 Peter part 5_ 1 Peter 4 - Richard Bradford___6.mp3
    density=0.012  flagged=False  repetition_sec=137.36
       102.0s -    239.4s  (   137s)  87.362 wpm  density=0.55  trigger=music
=== A Christian Approach to Art - John Hodges___31.mp3
    density=0.839  flagged=True  repetition_sec=1324
       461.7s -  1,785.7s  ( 1,324s)  9.063 wpm  density=1  trigger=unknown
```
**Insights**

A music span is a region the summariser should skip, not a transcript the operator should redo. If music spans raised the warning, ___28 (Ben Keyes, Gospel Music) would have produced four spurious rerun warnings in the earlier corpus for four confirmed genuine songs.

Understanding "1 Peter part 5" arithmetic — density 0.012 and a span of density 0.55

That combination looks contradictory and is the interesting part.
Span: 137 s, 87 wpm → roughly 200 words, and its own density is 0.55.
Overall: loop.density = 0.012 over ~9,000 words → about 110 repeated words.
So the overall figure is roughly the repeated-word count divided by total words, while the per-span figure is local to the span. The lecture is being flagged on the overall number, not the span's.
That is the designed behaviour from the earlier work: density is capped at 1.0, computed per-window then aggregated, and only spans with trigger=unknown at low speaking rate indicate decoder lock. A high local density on a 137-second music track within a 62-minute lecture is background music — real content, not a failure.

What the field repetition_sec=137.36 tells you

It equals the span length exactly. So repetition_seconds is the sum of span durations including music spans — which is why the field was renamed from looped_seconds in the earlier session. Populated != flagged, and this pack is the cleanest demonstration of that.

Note on using logs and packs

The log warning covers only decoder-lock candidates. Music spans exist in the pack, are excluded from abstracts, and are deliberately silent in the log. Triage therefore cannot be done from the log alone — it needs the pack.


**What to do**

1. Listen to 15 seconds in the middle of each span.
2. **Main speaker speaking clearly** → the decoder lost real content. Re-run that lecture with `-no-context`; it usually recovers the material.
3. **Off-mic group chatter or background noise** → not recoverable. Leave it. The damaged span is recorded in the pack and is excluded from the abstract automatically.
4. **Music or singing** → the repetition is genuine content. Do not re-run; the span is excluded from the abstract.

The loop detector distinguishes these: `trigger: music` and `trigger: laughter` are tagged automatically, and **low mean confidence** (below 0.90) alongside high density indicates a recoverable decoder failure.

**Re-running a flagged lecture**

```powershell
.\scripts\run-batch.ps1 -Dir "C:\path\to\isolated_folder" -NoContext -Force
```

Copy the affected MP3 into an isolated folder first, run the batch there, compare the loop density before and after, and only then copy the new pack and sidecars back. The pack's `text_sha256` changes, so its abstract is automatically marked stale and is regenerated by a plain `summarise.exe -dir` run.

---

## 5. Working with Packs

Never edit a `.stt.json` file by hand. Always use `sttpack.exe` so `updated_utc`, checksums and statistics stay consistent.

**Inspect**

```powershell
.\dist\sttpack.exe info "C:\path\to\lecture_small.en-q5_1.stt.json"
```

**Verify integrity**

```powershell
$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"
Get-ChildItem $dir -Filter "*.stt.json" -File | ForEach-Object {
    $r = & ".\dist\sttpack.exe" verify $_.FullName 2>&1
    if ($r -match "internally consistent") { "OK $($_.Name)" } else { "FAIL $($_.Name)`n$r" }
}
```

**Recompute loop analysis**

```powershell
Get-ChildItem $dir -Filter "*.stt.json" -File | ForEach-Object {
    & ".\dist\sttpack.exe" recheck $_.FullName
}
```

**Check for duplicate audio**

```powershell
Get-ChildItem $dir -Filter "*.stt.json" -File | ForEach-Object {
    $j = Get-Content $_.FullName -Raw | ConvertFrom-Json
    [pscustomobject]@{ Hash = $j.source.audio_hash; File = $j.source.file }
} | Group-Object Hash | Where-Object { $_.Count -gt 1 } | ForEach-Object {
    "DUPLICATE ($($_.Count)x) $($_.Name):"
    $_.Group | ForEach-Object { "  $($_.File)" }
}
```

---

## 6. Generating Catalogue Abstracts

### Start the local LLM

```powershell
.\scripts\start-llm.ps1
```

Leave that window running. It must be started **before** summarising and **not** while the transcriber is running — both want all six cores.

### Generate for one lecture

```powershell
.\scripts\summarise-one.ps1 `
    -Pack "C:\path\to\lecture_small.en-q5_1.stt.json" `
    -Review "out\abstracts-review.md" -Force
```

### Generate for a whole folder

```powershell
.\dist\summarise.exe -dir $dir `
    -model "qwen2.5-3b-instruct" `
    -review-out "out\corpus.md"
```

Packs that already hold a fresh abstract are **skipped automatically**. A summary is fresh when its `source_text_sha256` matches the pack's current transcript hash.

| Flag | Effect |
|---|---|
| `-force` | Regenerate every abstract regardless |
| `-upgrade` | Regenerate only packs whose prompt version differs from the current one — the right flag for a prompt migration, and it resumes cleanly |
| `-chunk-words N` | Words per map chunk (default 3500) |
| `-model NAME` | Model name sent to the server and recorded in the pack |
| `-endpoint URL` | LLM base URL (default `http://127.0.0.1:18432`) |
| `-allow-remote` | Permit a non-loopback endpoint. Without it, sending lecture text over the network is refused |
| `-review-out FILE` | Append each abstract to a Markdown review sheet |

### Editing an abstract

```powershell
.\dist\sttpack.exe fix-abstract "C:\path\to\lecture_small.en-q5_1.stt.json"
```

Opens the abstract in Notepad, pre-wrapped for readability. Edit, save, close. The pack is updated atomically, `reviewed` is set to `true`, and `updated_utc` advances. Delete all the text and close to cancel without changes.

For a different editor:

```powershell
.\dist\sttpack.exe fix-abstract $pack --editor code
.\dist\sttpack.exe fix-abstract $pack --editor "C:\Program Files (x86)\vim\vim81\gvim.exe"
```

`--wait`/`-f` are supplied automatically for VS Code and gVim.

### Reviewing the output

```powershell
Get-Content -Encoding UTF8 out\corpus.md
```

The sheet gives the title, model, prompt version, word count, chunk count and call count for each abstract, followed by the paragraph.

---

Marking an abstract reviewed. sttpack mark-reviewed <pack> records your sign-off without changing the text. Use it when an abstract is already correct — after a transcript correction has regenerated it, or after you have verified one you did not edit. It re-syncs source_text_sha256 to the current transcript, so the pack reads as fresh and summarise.exe will skip it thereafter. fix-abstract sets the same flag, but only when you actually change the text.

Read before you mark. mark-reviewed is an assertion of human verification, and the guard will honour it on every subsequent run. Marking a pack reviewed without reading its abstract protects a defect from being found rather than protecting it from being overwritten. Read out\unreviewed.txt first, then mark.
---

## 7. Correcting Transcripts

**Tier 1 — global rules.** Edit `dist\corrections.txt`:

```text
5th Jubilee => Fisk Jubilee
Arendelle in Scotland => Arundel in England
```

One rule per line, `wrong => right`. Literal rules match whole words and adapt to the source's capitalisation. Regex rules take the form `regex: PATTERN => replacement` with `$1` group expansion.

**Only add a literal rule for a string that is never correct.** `lessons => lessens` would break every legitimate use.

Apply the rules to existing packs:

```powershell
$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"
Get-ChildItem $dir -Filter "*.stt.json" -File | ForEach-Object {
    & ".\dist\sttpack.exe" apply-corrections $_.FullName --rules dist\corrections.txt
}
```

Packs with no matches are left untouched. Packs that change get a new `updated_utc` and their abstract is marked stale.

**Tier 2 — a single pack.**

```powershell
.\dist\sttpack.exe fix-transcript $pack --find "perishable" --replace "imperishable"
```

Each match is shown with its segment index and timestamp, and you choose `[y]es / [n]o / [a]ll / [q]uit`. Whole-word matching is the default; `--substring` allows matching inside a word.

**Tier 3 — abstract only.** Use `fix-abstract`.

**After any transcript change**, refresh the affected abstracts:

```powershell
.\dist\summarise.exe -dir $dir -model "qwen2.5-3b-instruct" -review-out "out\refreshed.md"
```

Only stale packs are regenerated.

---

## 8. Expected Runtimes
Based on Desktop Windows PC configured with a Intel i5-8400 CPU @ 2.8GHz and 16GB RAM without any graphic card enhancements.

**Transcription** (`small.en-q5_1`, 6 threads, ~3.1× realtime)

| Audio | Wall time |
|---|---|
| 45 min | ~15 min |
| 80 min | ~26 min |
| 3.5 h | ~68 min |

**Summarisation** (3B on an i5-8400, ~63 s per LLM call)

| Lecture | Calls | Time |
|---|---|---|
| 5,000 words | 3 | ~3 min |
| 12,000 words | 5 | ~6 min |
| 24,000 words | 9 | ~10 min |
| 41,000 words | 14 | ~15 min |

The full 111-lecture corpus is about 5–6 hours.

---

## 9. Troubleshooting

| Symptom | Cause and action |
|---|---|
| `transcriber.exe` blocked, "Access is denied" | Antivirus heuristic on a new unsigned binary. Always build with `-ldflags "-s -w"` and add an exclusion for `C:\Users\Barbara\docker\stt\dist\` |
| Summariser fails with `read tcp … wsarecv: An established connection was aborted` after ~30 s | Endpoint-security software resetting idle loopback HTTP connections. Confirm the server is on **port 18432**, not 8080 (`.\scripts\start-llm.ps1`) |
| `could not find default credentials` from rclone | The remote has no token. `rclone config reconnect drive:` and answer `y` to both the "use existing token" and "keep the token" prompts |
| VS Code underlines `C.xxx` in Go files though `go build` succeeds | Stale `gopls` CGo cache. **Ctrl+Shift+P → Developer: Reload Window** |
| Batch finishes instantly with `files=0 skipped=N` | Everything already has complete output. Use `-Force` or a different `-Dir` |
| Non-ASCII MP3 filenames | Supported natively. Do not rename archive MP3s — R2 keys depend on the exact filenames |
| Abstract contains a wrong person or title | Run the name audit below, correct the transcript, then refresh the abstract |
| Words appear joined together (`theJubilee`) when reading in the terminal | A console line-wrap artefact when copying. Check the file itself — it is fine |
| SÃ¶lle or S├╢lle in terminal output is a codepage artefact, not corruption. | PowerShell 5.1 decodes UTF-8 files without a BOM as ANSI, and the OEM codepage renders the same bytes differently again. Read packs with Get-Content -Encoding UTF8 or [IO.File]::ReadAllText. Confirm the stored bytes before concluding a file is damaged. |

### Audit abstracts for invented names

```
powershell
.\dist\sttpack.exe ungrounded --dir $dir --csv out\ungrounded.csv
```

Lists capitalised names that appear in an abstract but not in that lecture's transcript. Expect a few benign hits (inflections such as Tahitian for Tahiti); read each flagged term in its transcript context, because a single occurrence of a plausible compound is where a substituted word hides.

Speaker names and title fragments appear here by design. What matters is names that appear **nowhere** in the transcript — those are either model inventions or ASR garbles, and both are fixable.

---

## Appendix A — Scripts & Operational Toolbox

All commands assume the project root (`C:\Users\Barbara\docker\stt`) and `$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"`.

### A.1 Repository Scripts (`scripts\`)

| Script / Tool | Purpose | When to Use |
|---|---|---|
| `scripts\run-batch.ps1` | Production batch launcher for `transcriber.exe` (`-all`, `-audit 0.2`, `-corrections`, `-on-interrupt finish`). Accepts `-Model`, `-Dir`, `-Force`, `-NoContext`, `-All`; default is pack-only. | Every standard or overnight transcription batch, and isolated `-NoContext` loop re-runs. |
| `scripts\start-llm.ps1` | Starts local `llama-server.exe` on loopback port `18432` with `--parallel 1 --ctx-size 8192 --threads 5 --seed 42`. Accepts `-Model` (default 3B). | Before running `summarise.exe`, `classify.ps1`, or `extract-keywords.ps1`. Stop it before running `transcriber.exe`. |
| `scripts\summarise-one.ps1` | Safe single-pack wrapper for `summarise.exe` (prevents PowerShell quoting/backtick mistakes). Accepts `-Pack`, `-Model`, `-Review`, `-ChunkWords`, `-Force`. | Testing a single lecture, spot re-runs, or prompt verification. |
| `scripts\classify.ps1` | Runs local LLM genre classification against `data\genres.txt`. Resumable; supports `-Mode abstract\|title\|both`, `-Model`, `-Out`, `-Force`. | Experimental / future genre classification passes once taxonomy strategy is settled. |
| `scripts\extract-keywords.ps1` | Extracts `topics`, `people`, `works`, and `scripture` JSONL from stored abstracts. Resumable. | Building or evaluating a search-filter keyword vocabulary from completed abstracts. |
| `scripts\list-drive.ps1` | Lists filenames, sizes, and IDs from a Google Drive folder via `rclone` without downloading MP3 bytes. | Auditing external Drive folders (requires configured `rclone` remote). |
| `scripts\dumpwav\main.go` | Decodes an audio file through `internal\audio` to a WAV file and prints duration, peak, and RMS dBFS. | Diagnosing suspected corrupted audio or decode problems. |
| `scripts\mp3info\main.go` | Inspects raw MP3 frame headers (sample rate, channels, bitrate). | Checking unusual source MP3 encodings. |
| `scripts\wer.py` | Computes Word Error Rate (`jiwer`) between two timestamped transcripts. | Comparing Whisper models or verifying pipeline changes against a golden reference. |
| `scripts\loops.py` | Independent Python cross-check of the Go repetition loop detector. | Verifying changes to `internal\pack\loops.go`. |

---

### A.2 Corpus Health & Pack Audits

#### 1. Verify internal consistency of all packs
**When to use:** After any batch transcription, retro-correction pass, `recheck`, or manual edit.

```powershell
$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"
Get-ChildItem $dir -Filter "*.stt.json" -File | ForEach-Object {
    $j = [IO.File]::ReadAllText($_.FullName) | ConvertFrom-Json
    [pscustomobject]@{ File = $_.Name; Hash = $j.source.audio_hash }
} | Group-Object Hash | Where-Object { $_.Count -gt 1 } | ForEach-Object {
    "DUPLICATE ($($_.Count)x) $($_.Name):"
    $_.Group | ForEach-Object { "  $($_.File)" }
}
```

#### 2. Check summary coverage & prompt versions across a folder
**When to use:** Before and after an overnight summarisation or `-upgrade` run.

```powershell
$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"
Get-ChildItem $dir -Filter "*.stt.json" | ForEach-Object {
    $s = (Get-Content $_.FullName -Raw | ConvertFrom-Json).summary
    if ($s.abstract) { $s.prompt_version } else { "(no summary)" }
} | Group-Object | Select-Object Count, Name | Format-Table -AutoSize
```

#### 3. Find packs with stale summaries
**When to use:** After running `apply-corrections`, `fix-transcript`, or promoting re-transcribed packs — shows exactly which lectures `summarise.exe -dir` will regenerate next.

```powershell
$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"
Get-ChildItem $dir -Filter "*.stt.json" | ForEach-Object {
    $j = Get-Content $_.FullName -Raw | ConvertFrom-Json
    if ($j.summary -and $j.summary.source_text_sha256 -ne $j.transcript.text_sha256) {
        $_.Name
    }
}
```

#### 4. Find all loop-flagged packs (with span details)
**When to use:** After completing a transcription batch to decide which lectures need a `-NoContext` re-run. (Ignore verified music/off-mic-chatter files; prioritise low confidence `< 0.90` + high density.)

```powershell
$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"
Get-ChildItem $dir -Filter "*.stt.json" | ForEach-Object {
    $j = Get-Content $_.FullName -Raw | ConvertFrom-Json
    if ($j.loop -and $j.loop.flagged) {
        [pscustomobject]@{
            File      = $_.Name
            Density   = $j.loop.density
            Count     = $j.loop.count
            Conf      = $j.statistics.mean_token_confidence
            RepSec    = $j.statistics.repetition_seconds
            Spans     = @($j.loop.spans).Count
        }
    }
} | Sort-Object Density -Descending | Format-Table -AutoSize
```

#### 5. Detect duplicate audio files (exact hash & near-identical duration)
**When to use:** Before or after a large batch to spot duplicate catalogue recordings under different IDs.

```
powershell

$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"

$table = Get-ChildItem -LiteralPath $dir -Filter "*.stt.json" -File | ForEach-Object {
    $j = [IO.File]::ReadAllText($_.FullName) | ConvertFrom-Json
    [pscustomobject]@{
        ID        = if ($_.Name -match '___(\d+)') { $Matches[1] } else { '' }
        PackFile  = $_.Name
        AudioHash = $j.source.audio_hash
    }
}

$table | Sort-Object { if ($_.ID) { [int]$_.ID } else { 99999 } } | Format-Table -AutoSize
$table | Export-Csv (Join-Path $dir "audio-hashes.csv") -NoTypeInformation -Encoding UTF8

"--- duplicate audio ---"
$dups = @($table | Group-Object AudioHash | Where-Object { $_.Count -gt 1 })
foreach ($g in $dups) {
    "DUPLICATE ($($g.Count)x) $($g.Name)"
    $g.Group | ForEach-Object { "  $($_.PackFile)" }
}
"duplicate groups: $($dups.Count)"

```

---

### A.3 Abstract Quality & Transcript Search Tools

#### 1. Abstract word-count distribution & outliers
**When to use:** After a batch summarisation to spot unusually short (`< 100`) or long (`> 200`) abstracts for review.

```powershell
$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"
Get-ChildItem $dir -Filter "*.stt.json" | ForEach-Object {
    $s = (Get-Content $_.FullName -Raw | ConvertFrom-Json).summary
    if ($s.abstract) {
        [pscustomobject]@{ Words = ($s.abstract -split '\s+').Count; Ver = $s.prompt_version; File = $_.Name }
    }
} | Where-Object { $_.Words -lt 100 -or $_.Words -gt 200 } | Sort-Object Words | Format-Table -AutoSize
```

#### 2. Audit abstracts for proper nouns absent from their transcripts
**When to use:** After a batch summarisation to catch LLM-invented names/titles or garbled names. (Speaker names and title fragments appear normally; look for unexpected third-party names or titles.)

```
powershell
.\dist\sttpack.exe ungrounded --dir $dir --csv out\ungrounded.csv
```
Lists capitalised names that appear in an abstract but not in that lecture's transcript. Expect a few benign hits (inflections such as Tahitian for Tahiti); read each flagged term in its transcript context, because a single occurrence of a plausible compound is where a substituted word hides.

#### 3. Search inside a pack's transcript by segment (safe — never floods the console)
**When to use:** Checking whether a questionable name, title, or theological claim in an abstract actually came from the transcript. (Never run `Select-String` directly on `transcript.text`, which is one giant line.)

```powershell
function Find-InPack {
    param([string]$PackPath, [string]$Pattern, [int]$Max = 10)
    $j = [IO.File]::ReadAllText($PackPath) | ConvertFrom-Json
    $hits = @($j.transcript.segments | Where-Object { $_.text -match $Pattern })
    "--- $Pattern : $($hits.Count) segment(s), first $([Math]::Min($Max,$hits.Count)) ---"
    $hits | Select-Object -First $Max | ForEach-Object { "  {0,7:N1}s  {1}" -f $_.start, $_.text }
}

# Example:
# Find-InPack "$dir\A Brief History of Gospel Music - Ben Keyes___28_small.en-q5_1.stt.json" "tindley|dorsey|jubilee"
```

---

### A.4 Safe Loop Re-Transcription & Promotion Workflow

**When to use:** When one or more lectures show a recoverable repetition loop (`loop.flagged = true`, low confidence, clear speaker audio). Keeps the main batch folder untouched until improvement is verified.

```powershell
$dir  = "C:\Users\Barbara\labri_audio_files\stt\batch_run"
$work = "C:\Users\Barbara\labri_audio_files\stt\redo_loops"

# 1. Isolate only the MP3s you want to re-run
New-Item -ItemType Directory -Force $work | Out-Null
Remove-Item "$work\*" -Force -ErrorAction SilentlyContinue
Copy-Item "$dir\<lecture>.mp3" $work

# 2. Re-transcribe with -NoContext (ensure llama-server is stopped first)
.\scripts\run-batch.ps1 -Dir $work -NoContext -Force

# 3. Compare old vs new loop density and confidence before promoting
Get-ChildItem $work -Filter "*.stt.json" | ForEach-Object {
    $new = Get-Content $_.FullName -Raw | ConvertFrom-Json
    $old = Get-Content (Join-Path $dir $_.Name) -Raw | ConvertFrom-Json
    [pscustomobject]@{
        File       = $old.source.file
        OldDensity = if ($old.loop) { $old.loop.density } else { 0 }
        NewDensity = if ($new.loop) { $new.loop.density } else { 0 }
        OldConf    = $old.statistics.mean_token_confidence
        NewConf    = $new.statistics.mean_token_confidence
    }
} | Format-Table -AutoSize

# 4. Promote improved files (copies new pack + all sidecars into $dir; backs up old pack as .bak)
#    Then restart .\scripts\start-llm.ps1 and run:
#    .\dist\summarise.exe -dir $dir -model "qwen2.5-3b-instruct" -review-out "out\redo-summaries.md"
```

---

### A.5 Catalogue Export & Environment Utilities

#### 1. Export MP3 inventory + pack hashes to CSV for Excel
**When to use:** Reconciling local files with external catalogue spreadsheets. Writes UTF-8 with BOM so Excel handles accented characters cleanly.

```powershell
$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"
$out = "C:\Users\Barbara\docker\stt\mp3names.csv"

$byMp3 = @{}
Get-ChildItem -LiteralPath $dir -Filter "*.stt.json" -File | ForEach-Object {
    $j = Get-Content $_.FullName -Raw | ConvertFrom-Json
    %%MI17%%j.source.file] = [pscustomobject]@{ Pack = $_.Name; Hash = $j.source.audio_hash }
}

Get-ChildItem -LiteralPath $dir -Filter *.mp3 -File |
    Select-Object @{n='FileName';  e={$_.Name}},
                  @{n='ID';        e={ if (%%MI18%%') { $Matches[1] } else { '' } }},
                  @{n='PackFile';  e={ %%MI19%%_.Name].Pack }},
                  @{n='AudioHash'; e={ %%MI20%%_.Name].Hash }},
                  @{n='SizeMB';    e={ [math]::Round($_.Length/1MB, 1) }} |
    Sort-Object FileName |
    Export-Csv -LiteralPath $out -NoTypeInformation -Encoding UTF8
```

#### 2. Resumable GGUF model download (with BITS finalisation)
**When to use:** Downloading multi-GB LLM models into `C:\models\`. Remember `Complete-BitsTransfer` is required after `JobState` reaches `Transferred` so BITS writes the final file to disk.

```powershell
$url  = "https://huggingface.co/bartowski/Qwen2.5-3B-Instruct-GGUF/resolve/main/Qwen2.5-3B-Instruct-Q4_K_M.gguf?download=true"
$dest = "C:\models\Qwen2.5-3B-Instruct-Q4_K_M.gguf"
Start-BitsTransfer -Source $url -Destination $dest -DisplayName "GGUF Download" -Asynchronous

# Watch and finalise automatically:
while (($j = Get-BitsTransfer -Name "GGUF Download").JobState -in 'Connecting','Transferring') {
    $pct = if ($j.BytesTotal) { [math]::Round(100 * $j.BytesTransferred / $j.BytesTotal, 1) } else { 0 }
    Write-Host ("{0:HH:mm:ss}  {1}% ({2:N0}/{3:N0} MB)" -f (Get-Date), $pct, ($j.BytesTransferred/1MB), ($j.BytesTotal/1MB))
    Start-Sleep -Seconds 15
}
if ($j.JobState -eq 'Transferred') { $j | Complete-BitsTransfer }
```

#### 3. Quick LLM server health check
**When to use:** Pre-flight before starting an overnight `summarise.exe` batch. Expect `status: ok`.

```powershell
Invoke-RestMethod "http://127.0.0.1:18432/health"
```
## Appendix B — Abstract Review

All commands assume the project root (`C:\Users\Barbara\docker\stt`) and `$dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run"`.

### B.1 Principle

The reviewer's job is to remove what the source does not support. The reviewer never supplies a replacement fact. If the correct form of a name cannot be established from the transcript itself, the name is removed and the item is marked for a subject-matter reviewer.

### B.2 Steps

Step 1 — run the mechanical audit. Every ungrounded capitalised term is a candidate. No knowledge required to identify them.

Step 2 — for each candidate, look at the transcript context. The tool prints the surrounding segments. If the name is absent from the transcript entirely, remove it. If it appears but garbled, the transcript itself needs attention.

Step 3 — check the traceable claims. Every person, place, work, date and scripture reference in the abstract must be locatable in the transcript. Absence means removal.

Step 4 — check attribution. When a lecture quotes or reviews another person's work, the abstract must attribute claims to the holder. Two voices merged into one is the defect v9 targeted; one or two cases will remain.

Step 5 — verify the length. 100–200 words. Under 100 is truncated; over 200 is a search-card problem, not a content problem.

What is not required: knowing who Heinrich Schütz was, whether Dürer's Apocalypse is woodcuts or etchings, or whether a composer really transcended religious belief. Those are subject-matter questions. The reviewer's job ends at "this is not supported by the recording".