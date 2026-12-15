@echo off
setlocal
cd /d "%~dp0"
if not exist "config.json" (
  ".\lazy-mcp.exe" init --config ".\config.json"
  if errorlevel 1 goto failure
)
".\lazy-mcp.exe" check --config ".\config.json"
if errorlevel 1 goto failure
echo.
echo Standard MCP client JSON
".\lazy-mcp.exe" client --config ".\config.json"
if errorlevel 1 goto failure
echo.
echo Codex TOML
".\lazy-mcp.exe" client --format codex --config ".\config.json"
if errorlevel 1 goto failure
echo.
echo No client settings were changed. Merge one snippet into your client.
if /i not "%~1"=="--no-pause" pause
exit /b 0
:failure
echo Check config.json and see README.md for details.
if /i not "%~1"=="--no-pause" pause
exit /b 1
