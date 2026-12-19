param(
    [string]$Model  = 'models\ggml-small.en-q5_1.bin',
    [string]$Dir    = 'C:\Users\Barbara\labri_audio_files\stt\batch_run',
    [switch]$Force,
    [switch]$NoContext,
    [switch]$All
)

if ([string]::IsNullOrWhiteSpace($Dir)) { throw "-Dir is empty; refusing to run" }
if (-not (Test-Path -LiteralPath $Dir)) { throw "-Dir not found: $Dir" }
if (-not (Test-Path -LiteralPath $Model)) { throw "model not found: $Model" }
if (-not (Get-ChildItem -LiteralPath $Dir -Filter *.mp3 -ErrorAction SilentlyContinue)) {
    throw "no .mp3 files in $Dir"
}

$sttArgs = @('-m', $Model, '-dir', $Dir, '-audit', '0.2',
             '-corrections', 'dist\corrections.txt', '-on-interrupt', 'finish')
if ($All)       { $sttArgs += '-all' }
if ($Force) { $sttArgs += '-force' }
if ($NoContext) { $sttArgs += '-no-context' }

$started = Get-Date
& "dist\transcriber.exe" @sttArgs
$code = $LASTEXITCODE

& "dist\sttpack.exe" index --dir $Dir

"--- exit $code after $([int]((Get-Date) - $started).TotalMinutes) min"
Get-ChildItem -LiteralPath $Dir -Filter 'transcribe-*.log' -ErrorAction SilentlyContinue |
    Where-Object { $_.LastWriteTime -ge $started } |
    Select-Object Name, Length
