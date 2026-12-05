param([string]$RuntimeDir = 'portable\runtime', [string]$OutputDir = 'dist\portable')
$ErrorActionPreference='Stop'
Set-Location -LiteralPath $PSScriptRoot
$compiler=Get-Command go -ErrorAction SilentlyContinue
if ($compiler) {$go=$compiler.Source} elseif (Test-Path '.build\go\bin\go.exe') {$go=Join-Path $PWD '.build\go\bin\go.exe'} else {throw '构建需要 Go 1.23+；运行发行版无需 Go。'}
if (!(Test-Path -LiteralPath (Join-Path $RuntimeDir 'libmpv-2.dll'))) {throw '请用 -RuntimeDir 指定便携发行包中的 runtime 目录；原生库不存入源码仓库。'}
New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
& $go build -trimpath -ldflags '-H windowsgui -s -w' -o (Join-Path $OutputDir 'VideoToMarkdown.exe') .
if ($LASTEXITCODE -ne 0) {throw '构建失败'}
Copy-Item -LiteralPath $RuntimeDir -Destination (Join-Path $OutputDir 'runtime') -Recurse -Force
foreach($file in @('README.md','README.en.md','AGENT_CLI.md','MODELS.md','Prepare-Model.ps1','LICENSE')) {Copy-Item -LiteralPath $file -Destination (Join-Path $OutputDir $file) -Force}
New-Item -ItemType Directory -Force -Path (Join-Path $OutputDir 'models') | Out-Null
Copy-Item -LiteralPath MODELS.md -Destination (Join-Path $OutputDir 'models\README.md') -Force
$licenseDir=if(Test-Path 'portable\licenses'){'portable\licenses'}else{'licenses'}
if(Test-Path -LiteralPath $licenseDir){Copy-Item -LiteralPath $licenseDir -Destination (Join-Path $OutputDir 'licenses') -Recurse -Force}

Copy-Item -LiteralPath 'docs' -Destination (Join-Path $OutputDir 'docs') -Recurse -Force
