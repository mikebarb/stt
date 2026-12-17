<#
.SYNOPSIS
    Build corrections.csv: a worklist of applied corrections with context.
.DESCRIPTION
    One row per corrections.applied[] entry in every *.stt.json in -Dir.
    Human columns (status, note) carry forward across rebuilds, keyed by
    pack|segment|rule. Rows whose pack leaves the directory are frozen with
    status=removed.
.EXAMPLE
    .\scripts\build-corrections-sheet.ps1
    .\scripts\build-corrections-sheet.ps1 -ContextWords 30
#>
param(
    [string]$Dir     = "C:\Users\Barbara\labri_audio_files\stt\batch_run",
    [int]$ContextWords = 20,
    [switch]$AllowEmpty
)
Set-StrictMode -Version Latest

if (-not (Test-Path -LiteralPath $Dir)) { throw "-Dir not found: $Dir" }

function Get-Field {
    param($Object, [string]$Name)
    if ($null -eq $Object) { return '' }
    $p = $Object.PSObject.Properties[$Name]
    if ($null -eq $p) { return '' }
    return $p.Value
}
function Format-MinSec {
    param($Seconds)
    if ($null -eq $Seconds -or $Seconds -eq '') { return '' }
    $t = [int][math]::Floor([double]$Seconds)
    return ('{0}m {1:00}s' -f [int][math]::Floor($t / 60), ($t % 60))
}

# ---- load existing sheet (backup first) ----
$csv = Join-Path $Dir 'corrections.csv'
$old = @()
if (Test-Path -LiteralPath $csv) {
    $stamp  = Get-Date -Format 'yyyyMMdd-HHmmss'
    $bakDir = Join-Path $Dir 'corrections-backups'
    New-Item -ItemType Directory -Force -Path $bakDir | Out-Null
    Copy-Item -LiteralPath $csv -Destination (Join-Path $bakDir "corrections-$stamp.csv") -Force
    $old = @(Import-Csv -LiteralPath $csv -Encoding UTF8)
    "loaded $($old.Count) row(s) from existing sheet"
}

# ---- locate executables ----
$vlcExe = @("C:\Program Files\VideoLAN\VLC\vlc.exe", "C:\Program Files (x86)\VideoLAN\VLC\vlc.exe") |
          Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $vlcExe) {
    $c = Get-Command vlc -ErrorAction SilentlyContinue
    if ($c) { $vlcExe = $c.Source } else { $vlcExe = 'vlc' }
}

$mp3Map = @{}
Get-ChildItem -LiteralPath $Dir -Filter '*.mp3' -File | ForEach-Object { $mp3Map[$_.BaseName] = $true }

# ---- build rows from the packs ----
$activeRows = New-Object System.Collections.Generic.List[object]

foreach ($f in (Get-ChildItem -LiteralPath $Dir -Filter '*.stt.json' -File | Sort-Object Name)) {
    $j = [IO.File]::ReadAllText($f.FullName) | ConvertFrom-Json
    $applied = Get-Field (Get-Field $j 'corrections') 'applied'
    if (-not $applied) { continue }

    $packStem = $f.Name -replace '\.stt\.json$', ''
    $segs = @($j.transcript.segments)
    $audio = if ($mp3Map.ContainsKey($packStem)) { 'present' } else { 'absent' }

    foreach ($a in @($applied)) {
        $rule = [string](Get-Field $a 'rule')
        $segN = [int](Get-Field $a 'segment')

        # locate the segment by array position
        $idx = -1
        $n = 0
        foreach ($seg in $segs) {
            if ($n -eq $segN) { $idx = $n; break }
            $n++
        }
        if ($idx -lt 0) { $idx = 0 }
        $seg = $segs[$idx]

        # context: segment plus neighbours, then a character window around
        # the corrected term
        $lo = [Math]::Max(0, $idx - 1)
        $hi = [Math]::Min($segs.Count - 1, $idx + 1)
        $text = (($segs[$lo..$hi] | ForEach-Object { $_.text }) -join ' ')

        $ctxText = $text
        try {
            $toWord = [string](Get-Field $a 'to')
            $pos = $text.IndexOf($toWord, [StringComparison]::Ordinal)
            if ($pos -lt 0) { $pos = 0 }
            $halfChars = $ContextWords * 9
            [int]$startChar = [Math]::Max(0, $pos - $halfChars)
            [int]$endChar   = [Math]::Min($text.Length, $pos + $toWord.Length + $halfChars)
            [int]$len       = $endChar - $startChar
            $ctxText = $text.Substring($startChar, $len)
        } catch {
            Write-Warning ("context failed for {0} seg {1}: {2}" -f $packStem, $segN, $_.Exception.Message)
        }

        # vlc window: 10 s before the segment to 40 s after its start
        $vStart = [int][Math]::Max(0, [double]$seg.start - 10)
        $vStop  = [int]([double]$seg.start + 40)
        $mp3    = Join-Path $Dir "$packStem.mp3"
        $vlcCmd = '& "{0}" --start-time={1} --stop-time={2} "{3}"' -f $vlcExe, $vStart, $vStop, $mp3

        $activeRows.Add([pscustomobject][ordered]@{
            row     = ''
            pack    = $packStem
            segment = $segN
            start_s = [Math]::Round([double]$seg.start, 1)
            start   = Format-MinSec $seg.start
            manual  = ($rule -like 'manual:*')
            from    = [string](Get-Field $a 'from')
            to      = [string](Get-Field $a 'to')
            rule    = $rule
            context = $ctxText
            audio   = $audio
            status  = ''
            note    = ''
            vlc     = $vlcCmd
        })
    }
}

# ---- carry human columns forward ----
$carried = 0
foreach ($r in $activeRows) {
    $k = "$($r.pack)|$($r.segment)|$($r.rule)"
    $o = $old | Where-Object { "$($_.pack)|$($_.segment)|$($_.rule)" -eq $k } | Select-Object -First 1
    if ($o) {
        $st = Get-Field $o 'status'
        if ($st) { $r.status = $st; $carried++ }
        $r.note = Get-Field $o 'note'
    }
}

# ---- freeze rows whose pack has left ----
$frozenRows = New-Object System.Collections.Generic.List[object]
$haveKey = @{}
foreach ($r in $activeRows) { $haveKey["$($r.pack)|$($r.segment)|$($r.rule)"] = $true }

foreach ($o in $old) {
    $k = "$($o.pack)|$($o.segment)|$($o.rule)"
    if ($haveKey.ContainsKey($k)) { continue }
    $st = Get-Field $o 'status'
    if ($st -ne 'removed') { $st = 'removed' }

    $frozenRows.Add([pscustomobject][ordered]@{
        row     = ''
        pack    = $o.pack
        segment = $o.segment
        start_s = Get-Field $o 'start_s'
        start   = Format-MinSec (Get-Field $o 'start_s')
        manual  = Get-Field $o 'manual'
        from    = Get-Field $o 'from'
        to      = Get-Field $o 'to'
        rule    = $o.rule
        context = Get-Field $o 'context'
        audio   = 'absent'
        status  = $st
        note    = Get-Field $o 'note'
        vlc     = ''
    })
}

# ---- sort and number active rows ----
$sorted = @($activeRows | Sort-Object @{Expression = { if ($_.status) { 1 } else { 0 } }}, 'pack', 'segment')
for ($i = 0; $i -lt $sorted.Count; $i++) { $sorted[$i].row = $i + 1 }

if ($sorted.Count -eq 0 -and $old.Count -gt 0 -and -not $AllowEmpty) {
    throw "refusing to rewrite ${csv}: no active rows but the old sheet has $($old.Count). Pass -AllowEmpty if intended."
}

"active rows: $($sorted.Count)  carried status: $carried  frozen: $($frozenRows.Count)"

$sorted | ForEach-Object {
    [pscustomobject]@{
        row    = $_.row
        pack   = if ($_.pack.Length -gt 40) { $_.pack.Substring(0, 37) + '...' } else { $_.pack }
        seg    = $_.segment
        start  = $_.start
        from   = $_.from
        to     = $_.to
        status = $_.status
    }
} | Format-Table -AutoSize

# ---- write active rows first, frozen tail last ----
$all = New-Object System.Collections.Generic.List[object]
$all.AddRange([object[]]$sorted)
$all.AddRange($frozenRows.ToArray())

if ($all.Count -gt 0) {
    $all | Export-Csv -LiteralPath $csv -NoTypeInformation -Encoding UTF8
    "wrote $csv ($((Get-Item -LiteralPath $csv).Length) bytes)"
} else {
    "no rows - not writing CSV"
}
