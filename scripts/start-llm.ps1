$path = "C:\Users\Barbara\docker\stt\scripts\start-llm.ps1"
$content = @'
# Starts the local llama.cpp server for the Phase 3 summariser.
# - --parallel 1 gives the single request the full 8192-token context.
# - --port 18432 avoids standard HTTP proxy ports (8080) that endpoint
#   security software resets after 30s of prefill silence.
param(
    [string]$Model = 'C:\models\Qwen2.5-3B-Instruct-Q4_K_M.gguf',
    [int]$Port     = 18432,
    [int]$Ctx      = 8192,
    [int]$Threads  = 5
)

& "C:\Tools\llama\llama-server.exe" `
    --model $Model `
    --host 127.0.0.1 --port $Port `
    --ctx-size $Ctx --parallel 1 `
    --threads $Threads --seed 42
'@
[IO.File]::WriteAllText($path, $content, (New-Object System.Text.UTF8Encoding($false)))
