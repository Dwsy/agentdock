' AgentDock supervisor shim (portable install).
'
' Why this file exists: "-WindowStyle Hidden" on powershell.exe does NOT
' suppress a console window created by Task Scheduler. Launching the long-lived
' supervisor through wscript.exe (a GUI-subsystem host) is what actually keeps
' the desktop free of a dangling console window.
'
' - Run(..., 0, True): window style 0 = hidden, True = wait. Waiting keeps the
'   scheduled task in "Running" state and the whole process tree
'   (wscript -> powershell -> agentdock) intact until the supervisor exits.
' - The script path is hard-coded on purpose: the scheduled action passes no
'   arguments, so relying on WScript.Arguments(0) silently fails.
'
' @@INSTALL_ROOT@@ is replaced with the install root by install-agentdock-nexus.ps1.
Dim shell
Set shell = CreateObject("WScript.Shell")
shell.Run "powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File ""@@INSTALL_ROOT@@\start-agentdock.ps1""", 0, True
