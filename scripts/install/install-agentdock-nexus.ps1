param(
  [string] $Base = 'http://100.89.35.126:8931',
  [string] $Endpoint = 'https://nexusdock.dwsycode.workers.dev',
  [string] $Root = (Join-Path $env:LOCALAPPDATA 'AgentDock-Portable')
)
$ErrorActionPreference = 'Stop'
function Say($m) { Write-Host "[agentdock] $m" }

Write-Host ''
Write-Host '===== AgentDock 安装 + 配对 NexusDock ====='

# 0) Web 控制台的注意点：internal/httpx/dashboard/dist 是 go:embed 的构建产物、
#    不入库，打包前必须先跑 packaging/macos/build-dashboard.sh，否则 Core 里没有
#    控制台，访问 /dashboard/ 会 404。脚本启动 Core 后会实测一次。
$arch = $env:PROCESSOR_ARCHITECTURE
if ($env:PROCESSOR_ARCHITEW6432) { $arch = $env:PROCESSOR_ARCHITEW6432 }
if ($arch -eq 'ARM64') { $zipName='AgentDock-portable-win-arm64.zip'; $expect='155be8d3d5988d6a34744418103167f8874a759d482e1d87ab93da8274c0d545' }
elseif ($arch -in @('AMD64','X64')) { $zipName='AgentDock-portable-win64.zip'; $expect='93c5f1fb9f413248d5694b9b2198a534f20ec46f9e5d857ae969e58f198110ae' }
else { throw "不支持的 CPU 架构: $arch" }
Say "架构 $arch -> $zipName"

# 2) 下载 + SHA256
$zip = Join-Path $env:TEMP $zipName
$url = "$Base/$zipName"
Say "下载 $url"
if (Test-Path -LiteralPath $zip) { Remove-Item -LiteralPath $zip -Force }
Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $zip
if ((Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLower() -ne $expect) { throw 'SHA256 校验失败' }
Say '校验通过'

# 3) 解压
New-Item -ItemType Directory -Force -Path $Root | Out-Null
Expand-Archive -LiteralPath $zip -DestinationPath $Root -Force
$core = Join-Path $Root 'bin\agentdock.exe'
if (-not (Test-Path -LiteralPath $core)) { throw "找不到 $core" }
Say "已解压到 $Root"

# 4) 启动 Core（托盘失败不算失败，只要 Core 健康）
$env:AGENTDOCK_RUNTIME_ROOT = $Root
$env:AGENTDOCK_HOME = Join-Path $Root 'data'
Say '启动 Core'
try { & (Join-Path $Root 'portable.ps1') -Action start | Out-Null } catch { Say ('portable.ps1 返回: ' + $_.Exception.Message) }

$rtPath = Join-Path $Root 'runtime.json'
if (-not (Test-Path -LiteralPath $rtPath)) { throw 'runtime.json 未生成，Core 启动失败' }
$rt = Get-Content -LiteralPath $rtPath -Raw | ConvertFrom-Json
$health = "http://127.0.0.1:$($rt.port)/healthz"
$up = $false
for ($i=0; $i -lt 30; $i++) {
  try { Invoke-WebRequest -UseBasicParsing -Uri $health -TimeoutSec 2 | Out-Null; $up = $true; break } catch { Start-Sleep -Seconds 1 }
}
if (-not $up) { throw "Core 健康检查失败: $health（见 $Root\data\logs）" }
Say "Core 健康，端口 $($rt.port)，数据目录 $($rt.agentdock_home)"

# 4a) 开机自启用「wscript 垫片」而不是直接跑 powershell。
#     powershell.exe 是控制台子系统程序，计划任务跑它必然弹一个控制台窗口；
#     -WindowStyle Hidden 只是隐藏窗口内容，不阻止窗口创建。
#     改成 wscript.exe（GUI 子系统，永不创建控制台）拉起 supervisor，
#     Run(..., 0, True) 的 True 让任务保持 Running 且整棵进程树完整。
function Install-Supervisor {
  param([string] $InstallRoot)
  $src = Join-Path $PSScriptRoot 'windows-supervisor'
  if (-not (Test-Path -LiteralPath $src)) { Say '缺少 windows-supervisor 模板，跳过自启配置'; return }

  $ps1 = Get-Content -LiteralPath (Join-Path $src 'start-agentdock.ps1') -Raw
  $vbs = Get-Content -LiteralPath (Join-Path $src 'start-agentdock.vbs') -Raw
  $ps1 = $ps1 -replace '@@INSTALL_ROOT@@', $InstallRoot
  $vbs = $vbs -replace '@@INSTALL_ROOT@@', $InstallRoot
  Set-Content -LiteralPath (Join-Path $InstallRoot 'start-agentdock.ps1') -Value $ps1 -Encoding utf8
  Set-Content -LiteralPath (Join-Path $InstallRoot 'start-agentdock.vbs') -Value $vbs -Encoding ascii

  $vbsPath = Join-Path $InstallRoot 'start-agentdock.vbs'
  $action = New-ScheduledTaskAction -Execute 'wscript.exe' -Argument ('"' + $vbsPath + '"') -WorkingDirectory $InstallRoot
  if (Get-ScheduledTask -TaskName 'AgentDock' -ErrorAction SilentlyContinue) {
    Set-ScheduledTask -TaskName 'AgentDock' -Action $action | Out-Null
    Say '已把计划任务 AgentDock 的动作改为 wscript 启动（不再弹控制台窗口）'
  } else {
    Say '未找到计划任务 AgentDock，跳过（便携版本身不注册计划任务）'
  }
}
Install-Supervisor -InstallRoot $Root

# 4b) 控制台认证 token。便携包的 agentdock.env 默认没有 AGENTDOCK_AUTH_TOKEN，
#     而 /dashboard/api/* 在 token 为空时直接回 503 AUTH_TOKEN_REQUIRED，
#     页面能打开但数据全空——必须补一个，否则控制台等于不可用。
$envFile = Join-Path $Root 'agentdock.env'
$envText = if (Test-Path -LiteralPath $envFile) { Get-Content -LiteralPath $envFile -Raw } else { '' }
if ($envText -notmatch '(?m)^\s*AGENTDOCK_AUTH_TOKEN\s*=') {
  $bytes = New-Object 'byte[]' 32
  [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
  $token = ($bytes | ForEach-Object { $_.ToString('x2') }) -join ''
  New-Item -ItemType File -Force -Path $envFile | Out-Null
  Add-Content -LiteralPath $envFile -Value "AGENTDOCK_AUTH_TOKEN=$token" -Encoding utf8
  Say '已生成 AGENTDOCK_AUTH_TOKEN（控制台认证）'
  & $core service restart --runtime-root $Root | Out-Null
  if ($LASTEXITCODE -ne 0) { throw '重启 Core 使 token 生效失败' }
  Start-Sleep -Seconds 3
} else {
  Say 'AGENTDOCK_AUTH_TOKEN 已存在，保留'
  $token = ($envText -split "`n" | Where-Object { $_ -match '^\s*AGENTDOCK_AUTH_TOKEN\s*=' } | Select-Object -First 1) -replace '^\s*AGENTDOCK_AUTH_TOKEN\s*=', ''
  $token = $token.Trim().Trim("'`"")
}

# 4c) 实测 Web 控制台：页面必须 200，且带 token 的 /dashboard/api/status 必须 ok。
#     缺 go:embed 产物时页面 404，缺 token 时 API 回 503，这两种都当场报出来。
$dash = "http://127.0.0.1:$($rt.port)/dashboard/"
try {
  $page = Invoke-WebRequest -UseBasicParsing -Uri $dash -TimeoutSec 5
  if ($page.StatusCode -ne 200) { throw "HTTP $($page.StatusCode)" }
} catch {
  throw "Web 控制台不可用（$dash）：$($_.Exception.Message)。Core 很可能没嵌入 dashboard 产物——打包前需跑 packaging/macos/build-dashboard.sh。"
}
try {
  $api = Invoke-RestMethod -Uri ($dash + 'api/status') -Headers @{ Authorization = "Bearer $token" } -TimeoutSec 10
  if (-not $api.ok) { throw "api 返回 ok=false: $($api | ConvertTo-Json -Compress)" }
  Say "Web 控制台可用（$($api.tool_count) 个工具）"
} catch {
  throw "Web 控制台 API 不可用：$($_.Exception.Message)"
}

# 5) 现取配对码 → 配对
Say "申请配对码 $Base/pair-code"
$mint = Invoke-RestMethod -Uri "$Base/pair-code" -TimeoutSec 30
if (-not $mint.ok) { throw "配对码申请失败: $($mint | ConvertTo-Json -Compress)" }
Say "配对 $Endpoint"
& $core nexus pair --endpoint $Endpoint --code $mint.pairing.code --agentdock-home $rt.agentdock_home --runtime-root $Root --no-restart
if ($LASTEXITCODE -ne 0) { throw '配对失败' }

# 6) 等 Nexus 连接
$ok = $false
for ($i=0; $i -lt 20; $i++) {
  Start-Sleep -Seconds 2
  try { $s = & $core service status --runtime-root $Root | ConvertFrom-Json } catch { continue }
  if ($s.nexus_connected) { $ok = $true; break }
}

$st = & $core nexus status --agentdock-home $rt.agentdock_home --runtime-root $Root --json | ConvertFrom-Json
Write-Host ''
Write-Host '===== 结果 ====='
Say ('node_id    = ' + $st.node_id)
Say ('Nexus 连接 = ' + $(if ($ok) { '已连上' } else { '未连上（看 data\logs）' }))
Say ('仪表盘     = http://127.0.0.1:' + $rt.port + '/dashboard/')
Say ('控制台 token= ' + (Join-Path $Root 'agentdock.env') + ' 里的 AGENTDOCK_AUTH_TOKEN')
Say ('安装目录   = ' + $Root)
Write-Host '================'
