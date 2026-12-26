param(
    [string]$Dir      = 'C:\Users\Barbara\labri_audio_files\stt\finalised',
    [string]$Out      = 'C:\Users\Barbara\docker\stt\finalised\out\keywords-v1.jsonl',
    [string]$Endpoint = 'http://127.0.0.1:18432',
    [string]$Model    = 'qwen2.5-3b-instruct',
    [switch]$Force
)

New-Item -ItemType Directory -Force (Split-Path $Out) | Out-Null
if ($Force -and (Test-Path $Out)) { Remove-Item $Out }

$system = @"
You tag recorded lectures for a library catalogue.

Return JSON only, exactly this shape:
{"topics":["..."],"people":["..."],"works":["..."],"scripture":["..."]}

Rules:
- topics: 5 to 8 lower-case concept terms describing what the lecture is about. Use simple nouns or short noun phrases. Never include the speaker's own name.
- people: historical figures, authors, philosophers or artists discussed in the lecture. Not the speaker.
- works: books, films or musical works discussed.
- scripture: biblical books or passages discussed, e.g. "Acts 2", "1 Corinthians".
- Use only what the abstract states. Leave an array empty if nothing applies.
"@

$seen = @{}
if (Test-Path $Out) {
    Get-Content $Out | ForEach-Object {
        try { $seen[($_ | ConvertFrom-Json).file] = $true } catch {}
    }
}

$done = 0; $fail = 0
Get-ChildItem $Dir -Filter '*.stt.json' | ForEach-Object {
    $j = Get-Content $_.FullName -Raw | ConvertFrom-Json
    if (-not $j.summary.abstract) { return }
    if ($seen.ContainsKey($j.source.file)) { return }

    $body = @{
        model = $Model
        messages = @(
            @{ role = 'system'; content = $system },
            @{ role = 'user';   content = "Title: $($j.source.file)`n`nAbstract:`n$($j.summary.abstract)" }
        )
        temperature = 0.1; seed = 42; max_tokens = 300; stream = $false
    } | ConvertTo-Json -Depth 6

    for ($attempt = 1; $attempt -le 2; $attempt++) {
        try {
            $r = Invoke-RestMethod -Uri "$Endpoint/v1/chat/completions" -Method Post `
                 -ContentType 'application/json' -Body $body
            $m = [regex]::Match($r.choices[0].message.content, '\{[\s\S]*\}')
            if (-not $m.Success) { throw 'no JSON object' }
            $o = $m.Value | ConvertFrom-Json
            $o | Add-Member -NotePropertyName file -NotePropertyValue $j.source.file -Force
            $o | ConvertTo-Json -Compress -Depth 4 | Add-Content $Out
            $done++
            if ($done % 10 -eq 0) { Write-Host "  $done extracted..." }
            break
        } catch {
            if ($attempt -eq 2) { $fail++; Write-Host "FAILED $($j.source.file)" -ForegroundColor Yellow }
        }
    }
}
"done=$done failed=$fail"