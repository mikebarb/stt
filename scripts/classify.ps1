# Classifies every stored abstract against the fixed genre taxonomy.
# Resumable: skips any lecture already in the output file.
param(
    [string]$Dir      = 'C:\Users\Barbara\labri_audio_files\stt\batch_run',
    [string]$Genres   = 'C:\Users\Barbara\docker\stt\data\genres.txt',
    [string]$Out      = 'C:\Users\Barbara\docker\stt\out\genres-v1.jsonl',
    [string]$Endpoint = 'http://127.0.0.1:18432',
    [string]$Model    = 'qwen2.5-3b-instruct',
    [switch]$Force
)

New-Item -ItemType Directory -Force (Split-Path $Out) | Out-Null
if ($Force -and (Test-Path $Out)) { Remove-Item $Out }

$lines = Get-Content $Genres | Where-Object { $_ -match '\|' }
$valid = @{}
foreach ($l in $lines) { $valid[($l -split '\|')[0].Trim()] = $true }

$system = @"
You classify recorded lectures into a fixed catalogue taxonomy.

Available genres (code | name):
$($lines -join "`n")

Return JSON only, exactly this shape:
{"primary":"<code>","secondary":["<code>"],"confidence":"high|medium|low"}

Rules:
- primary is exactly one code from the list, copied character for character.
- secondary is zero to two further codes, only where the lecture genuinely spans them.
- confidence is high when the taxonomy covers the lecture squarely, medium when you chose between adjacent genres, low when nothing fits well.
- Never invent a code. If unsure, choose the closest and set confidence to low.
"@

$seen = @{}
if (Test-Path $Out) {
    Get-Content $Out | ForEach-Object {
        try { $o = $_ | ConvertFrom-Json; $seen[$o.file] = $true } catch {}
    }
}

$done = 0; $skip = 0; $fail = 0
Get-ChildItem $Dir -Filter '*.stt.json' | ForEach-Object {
    $j = Get-Content $_.FullName -Raw | ConvertFrom-Json
    if (-not $j.summary.abstract) { return }
    if ($seen.ContainsKey($j.source.file)) { $skip++; return }

    $body = @{
        model = $Model
        messages = @(
            @{ role = 'system'; content = $system },
            @{ role = 'user';   content = "Title: $($j.source.file)`n`nAbstract:`n$($j.summary.abstract)" }
        )
        temperature = 0.1; seed = 42; max_tokens = 150; stream = $false
    } | ConvertTo-Json -Depth 6

    $ok = $false
    for ($attempt = 1; $attempt -le 2 -and -not $ok; $attempt++) {
        try {
            $r = Invoke-RestMethod -Uri "$Endpoint/v1/chat/completions" -Method Post `
                 -ContentType 'application/json' -Body $body
            $m = [regex]::Match($r.choices[0].message.content, '\{[\s\S]*\}')
            if (-not $m.Success) { throw 'no JSON object in reply' }
            $o = $m.Value | ConvertFrom-Json
            if (-not $valid.ContainsKey([string]$o.primary)) { throw "invalid primary '$($o.primary)'" }
            $o | Add-Member -NotePropertyName file -NotePropertyValue $j.source.file -Force
            $o | ConvertTo-Json -Compress | Add-Content $Out
            $done++; $ok = $true
            if ($done % 10 -eq 0) { Write-Host "  $done classified..." }
        } catch {
            if ($attempt -eq 2) {
                $fail++
                Write-Host ("FAILED {0}: {1}" -f $j.source.file, $_.Exception.Message) -ForegroundColor Yellow
            }
        }
    }
}

"done=$done skipped=$skip failed=$fail"