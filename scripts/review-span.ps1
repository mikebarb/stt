<#
.SYNOPSIS
    Open the markers file and the audio for one repetition span.
.EXAMPLE
    .\scripts\review-span.ps1 -Row 3
.EXAMPLE
    .\scripts\review-span.ps1 -Pack "1 Peter part 5_ 1 Peter 4 - Richard Bradford___6" -Span 1
#>
[CmdletBinding()]
param(
    [int]$Row,
    [string]$Pack,
    [int]$Span = 1,
    [string]$Dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run",
    [int]$PadBefore = 10,
    [int]$PadAfter  = 20,
    [switch]$NoAudio,
    [switch]$NoVim
)
Set-StrictMode -Version Latest

function Get-MarkerLine {
    param([string]$MarkersPath, [double]$StartSeconds)

    $lines = Get-Content -LiteralPath $MarkersPath -Encoding UTF8
    $best  = 0
    for ($i = 0; $i -lt $lines.Count; $i++) {
        if ($lines[$i] -match '^\((\d{2,}):(\d{2})\)\s*$') {
            $t = [int]$Matches[1] * 3600 + [int]$Matches[2] * 60
            if ($t -le $StartSeconds) { $best = $i + 1 }
            else { break }
        }
    }
    if ($best -gt 0) { return $best }

    for ($i = 0; $i -lt $lines.Count; $i++) {
        if ($lines[$i] -match '^\((\d{2,}):(\d{2})\)\s*$') { return $i + 1 }
    }
    return 0
}

# ---------- locate executables ----------
$vimExe = @("C:\Program Files\Vim\vim91\gvim.exe", "C:\Program Files\Vim\vim90\gvim.exe",
            "C:\Program Files (x86)\vim\vim91\gvim.exe", "C:\Program Files (x86)\vim\vim81\gvim.exe") |
          Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $vimExe) { $c = Get-Command gvim -ErrorAction SilentlyContinue; if ($c) { $vimExe = $c.Source } }
if (-not $vimExe -and -not $NoVim) { throw "gvim not found" }

$vlcExe = @("C:\Program Files\VideoLAN\VLC\vlc.exe", "C:\Program Files (x86)\VideoLAN\VLC\vlc.exe") |
          Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $vlcExe) { $c = Get-Command vlc -ErrorAction SilentlyContinue; if ($c) { $vlcExe = $c.Source } }
if (-not $vlcExe -and -not $NoAudio) { throw "VLC not found" }

$sttpack = Join-Path $PSScriptRoot '..\dist\sttpack.exe'
if (-not (Test-Path -LiteralPath $sttpack)) { throw "sttpack.exe not found: $sttpack" }

# ---------- resolve the span ----------
$csv = Join-Path $Dir 'triage.csv'
if (-not (Test-Path -LiteralPath $csv)) { throw "no triage.csv in $Dir - run scripts\build-triage.ps1 first" }
$all = @(Import-Csv -LiteralPath $csv -Encoding UTF8)

if ($Row -gt 0) {
    $s = $all | Where-Object {
        $_.PSObject.Properties['row'] -and $_.row -ne '' -and [int]$_.row -eq $Row
    } | Select-Object -First 1
    if (-not $s -and $Row -le $all.Count) {
        # fallback for sheets written before the row column existed
        $s = $all[$Row - 1]
    }
    if (-not $s) { throw "no row numbered $Row in $csv" }
} elseif ($Pack) {
    $s = $all | Where-Object {
        $_.pack -eq $Pack -and [int]$_.span -eq $Span -and
        $_.status -notin @('resolved','removed')
    } | Select-Object -First 1
    if (-not $s) { throw "no active row for pack '$Pack' span $Span" }
} else {
    throw "give either -Row or -Pack"
}

$st = if ($s.PSObject.Properties['status']) { $s.status } else { '' }
if ($st -eq 'resolved' -or $st -eq 'removed') {
    throw "row is $st (frozen history), not an active span"
}

$audioAbsent = ($s.PSObject.Properties['audio'] -and $s.audio -eq 'absent')
if ($audioAbsent) { Write-Warning "audio is absent for $($s.pack) - VLC step skipped" }


$packPath = Join-Path $Dir ($s.pack + '.stt.json')
if (-not (Test-Path -LiteralPath $packPath)) { throw "pack not found: $packPath" }
$packItem = Get-Item -LiteralPath $packPath

$p   = [IO.File]::ReadAllText($packPath) | ConvertFrom-Json
$mp3 = Join-Path $Dir $p.source.file
if (-not (Test-Path -LiteralPath $mp3)) { throw "audio not found: $mp3" }

# ---------- generate markers on demand (or refresh if stale) ----------
$mkPath  = Join-Path $Dir ($s.pack + '.markers.txt')
$markers = Get-Item -LiteralPath $mkPath -ErrorAction SilentlyContinue

$needGen = (-not $markers) -or ($packItem.LastWriteTime -gt $markers.LastWriteTime)
if ($needGen) {
    if ($markers) {
        "markers stale - regenerating $($markers.Name)"
        Remove-Item -LiteralPath $mkPath -Force
    }
    & $sttpack extract $packPath --format markers --out $mkPath | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "sttpack extract failed for $($packItem.Name)" }
    $markers = Get-Item -LiteralPath $mkPath
    $markers.CreationTime = Get-Date   # defeat NTFS tunneling
}

# ---------- locate timestamp line ----------
$line  = Get-MarkerLine -MarkersPath $markers.FullName -StartSeconds ([double]$s.start_s)
$start = [int][math]::Max(0, [double]$s.start_s - $PadBefore)
$stop  = [int]([double]$s.end_s + $PadAfter)

"{0}  span {1}  {2}s-{3}s  {4} wpm  {5}  density {6}  model={7}  ctx={8}" -f `
    $s.pack, $s.span, $s.start_s, $s.end_s, $s.wpm, $s.trigger, $s.density, $s.model, $s.context
"audio   : {0}s -> {1}s" -f $start, $stop
"markers : {0}  line {1}" -f $markers.Name, $line

$skipAudio = $NoAudio -or $audioAbsent
if (-not $skipAudio) {
    Start-Process -FilePath $vlcExe -ArgumentList @("--start-time=$start", "--stop-time=$stop", "`"$mp3`"")
}
if (-not $NoVim) {
    if ($line -gt 0) {
        & $vimExe -f "+$line" $markers.FullName
    } else {
        $pat = '+/\V' + ($s.vim_search -replace '/', '\/')
        & $vimExe -f $pat $markers.FullName
    }
}
