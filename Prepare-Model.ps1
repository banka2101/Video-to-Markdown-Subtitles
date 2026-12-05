param([ValidateSet('1.7B', '0.6B')][string]$Model = '1.7B', [ValidateSet('GPU', 'CPU')][string]$Backend = 'GPU')
$ErrorActionPreference = 'Stop'
# CPU and GPU use the same files. Backend is retained only for older script calls.
    $modelDir = Join-Path $PSScriptRoot 'models\qwen3-asr-gpu'
    $files = @(
        @{Name='Qwen3-ASR-1.7B-Q8_0.gguf'; Remote='Qwen3-ASR-1.7B-Q8_0.gguf'; Hash='CD5F5CE9D7C9C03FF47D54D7F2726E63A39E61E3001640C5D08B6E4D3AED1E6D'}
        @{Name='mmproj-Qwen3-ASR-1.7B-BF16.gguf'; Remote='mmproj-Qwen3-ASR-1.7B-BF16.gguf'; Hash='BCCE9CC8214AA8B853E379DF109F9C809D65857E2F20E26603D600A89F0E0EC2'}
    )
    $endpoint = 'https://modelscope.cn/api/v1/models/ggml-org/Qwen3-ASR-1.7B-GGUF/repo?Revision=c805fd550277559eeecac313c16f1724c6152122&FilePath='
    if ($Model -eq '0.6B') {
        $modelDir=Join-Path $PSScriptRoot 'models\qwen3-asr-0.6b-gpu'
        $files=@(
            @{Name='Qwen3-ASR-0.6B-Q8_0.gguf'; Remote='Qwen3-ASR-0.6B-Q8_0.gguf'; Hash='05C9E10CECB37F6FC0CAC0E786195DBA82F12C15021F0B8A09473DBF3B6F090D'}
            @{Name='mmproj-Qwen3-ASR-0.6B-BF16.gguf'; Remote='mmproj-Qwen3-ASR-0.6B-BF16.gguf'; Hash='64B9F36D7696EF6BAB23C57350B96EAF076B0BFAC10E1D431C160F5E0BE66407'}
        )
        $endpoint='https://modelscope.cn/api/v1/models/ggml-org/Qwen3-ASR-0.6B-GGUF/repo?Revision=master&FilePath='
    }
    foreach ($file in $files) {
        $destination = Join-Path $modelDir $file.Name
        New-Item -ItemType Directory -Force -Path (Split-Path -Parent $destination) | Out-Null
        if ((Test-Path -LiteralPath $destination) -and (Get-FileHash -LiteralPath $destination).Hash -eq $file.Hash) {
            continue
        }
        $partial = $destination + '.part'
        if (!(Test-Path -LiteralPath $partial) -or (Get-FileHash -LiteralPath $partial).Hash -ne $file.Hash) {
            $url = $endpoint + [uri]::EscapeDataString($file.Remote)
            Write-Host ('下载 ' + $file.Name)
            & curl.exe -fL -C - --retry 2 --connect-timeout 20 $url -o $partial
            if ($LASTEXITCODE -ne 0) { throw '下载中断。再次运行可以续传。' }
        }
        if ((Get-FileHash -LiteralPath $partial).Hash -ne $file.Hash) {
            throw ('校验失败，请检查下载文件：' + $partial)
        }
        Move-Item -LiteralPath $partial -Destination $destination -Force
    }
Write-Host ('Qwen3-ASR ' + $Model + ' 模型已就绪；GGUF 权重可在软件内选择自动、GPU 或 CPU。')
