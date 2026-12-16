param(
    [string]$Dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run",
    [int]$PadBefore = 10,
    [int]$PadAfter  = 20
)
Set-StrictMode -Version Latest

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

    foreach ($s in $p.loop.spans) {
        $n++
        $seg    = $p.transcript.segments | Where-Object { $_.start -ge $s.start } | Select-Object -First 1
        $phrase = if ($seg) { (($seg.text -split '\s+') | Select-Object -First 6) -join ' ' } else { '' }
        $vStart = [int][math]::Max(0, [double]$s.start - $PadBefore)
        $vStop  = [int]([double]$s.end + $PadAfter)

        [pscustomobject][ordered]@{
            pack       = $packStem
            span       = $n
            start_s    = [math]::Round([double]$s.start, 1)
            end_s      = [math]::Round([double]$s.end, 1)
            dur_s      = [math]::Round([double]$s.end - [double]$s.start, 1)
            wpm        = $s.words_per_minute
            density    = $s.density
            trigger    = $s.trigger
            model      = $p.model.name
            context    = $p.run.condition_on_previous_text
            decision   = ''
            note       = ''
            vlc        = '& "{0}" --start-time={1} --stop-time={2} "{3}"' -f $vlcExe, $vStart, $vStop, $mp3
            vim_search = $phrase
        }
    }
})

# ---------- carry forward human decisions from an existing sheet ----------
$csv     = Join-Path $Dir "triage.csv"
$decided = @{}
if (Test-Path -LiteralPath $csv) {
    Import-Csv -LiteralPath $csv -Encoding UTF8 | ForEach-Object {
        if ($_.decision -or $_.note) {
            $decided["$($_.pack)|$($_.span)"] = [pscustomobject]@{ decision = $_.decision; note = $_.note }
        }
    }
    "carrying forward $($decided.Count) decision(s) from existing triage.csv"
}

foreach ($r in $rows) {
    $k = "$($r.pack)|$($r.span)"
    if ($decided.ContainsKey($k)) {
        $r.decision = $decided[$k].decision
        $r.note     = $decided[$k].note
    }
}

# ---------- sort, display, export ----------
$rows = @($rows | Sort-Object @{Expression = 'density'; Descending = $true}, 'pack', 'span')

"rows: $($rows.Count)"
$i = 0
$rows | ForEach-Object {
    $i++
    [pscustomobject]@{
        row     = $i
        pack    = if ($_.pack.Length -gt 55) { $_.pack.Substring(0, 52) + '...' } else { $_.pack }
        span    = $_.span
        start_s = $_.start_s
        dur_s   = $_.dur_s
        wpm     = $_.wpm
        trigger = $_.trigger
        density = $_.density
        ctx     = $_.context
        decision = $_.decision
    }
} | Format-Table -AutoSize

if ($rows.Count -gt 0) {
    # keep a one-generation backup, cheap insurance against a bad refresh
    if (Test-Path -LiteralPath $csv) {
        Copy-Item -LiteralPath $csv -Destination "$csv.bak" -Force
    }
    $rows | Export-Csv -LiteralPath $csv -NoTypeInformation -Encoding UTF8
    "wrote $csv ($((Get-Item -LiteralPath $csv).Length) bytes)"
} else {
    "no spans found - not writing CSV"
}
