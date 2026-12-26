# Runs summarisation with safe argument passing, so flags cannot be mistyped.
# Pass exactly one of -Pack (a single pack) or -Dir (every pack in a folder).
# Resumable: packs with a current abstract are skipped; stale ones are regenerated.
param(
    [string]$Pack  = '',
    [string]$Dir   = '',
    [string]$Model = 'qwen2.5-3b-instruct',
    [string]$Review = '',
    [int]$ChunkWords = 0,
    [switch]$Force,
    [switch]$Upgrade,
    [switch]$RegenerateReviewed
)
$ErrorActionPreference = 'Stop'

$root         = $PSScriptRoot
$summariseExe = Join-Path $root 'summarise.exe'
if (-not (Test-Path -LiteralPath $summariseExe)) { throw "binary not found: $summariseExe" }
if ([bool]$Pack -eq [bool]$Dir) { throw 'pass exactly one of -Pack or -Dir' }

$a = @('-model', $Model)
if ($Pack) {
    if (-not (Test-Path -LiteralPath $Pack -PathType Leaf)) { throw "pack not found: $Pack" }
    if (-not $Pack.EndsWith('.stt.json')) { throw "not a pack (.stt.json): $Pack" }
    $a = @('-pack', $Pack) + $a
} else {
    if (-not (Test-Path -LiteralPath $Dir -PathType Container)) { throw "directory not found: $Dir" }
    $a = @('-dir', $Dir) + $a
    if (-not $Review) {
        $Review = Join-Path (Join-Path $Dir 'out') 'review-all.md'
    }
}

if ($Review) {
    $revDir = Split-Path -Parent $Review
    if ($revDir -and -not (Test-Path -LiteralPath $revDir -PathType Container)) {
        New-Item -ItemType Directory -Force -Path $revDir | Out-Null
    }
    $a += @('-review-out', $Review)
}
if ($ChunkWords)         { $a += @('-chunk-words', "$ChunkWords") }
if ($Force)              { $a += '-force' }
if ($Upgrade)            { $a += '-upgrade' }
if ($RegenerateReviewed) { $a += '-regenerate-reviewed' }

try {
    $null = Invoke-RestMethod -Uri 'http://127.0.0.1:18432/health' -TimeoutSec 5
} catch {
    throw "llama-server is not reachable on 127.0.0.1:18432 - run .\start-llm.ps1 first"
}

& $summariseExe @a
if ($LASTEXITCODE -ne 0) { throw "summarise failed with exit code $LASTEXITCODE" }
