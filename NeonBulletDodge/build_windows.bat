@echo off
setlocal
cd /d "%~dp0"
set GOOS=windows
set GOARCH=amd64
go build -trimpath -ldflags "-s -w -H=windowsgui" -o NeonBulletDodge.exe .
if errorlevel 1 (
  echo Build failed.
  pause
  exit /b 1
)
echo Built: NeonBulletDodge.exe
pause
