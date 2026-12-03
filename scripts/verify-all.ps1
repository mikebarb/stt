param([string]$Dir = "C:\Users\Barbara\labri_audio_files\stt\batch_run")
Set-StrictMode -Version Latest

$bad = 0
Get-ChildItem $Dir -Filter "*.stt.json" -File | ForEach-Object {
    $r = & ".\dist\sttpack.exe" verify $_.FullName 2>&1
    if (-not ($r -match "internally consistent")) {
        $bad++
        "FAIL $($_.Name)"
        $r | ForEach-Object { "    $_" }
    }
}
"verify complete: $bad failure(s)"
