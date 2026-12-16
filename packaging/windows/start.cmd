@echo off
rem One-click start for the Windows Sovereign bundle.
rem
rem The operator API is headless and uses SQLite: no Node.js, Go toolchain, or
rem external database is required. The Wails desktop client is the console.
setlocal EnableExtensions
chcp 65001 >nul
title Sovereign
cd /d "%~dp0"

if not exist "sovereign-server.exe" (
    echo [x] sovereign-server.exe is missing next to this script.
    echo     Unpack the whole archive and run start.cmd from inside it.
    pause
    exit /b 1
)

if not exist "config.yaml" (
    if not exist "config.example.yaml" (
        echo [x] config.yaml is missing and config.example.yaml cannot create one.
        echo     Re-download the archive; it must contain config.example.yaml.
        pause
        exit /b 1
    )
    echo [*] First run: creating config.yaml from config.example.yaml
    copy /y "config.example.yaml" "config.yaml" >nul
)

echo.
echo   Sovereign is starting.
echo   Database : SQLite (data\db\sovereign.db)
echo   API      : https://127.0.0.1:8000/   (self-signed certificate)
echo   Desktop  : connect the Windows Wails client; the server prints the first-boot password.
echo.

rem Start the headless Teamserver (the Windows desktop client is the console).

"sovereign-server.exe" -config config.yaml
set "exitcode=%ERRORLEVEL%"

echo.
echo Sovereign exited with code %exitcode%.
pause
exit /b %exitcode%
