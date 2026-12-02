# Runs one summarisation with safe argument passing, so flags cannot be mistyped.
param(
    [Parameter(Mandatory)][string]$Pack,
    [string]$Model  = 'qwen2.5-3b-instruct',
    [string]$Review = '',
    [int]$ChunkWords = 0,
    [switch]$Force
)

$a = @('-pack', $Pack, '-model', $Model)
if ($Review)     { $a += @('-review-out', $Review) }
if ($ChunkWords) { $a += @('-chunk-words', "$ChunkWords") }
if ($Force)      { $a += '-force' }

& "C:\Users\Barbara\docker\stt\dist\summarise.exe" @a
if ($LASTEXITCODE -ne 0) { throw "summarise failed with exit code $LASTEXITCODE" }