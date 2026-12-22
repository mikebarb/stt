# ===========================================================================
# build-triage.ps1
# Columns in the triage.csv sheet:
#   Column        : Source in Pack                   : Why
#   ------------  : -------------------------------- : ---------------------------------------------
#   flagged       : loop.flagged                     : the boolean that produced the log warning
#   pack-density  : loop.density                     : the overall repetition density of the lecture
#   rep_seconds   : statistics.repetition_seconds    : total repetition time
#   mean_conf     : statistics.mean_token_confidence : low confidence suggests hard audio
#   low_conf      : statistics.low_confidence_tokens : count of uncertain tokens
#   loop_count    : loop.count    : number of repeated n-grams (the 334x in the log)
#
# Note: mean_conf and low_conf are the ones not already implicit in the sheet — they tell you the 
# transcription was struggling generally, which is a stronger signal than a single span's density.
# ===========================================================================

param(
    [string]$Dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run",
    [int]$PadBefore = 10,
    [int]$PadAfter  = 20,
    [switch]$AllowEmpty
)
Set-StrictMode -Version Latest

function Format-MinSec {
    param($Seconds)
    if ($null -eq $Seconds -or $Seconds -eq '') { return '' }
    $t = [int][math]::Floor([double]$Seconds)
    $m = [int][math]::Floor($t / 60)
    $s = $t % 60
    return ('{0}m {1:00}s' -f $m, $s)
}

if (-not (Test-Path -LiteralPath $Dir)) { throw "-Dir not found: $Dir" }

$vlcExe = @("C:\Program Files\VideoLAN\VLC\vlc.exe",
            "C:\Program Files (x86)\VideoLAN\VLC\vlc.exe") |
          Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $vlcExe) {
    $c = Get-Command vlc -ErrorAction SilentlyContinue
    if ($c) { $vlcExe = $c.Source } else { $vlcExe = "vlc" }
}

$rows = @(Get-ChildItem -LiteralPath $Dir -Filter "*.stt.json" -File | Sort-Object Name | ForEach-Object {
    $p = [IO.File]::ReadAllText($_.FullName) | ConvertFrom-Json
     if (-not $p.PSObject.Properties['loop'] -or -not $p.loop -or
        -not $p.loop.PSObject.Properties['spans'] -or -not $p.loop.spans -or
        $p.loop.spans.Count -eq 0) {
        return
    }

    $packStem = $_.Name -replace '\.stt\.json$', ''
    $mp3      = Join-Path $Dir $p.source.file
    $n        = 0

    $flagged    = [bool]($p.PSObject.Properties['loop'] -and $p.loop -and $p.loop.PSObject.Properties['flagged'] -and $p.loop.flagged)
    $packDens   = if ($p.PSObject.Properties['loop'] -and $p.loop) { $p.loop.density } else { 0 }
    $loopCount  = if ($p.PSObject.Properties['loop'] -and $p.loop -and $p.loop.PSObject.Properties['count']) { $p.loop.count } else { 0 }
    $repSec     = if ($p.statistics.PSObject.Properties['repetition_seconds']) { $p.statistics.repetition_seconds } else { 0 }
    $meanConf   = $p.statistics.mean_token_confidence
    $lowConf    = $p.statistics.low_confidence_tokens

    foreach ($s in $p.loop.spans) {
        $n++
        $seg    = $p.transcript.segments | Where-Object { $_.start -ge $s.start } | Select-Object -First 1
        $phrase = if ($seg) { (($seg.text -split '\s+') | Select-Object -First 6) -join ' ' } else { '' }
        $vStart = [int][math]::Max(0, [double]$s.start - $PadBefore)
        $vStop  = [int]([double]$s.end + $PadAfter)

        [pscustomobject][ordered]@{
            pack         = $packStem
            span         = $n
            start_s      = [math]::Round([double]$s.start, 1)
            end_s        = [math]::Round([double]$s.end, 1)
            dur_s        = [math]::Round([double]$s.end - [double]$s.start, 1)
            wpm          = $s.words_per_minute
            density      = $s.density
            trigger      = $s.trigger
            model        = $p.model.name
            context      = $p.run.condition_on_previous_text
            flagged      = $flagged
            pack_density = $packDens
            loop_count   = $loopCount
            rep_seconds  = $repSec
            mean_conf    = $meanConf
            low_conf     = $lowConf
            decision     = ''
            note         = ''
            vlc          = '& "{0}" --start-time={1} --stop-time={2} "{3}"' -f $vlcExe, $vStart, $vStop, $mp3
            vim_search   = $phrase
        }
    }
})

$flaggedNoSpans = @(Get-ChildItem -LiteralPath $Dir -Filter '*.stt.json' -File | Where-Object {
    $j = [IO.File]::ReadAllText($_.FullName) | ConvertFrom-Json
    $j.PSObject.Properties['loop'] -and $j.loop -and $j.loop.flagged -and
    (-not $j.loop.PSObject.Properties['spans'] -or -not $j.loop.spans -or $j.loop.spans.Count -eq 0)
})
if ($flaggedNoSpans.Count -gt 0) {
    "WARNING: $($flaggedNoSpans.Count) pack(s) flagged but with no spans (not in sheet): $($flaggedNoSpans.Name -join ', ')"
}

# ===========================================================================
# Merge worklist with frozen history. Active rows first; resolved/removed
# rows are appended at the tail so screen row numbers still match -Row N.
# ===========================================================================
function Get-Field {
    param($Object, [string]$Name)
    if ($null -eq $Object) { return '' }
    $p = $Object.PSObject.Properties[$Name]
    if ($null -eq $p) { return '' }
    return $p.Value
}

$csv = Join-Path $Dir 'triage.csv'
$old = @()
if (Test-Path -LiteralPath $csv) {
    # snapshot before anything else reads or rewrites it
    $stamp  = Get-Date -Format 'yyyyMMdd-HHmmss'
    $bakDir = Join-Path $Dir 'triage-backups'
    New-Item -ItemType Directory -Force -Path $bakDir | Out-Null
    Copy-Item -LiteralPath $csv -Destination (Join-Path $bakDir "triage-$stamp.csv") -Force

    $old = @(Import-Csv -LiteralPath $csv -Encoding UTF8)
    $withDecisions = @($old | Where-Object { $_.PSObject.Properties['decision'] -and $_.decision }).Count
    "loaded $($old.Count) row(s) from existing sheet; $withDecisions with a decision"
}

$packMap = @{}
Get-ChildItem -LiteralPath $Dir -Filter '*.stt.json' -File | ForEach-Object {
    $packMap[($_.Name -replace '\.stt\.json$','')] = $_
}
$mp3Map = @{}
Get-ChildItem -LiteralPath $Dir -Filter '*.mp3' -File | ForEach-Object {
    $mp3Map[$_.BaseName] = $true
}

# ---- active rows (packs that currently have spans) ----
$active = @()
foreach ($r in $rows) {
    $audio = if ($mp3Map.ContainsKey([string]$r.pack)) { 'present' } else { 'absent' }
    $active += [pscustomobject][ordered]@{
        row         = ''
        pack        = $r.pack
        span        = $r.span
        start_s     = $r.start_s
        end_s       = $r.end_s
        dur_s       = $r.dur_s
        start       = Format-MinSec $r.start_s
        end         = Format-MinSec $r.end_s
        wpm         = $r.wpm
        density     = $r.density
        trigger     = $r.trigger
        model       = $r.model
        
        flagged     = $r.flagged
        pack_density= $r.pack_density
        loop_count  = $r.loop_count
        rep_seconds = $r.rep_seconds
        mean_conf   = $r.mean_conf
        low_conf    = $r.low_conf

        context     = $r.context
        decision    = Get-Field $r 'decision'
        note        = Get-Field $r 'note'
        status      = ''
        audio       = $audio
        status_utc  = ''
        now_spans   = ''
        now_density = ''
        vlc         = $r.vlc
        vim_search  = $r.vim_search
    }
}

$activeByKey = @{}
for ($i = 0; $i -lt $active.Count; $i++) {
    $activeByKey["$($active[$i].pack)|$($active[$i].span)"] = $i
}

# ---- carry human fields; classify vanished rows as frozen history ----
$frozen = @()
$stamp  = Get-Date -Format 'yyyyMMddHHmmss'

$carried = 0
foreach ($o in $old) {
    $k        = "$($o.pack)|$($o.span)"
    $oldStat  = Get-Field $o 'status'
    $oldDec   = Get-Field $o 'decision'
    $oldNote  = Get-Field $o 'note'
    $oldUtc   = Get-Field $o 'status_utc'
    $oldNs    = Get-Field $o 'now_spans'
    $oldNd    = Get-Field $o 'now_density'

    if ($activeByKey.ContainsKey($k)) {
        $i = $activeByKey[$k]
        if ($oldDec)  { $active[$i].decision = $oldDec; $carried++ }
        if ($oldNote) { $active[$i].note     = $oldNote }
        # accepted carries forward; resolved/removed does NOT carry if a span reappears.
        if ($oldStat -eq 'accepted') { $active[$i].status = 'accepted' }
        continue
    }

    $audio     = if ($mp3Map.ContainsKey([string]$o.pack)) { 'present' } else { 'absent' }
    $status    = $oldStat
    $statusUtc = $oldUtc
    $ns        = $oldNs
    $nd        = $oldNd

    if ($packMap.ContainsKey([string]$o.pack)) {
        # Pack is here; span is gone => resolved.
        if ($status -notin @('resolved','removed')) {
            $status    = 'resolved'
            $statusUtc = $stamp
            $jp = [IO.File]::ReadAllText($packMap[[string]$o.pack].FullName) | ConvertFrom-Json
            if ($jp.PSObject.Properties['loop'] -and $jp.loop) {
                if ($jp.loop.PSObject.Properties['spans'] -and $jp.loop.spans) {
                    $ns = @($jp.loop.spans).Count
                } else { $ns = 0 }
                $nd = $jp.loop.density
            } else {
                $ns = 0
                $nd = 0
            }
        }
    } else {
        # Pack is gone. If it had already resolved, preserve that outcome;
        # otherwise the span closed by removal.
        if ($status -notin @('resolved','removed')) {
            $status    = 'removed'
            $statusUtc = $stamp
            $ns = ''
            $nd = ''
        }
    }

    $frozen += [pscustomobject][ordered]@{
        row         = ''
        pack        = $o.pack
        span        = $o.span
        start_s     = Get-Field $o 'start_s'
        end_s       = Get-Field $o 'end_s'
        dur_s       = Get-Field $o 'dur_s'
        start       = Format-MinSec (Get-Field $o 'start_s')
        end         = Format-MinSec (Get-Field $o 'end_s')
        wpm         = Get-Field $o 'wpm'
        density     = Get-Field $o 'density'
        trigger     = Get-Field $o 'trigger'
        model       = Get-Field $o 'model'
        context     = Get-Field $o 'context'

        flagged     = Get-Field $o 'flagged'
        pack_density= Get-Field $o 'pack_density'
        loop_count  = Get-Field $o 'loop_count'
        rep_seconds = Get-Field $o 'rep_seconds'
        mean_conf   = Get-Field $o 'mean_conf'
        low_conf    = Get-Field $o 'low_conf'

        decision    = $oldDec
        note        = $oldNote
        status      = $status
        audio       = $audio
        status_utc  = $statusUtc
        now_spans   = $ns
        now_density = $nd
        vlc         = Get-Field $o 'vlc'
        vim_search  = Get-Field $o 'vim_search'
    }
}

$active = @($active | Sort-Object `
    @{Expression={ if ($_.flagged) { 0 } else { 1 } }}, `
    @{Expression='pack_density'; Descending=$true}, `
    @{Expression='density'; Descending=$true}, `
    'pack', 'span')
for ($i = 0; $i -lt $active.Count; $i++) { $active[$i].row = $i + 1 }
$frozen = @($frozen | Sort-Object @{Expression={ if ($_.status -eq 'resolved') { 0 } else { 1 } }}, 'pack', 'span')

if ($active.Count -eq 0 -and $old.Count -gt 0 -and -not $AllowEmpty) {
    throw "refusing to rewrite ${csv}: old sheet has $($old.Count) row(s) but rebuild found no active spans. Pass -AllowEmpty if intended."
}

"active rows: $($active.Count)  frozen rows: $($frozen.Count)  carried decisions: $carried (resolved=$(@($frozen | Where-Object { $_.status -eq 'resolved' }).Count), removed=$(@($frozen | Where-Object { $_.status -eq 'removed' }).Count))"

# ---- display active rows with stable row numbers ----
$i = 0
$active | ForEach-Object {
    [pscustomobject]@{
        row      = $_.row
        pack     = if ($_.pack.Length -gt 55) { $_.pack.Substring(0,52) + '...' } else { $_.pack }
        span     = $_.span
        start    = $_.start
        end      = $_.end
        dur_s    = $_.dur_s
        wpm      = $_.wpm
        trigger  = $_.trigger
        density  = $_.density
        ctx      = $_.context
        audio    = $_.audio
        status   = $_.status
        decision = $_.decision
    }
} | Format-Table -AutoSize

# ---- write active rows first, frozen tail last ----
$all = @($active) + @($frozen)
if ($all.Count -gt 0) {
    $all | Export-Csv -LiteralPath $csv -NoTypeInformation -Encoding UTF8
    "wrote $csv ($((Get-Item -LiteralPath $csv).Length) bytes)"
} else {
    "no rows - not writing CSV"
}
