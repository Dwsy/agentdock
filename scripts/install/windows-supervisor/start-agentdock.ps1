# AgentDock supervisor for the portable install.
#
# Launched by Task Scheduler through start-agentdock.vbs (wscript.exe), never
# directly: powershell.exe is a console-subsystem binary, so a task action that
# runs it shows a console window even with -WindowStyle Hidden.
#
# Responsibilities:
#   1. Waits until the local proxy port is listening (Nexus needs it to leave).
#   2. Starts the tray in interactive sessions only.
#   3. Keeps Core alive and re-launches it until it reports nexus_connected.
#
# @@INSTALL_ROOT@@ is replaced with the install root by install-agentdock-nexus.ps1.
$ErrorActionPreference = 'SilentlyContinue'

$Root = '@@INSTALL_ROOT@@'
$Core = Join-Path $Root 'bin\agentdock.exe'
$Tray = Join-Path $Root 'bin\agentdock-tray.exe'
$EnvFile = Join-Path $Root 'agentdock.env'
$Port = 18765

$env:AGENTDOCK_ENV_FILE = $EnvFile
$env:AGENTDOCK_RUNTIME_ROOT = $Root
$env:AGENTDOCK_HOME = Join-Path $Root 'data'
$env:AGENTDOCK_DEFAULT_DIR = Join-Path $Root 'workspace'

function Test-Proxy {
    return [bool](Get-NetTCPConnection -LocalPort 7897 -State Listen -ErrorAction SilentlyContinue)
}

function Test-Connected {
    try {
        $raw = & $Core service status --runtime-root $Root 2>$null
        if (-not $raw) { return $false }
        return [bool](($raw | ConvertFrom-Json).nexus_connected)
    } catch { return $false }
}

# Tray only makes sense in an interactive session (boot tasks run in session 0).
if ([Environment]::UserInteractive) {
    if (-not (Get-Process -Name 'agentdock-tray' -ErrorAction SilentlyContinue)) {
        Start-Process -FilePath $Tray -ArgumentList '--background' -WorkingDirectory $Root
    }
}

while ($true) {
    if (-not (Test-Proxy)) { Start-Sleep -Seconds 10; continue }

    # -WindowStyle Hidden keeps the child from flashing its own console; Core is
    # a GUI-subsystem binary so this is belt-and-braces.
    $proc = Start-Process -FilePath $Core -ArgumentList @('-env-file', $EnvFile, '-port', "$Port") `
        -WorkingDirectory $Root -WindowStyle Hidden -PassThru

    $online = $false
    for ($i = 0; $i -lt 30; $i++) {
        Start-Sleep -Seconds 10
        if ($proc.HasExited) { break }
        if (Test-Connected) { $online = $true; break }
    }

    if ($online) {
        $proc.WaitForExit()
    } else {
        if (-not $proc.HasExited) { try { $proc.Kill() } catch { } }
    }
    Start-Sleep -Seconds 5
}
