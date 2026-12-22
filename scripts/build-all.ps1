$root   = Split-Path -Parent $PSScriptRoot
$sttDir = "C:\Users\Barbara\labri_audio_files\stt"
$targets = @(
    @{ src = '.\cmd\sttpack';     out = (Join-Path $sttDir 'sttpack.exe') },
    @{ src = '.\cmd\summarise';   out = (Join-Path $sttDir 'summarise.exe') },
    @{ src = '.\cmd\transcriber'; out = (Join-Path $sttDir 'transcriber.exe') }
)
Push-Location $root
try {
    foreach ($t in $targets) {
        & go build -ldflags "-s -w" -o $t.out $t.src
        if ($LASTEXITCODE -ne 0) { throw "build failed: $($t.src)" }
        "{0,-18} {1,12:N0} bytes" -f (Split-Path -Leaf $t.out), (Get-Item $t.out).Length
    }
} finally {
    Pop-Location
}
