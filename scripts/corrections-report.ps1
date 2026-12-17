<#
.SYNOPSIS
    Aggregate corrections applied inside *.stt.json packs.
.DESCRIPTION
    Reads the corrections.applied[] ledger from every pack in -Dir and reports
    which rules fired, how often, and in how many lectures. Manual per-pack
    edits (rule "manual: ...") are reported separately. Replaces the old
    corrections_report.py, which read .corrections.log sidecars that are no
    longer written in pack-only mode.
.PARAMETER Dir
    Directory containing *.stt.json packs.
.PARAMETER Csv
    Optional path to export the aggregated global-rule table as CSV.
.PARAMETER Rules
    Optional path to corrections.txt. Reports rules loaded but never fired
    (useful for pruning dead rules).
.PARAMETER Detail
    Also list every individual hit (pack, segment, manual flag, from, to, rule).
.EXAMPLE
    .\scripts\corrections-report.ps1
    .\scripts\corrections-report.ps1 -Rules dist\corrections.txt -Csv out\corrections-summary.csv
    .\scripts\corrections-report.ps1 -Detail
#>
param(
    [string]$Dir   = "C:\Users\Barbara\labri_audio_files\stt\batch_run",
    [string]$Csv   = "",
    [string]$Rules = "",
    [switch]$Detail,
    [int]$Context = 0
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

function Normalize-Rule {
    param([string]$r)
    if (-not $r) { return '' }
    $s = ($r -replace '\s+', ' ').Trim()
    return ($s -replace '\s*=>\s*', ' => ')
}

$packs = @(Get-ChildItem -LiteralPath $Dir -Filter "*.stt.json" -File | Sort-Object Name)
$events = New-Object System.Collections.Generic.List[object]
$packsWith = 0

foreach ($f in $packs) {
    $j = [IO.File]::ReadAllText($f.FullName) | ConvertFrom-Json
    $corr = Get-Field $j 'corrections'
    if (-not $corr) { continue }
    $applied = Get-Field $corr 'applied'
    if (-not $applied) { continue }

    $packStem = $f.Name -replace '\.stt\.json$', ''
    $any = $false
    foreach ($a in @($applied)) {
        $rule = [string](Get-Field $a 'rule')
        $events.Add([pscustomobject]@{
            pack    = $packStem
            manual  = ($rule -like 'manual:*')
            rule    = (Normalize-Rule $rule)
            from    = [string](Get-Field $a 'from')
            to      = [string](Get-Field $a 'to')
            segment = Get-Field $a 'segment'
        })
        $any = $true
    }
    if ($any) { $packsWith++ }
}

$globalHits = @($events | Where-Object { -not $_.manual })
$manualHits = @($events | Where-Object { $_.manual })

"packs scanned          : $($packs.Count)"
"packs with corrections : $packsWith"
"global rule hits       : $($globalHits.Count)"
"manual edits           : $($manualHits.Count)"

if ($globalHits.Count -gt 0) {
    ""
    "--- global rules fired (highest first) ---"
    $agg = @($globalHits | Group-Object rule | ForEach-Object {
        $first = $_.Group[0]
        [pscustomobject][ordered]@{
            hits  = $_.Count
            files = @($_.Group | ForEach-Object { $_.pack } | Sort-Object -Unique).Count
            from  = $first.from
            to    = $first.to
            rule  = $first.rule
        }
    } | Sort-Object @{Expression='hits'; Descending=$true}, 'rule')

    $agg | Format-Table -AutoSize -Wrap

    if ($Csv) {
        $agg | Export-Csv -LiteralPath $Csv -NoTypeInformation -Encoding UTF8
        ""
        "wrote $Csv"
    }
}

if ($manualHits.Count -gt 0) {
    ""
    "--- manual per-pack edits ---"
    $manualHits | Sort-Object pack, segment |
        Select-Object pack, segment, from, to, rule |
        Format-Table -AutoSize -Wrap
}

if ($Detail -or $Context -gt 0) {
    ""
    "--- every hit, in context ---"
    $byPack = @{}
    foreach ($f in $packs) {
        $byPack[($f.Name -replace '\.stt\.json$', '')] = $f.FullName
    }
    foreach ($e in ($events | Sort-Object pack, segment)) {
        $path = $byPack[$e.pack]
        $j = [IO.File]::ReadAllText($path) | ConvertFrom-Json
        $segs = @($j.transcript.segments)
        $idx = -1
        $n = 0
        foreach ($seg in $segs) {
            if ($n -eq [int]$e.segment) { $idx = $n; break }
            $n++
        }
        if ($idx -lt 0) { $idx = 0 }

        $lo = [math]::Max(0, $idx - 1)
        $hi = [math]::Min($segs.Count - 1, $idx + 1)
        $text = (($segs[$lo..$hi] | ForEach-Object { $_.text }) -join ' ')

        if ($Context -gt 0) {
            $words = $text -split '\s+'
            $toWord = [string]$e.to
            $at = -1
            for ($w = 0; $w -lt $words.Count; $w++) {
                if ($words[$w] -like "*$toWord*") { $at = $w; break }
            }
            if ($at -lt 0) { $at = [math]::Floor($words.Count / 2) }
            $s = [math]::Max(0, $at - $Context)
            $t = [math]::Min($words.Count - 1, $at + $Context)
            $text = ($words[$s..$t] -join ' ')
        }

        $mark = if ($e.manual) { 'manual' } else { 'rule' }
        "[{0}] {1}  seg {2}  {3} -> {4}" -f $mark, $e.pack, $e.segment, $e.from, $e.to
        "    $text"
    }
}

if ($Rules) {
    if (-not (Test-Path -LiteralPath $Rules)) { throw "-Rules not found: $Rules" }

    $fired = @($globalHits | ForEach-Object { Normalize-Rule $_.rule } | Sort-Object -Unique)
    $loaded = @(Get-Content -LiteralPath $Rules -Encoding UTF8 |
                Where-Object { $_ -match '=>' -and $_ -notmatch '^\s*#' } |
                ForEach-Object { Normalize-Rule $_ })
    $dead = @($loaded | Where-Object { $fired -notcontains $_ })

    ""
    "rules loaded : $($loaded.Count)"
    "rules fired  : $($fired.Count)"
    "never fired  : $($dead.Count)"
    if ($dead.Count -gt 0) {
        "--- loaded but never fired ---"
        $dead | ForEach-Object { "  $_" }
    }
}
