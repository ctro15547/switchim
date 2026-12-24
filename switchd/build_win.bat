@echo off
rem Build the Windows binaries: the CLI daemon and the tray app.
rem Equivalent of build_app.sh (macOS). Output lands in dist\.
setlocal
cd /d "%~dp0"

go build -trimpath -ldflags "-s -w" -o dist\switchd.exe ./cmd/switchd
if errorlevel 1 goto :fail
rem -H windowsgui: tray app must not pop a console window on double-click.
rem The vim-im.exe shim copies this binary and is invoked with piped
rem stdout (VSCodeVim child_process), which works fine without a console.
go build -trimpath -ldflags "-s -w -H windowsgui" -o dist\switchim.exe ./cmd/switchim
if errorlevel 1 goto :fail

echo Build OK: dist\switchd.exe (CLI) + dist\switchim.exe (tray app)
exit /b 0

:fail
echo Build FAILED
exit /b 1
