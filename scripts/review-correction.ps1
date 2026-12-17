<#
.SYNOPSIS
    Review one applied correction: play the audio, show the transcript context.
.EXAMPLE
    .\scripts\review-correction.ps1 -Row 3
    .\scripts\review-correction.ps1 -Row 3 -Find "Rookmacher" -Replace "Rookmaaker" -DryRun
#>
[CmdletBinding()]
param(
    [int]$Row,
    [string]$Dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run",
    [string]$Find = "",
    [string]$Replace = "",
    [switch]$DryRun,
    [switch]$NoAudio,
    [switch]$NoEditor
)
Set-StrictMode -Version Latest

$csv = Join-Path $Dir 'corrections.csv'
if (-not (Test-Path -LiteralPath $csv)) { throw "no corrections.csv in $Dir - run build-corrections-sheet.ps1 first" }
$all = @(Import-Csv -LiteralPath $csv -Encoding UTF8)
if ($Row -lt 1 -or $Row -gt $all.Count) { throw "row $Row is outside 1..$($all.Count)" }
$s = $all[$Row - 1]
if ($s.status -eq 'removed') { throw "row $Row is removed (frozen history)" }

$packPath = Join-Path $Dir ($s.pack + '.stt.json')
$mp3 = Join-Path $Dir ($s.pack + '.mp3')
$sttpack = Join-Path $PSScriptRoot '..\dist\sttpack.exe'

"row $($s.row): $($s.pack)  segment $($s.segment)  $($s.start)"
"rule    : $($s.rule)"
"changed : '$($s.from)' -> '$($s.to)'"
"context : $($s.context)"
if ($s.note) { "note    : $($s.note)" }

if (-not $NoAudio -and $s.audio -eq 'present') {
    $vlcExe = @("C:\Program Files\VideoLAN\VLC\vlc.exe", "C:\Program Files (x86)\VideoLAN\VLC\vlc.exe") |
              Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $vlcExe) { $c = Get-Command vlc -ErrorAction SilentlyContinue; if ($c) { $vlcExe = $c.Source } }
    if ($vlcExe) {
        $start = [int][math]::Max(0, [double]$s.start_s - 10)
        $stop  = [int]([double]$s.start_s + 40)
        Start-Process -FilePath $vlcExe -ArgumentList @("--start-time=$start", "--stop-time=$stop", "`"$mp3`"")
    }
} elseif ($s.audio -eq 'absent') {
    "audio is absent - VLC skipped"
}

if (-not $NoEditor) {
    $sttpack = Join-Path $PSScriptRoot '..\dist\sttpack.exe'

    # markers on demand: regenerate if missing or older than the pack
    $mkPath  = Join-Path $Dir ($s.pack + '.markers.txt')
    $markers = Get-Item -LiteralPath $mkPath -ErrorAction SilentlyContinue
    $packItem = Get-Item -LiteralPath $packPath
    if ((-not $markers) -or ($packItem.LastWriteTime -gt $markers.LastWriteTime)) {
        if ($markers) { Remove-Item -LiteralPath $mkPath -Force }
        & $sttpack extract $packPath --format markers --out $mkPath | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "sttpack extract failed for $($s.pack)" }
        $markers = Get-Item -LiteralPath $mkPath
        $markers.CreationTime = Get-Date
    }

    # locate the (hh:mm) line at or before the segment start
    $lines = Get-Content -LiteralPath $mkPath -Encoding UTF8
    $line = 0
    for ($i = 0; $i -lt $lines.Count; $i++) {
        if ($lines[$i] -match '^\((\d{2,}):(\d{2})\)\s*$') {
            $t = [int]$Matches[1] * 3600 + [int]$Matches[2] * 60
            if ($t -le [double]$s.start_s) { $line = $i + 1 } else { break }
        }
    }

    $vimExe = @("C:\Program Files\Vim\vim91\gvim.exe", "C:\Program Files\Vim\vim90\gvim.exe",
                "C:\Program Files (x86)\vim\vim91\gvim.exe", "C:\Program Files (x86)\vim\vim81\gvim.exe") |
              Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $vimExe) { $c = Get-Command gvim -ErrorAction SilentlyContinue; if ($c) { $vimExe = $c.Source } }
    if (-not $vimExe) { throw "gvim not found" }

    if ($line -gt 0) {
        & $vimExe -f "+$line" $mkPath
    } else {
        $pat = '+/\V' + ([string]$s.to -replace '/', '\/')
        & $vimExe -f $pat $mkPath
    }
}


if ($Find -and $Replace) {
    $args = @('fix-transcript', $packPath, '--find', $Find, '--replace', $Replace)
    if ($DryRun) { $args += '--dry-run' }
    & $sttpack @args
    if ($LASTEXITCODE -eq 0 -and -not $DryRun) {
        & $sttpack verify $packPath

        # the pack is now newer than any markers file: drop it so the next
        # review regenerates it from the corrected pack
        $mk = Join-Path $Dir ($s.pack + '.markers.txt')
        if (Test-Path -LiteralPath $mk) { Remove-Item -LiteralPath $mk -Force }
        "markers removed - will be regenerated from the pack on next review"
    }
}
