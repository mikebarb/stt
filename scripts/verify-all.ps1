param([string]$Dir = 'batch_run')
Set-StrictMode -Version Latest

$sttpackExe = Join-Path $PSScriptRoot 'sttpack.exe'
if (-not (Test-Path -LiteralPath $sttpackExe)) { throw "binary not found: $sttpackExe" }
if (-not (Test-Path -LiteralPath $Dir -PathType Container)) { throw "-Dir not found: $Dir" }

$bad = 0
$total = 0
Get-ChildItem -LiteralPath $Dir -Filter '*.stt.json' -File | ForEach-Object {
    $total++
    $r = (& $sttpackExe verify $_.FullName 2>&1) -join "`n"
    if ($r -notmatch 'internally consistent') {
        $bad++
        "FAIL $($_.Name)"
        $r -split "`n" | ForEach-Object { "    $_" }
    }
}
"verify complete: $total pack(s), $bad failure(s)"
