# Transcribes audio with whisper.cpp (CPU) and writes packs beside the audio.
# Pass exactly one of -File (a single MP3/WAV) or -Dir (every audio file in a folder).
# Resumable: batch mode skips files that already have a pack.
param(
    [string]$Model = '',
    [string]$Dir   = '',
    [string]$File  = '',
    [switch]$Force,
    [switch]$NoContext,
    [switch]$All
)
$ErrorActionPreference = 'Stop'

$root           = $PSScriptRoot
$transcriberExe = Join-Path $root 'transcriber.exe'
$sttpackExe     = Join-Path $root 'sttpack.exe'
$corrFile       = Join-Path $root 'corrections.txt'
if (-not $Model) { $Model = Join-Path $root 'models\ggml-small.en-q5_1.bin' }

if ([bool]$Dir -eq [bool]$File) { throw 'pass exactly one of -Dir or -File' }
if (-not (Test-Path -LiteralPath $Model))          { throw "model not found: $Model" }
if (-not (Test-Path -LiteralPath $transcriberExe)) { throw "binary not found: $transcriberExe" }

$common = @('-m', $Model, '-audit', '0.2', '-on-interrupt', 'finish')
if (Test-Path -LiteralPath $corrFile) { $common += @('-corrections', $corrFile) }
if ($All)       { $common += '-all' }
if ($NoContext) { $common += '-no-context' }

if ($File) {
    if (-not (Test-Path -LiteralPath $File -PathType Leaf)) { throw "file not found: $File" }

    $sttArgs = @($common)
    if (-not $All) { $sttArgs += @('-pack', 'auto') }
    $sttArgs += $File

    $started = Get-Date
    & $transcriberExe @sttArgs
    $code = $LASTEXITCODE

    $folder = Split-Path -Parent (Resolve-Path -LiteralPath $File).Path
    if (Get-ChildItem -LiteralPath $folder -Filter '*.stt.json' -File -ErrorAction SilentlyContinue) {
        & $sttpackExe index --dir $folder
    }

    "--- exit $code after $([int]((Get-Date) - $started).TotalMinutes) min"
    exit $code
}

# --- folder mode ---
if ([string]::IsNullOrWhiteSpace($Dir)) { throw '-Dir is empty; refusing to run' }
if (-not (Test-Path -LiteralPath $Dir -PathType Container)) { throw "-Dir not found: $Dir" }
if (-not (Get-ChildItem -LiteralPath $Dir -Filter '*.mp3' -File -ErrorAction SilentlyContinue)) {
    throw "no .mp3 files in $Dir"
}

$sttArgs = $common + @('-dir', $Dir)
if ($Force) { $sttArgs += '-force' }

$started = Get-Date
& $transcriberExe @sttArgs
$code = $LASTEXITCODE

& $sttpackExe index --dir $Dir

"--- exit $code after $([int]((Get-Date) - $started).TotalMinutes) min"
$outDir = Join-Path $Dir 'out'
Get-ChildItem -LiteralPath $outDir -Filter 'transcribe-*.log' -File -ErrorAction SilentlyContinue |
    Where-Object { $_.LastWriteTime -ge $started } |
    Select-Object Name, Length
exit $code
