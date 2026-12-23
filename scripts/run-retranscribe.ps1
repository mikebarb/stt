# Retranscribes candidate MP3s placed in batch_rerun with context lookahead OFF
# (-no-context). Writes candidate packs beside their MP3s and rebuilds the
# folder's out\transcripts.index.jsonl.
#
# MP3s are staged into batch_rerun manually (hard-linked from master, or copied).
# Resumable: files that already have a candidate pack are skipped unless -Force.
param(
    [string]$Dir   = 'batch_rerun',
    [string]$Model = '',
    [switch]$Force,
    [switch]$All
)
$ErrorActionPreference = 'Stop'

$root           = $PSScriptRoot
$transcriberExe = Join-Path $root 'transcriber.exe'
$sttpackExe     = Join-Path $root 'sttpack.exe'
$corrFile       = Join-Path $root 'corrections.txt'
if (-not $Model) { $Model = Join-Path $root 'models\ggml-small.en-q5_1.bin' }

if ([string]::IsNullOrWhiteSpace($Dir)) { throw '-Dir is empty; refusing to run' }
if (-not (Test-Path -LiteralPath $Dir -PathType Container)) { throw "-Dir not found: $Dir" }
if (-not (Test-Path -LiteralPath $Model))          { throw "model not found: $Model" }
if (-not (Test-Path -LiteralPath $transcriberExe)) { throw "binary not found: $transcriberExe" }

$mp3s = @(Get-ChildItem -LiteralPath $Dir -Filter '*.mp3' -File -ErrorAction SilentlyContinue)
if ($mp3s.Count -eq 0) {
    throw "no .mp3 files in $Dir (link or copy candidate MP3s into $Dir first)"
}

$sttArgs = @('-m', $Model, '-dir', $Dir, '-no-context', '-audit', '0.2', '-on-interrupt', 'finish')
if (Test-Path -LiteralPath $corrFile) { $sttArgs += @('-corrections', $corrFile) }
if ($All)   { $sttArgs += '-all' }
if ($Force) { $sttArgs += '-force' }

$started = Get-Date
& $transcriberExe @sttArgs
$code = $LASTEXITCODE

if (Get-ChildItem -LiteralPath $Dir -Filter '*.stt.json' -File -ErrorAction SilentlyContinue) {
    & $sttpackExe index --dir $Dir
}

"--- exit $code after $([int]((Get-Date) - $started).TotalMinutes) min"
$outDir = Join-Path $Dir 'out'
Get-ChildItem -LiteralPath $outDir -Filter 'transcribe-*.log' -File -ErrorAction SilentlyContinue |
    Where-Object { $_.LastWriteTime -ge $started } |
    Select-Object Name, Length
exit $code
