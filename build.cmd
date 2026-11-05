@echo off
rem Builds reoman for all platforms into .\dist  (double-click or run "build.cmd")
rem Every build gets the next version (0.1.0, 0.1.1, ...); the last one is kept in VERSION.
rem dist\release\ holds the same programs under the names for a GitHub release.
setlocal

set "SRC=%~dp0"
set "SRC=%SRC:~0,-1%"

set "VER=0.1.0"
if not exist "%SRC%\VERSION" goto :haveversion
set /p OLD=<"%SRC%\VERSION"
for /f "tokens=1-3 delims=. " %%a in ("%OLD%") do (
  set "MAJ=%%a"
  set "MIN=%%b"
  set /a PAT=%%c+1
)
set "VER=%MAJ%.%MIN%.%PAT%"
:haveversion
echo ReoMan %VER%

rem go:embed cannot handle "[" "]" in the folder path, so build through a junction.
set "WORK=%TEMP%\reoman-build-%RANDOM%%RANDOM%"
mklink /J "%WORK%" "%SRC%" >nul || (echo mklink fehlgeschlagen & exit /b 1)
pushd "%WORK%"

set CGO_ENABLED=0
go vet ./... || goto :fail
go test ./... || goto :fail
if exist dist\release rmdir /s /q dist\release
mkdir dist\release

call :build windows amd64 ""  reoman-windows-amd64.exe win-x64.exe   || goto :fail
call :build windows arm64 ""  reoman-windows-arm64.exe win-arm64.exe || goto :fail
call :build darwin  amd64 ""  reoman-mac-intel         macos-x64     || goto :fail
call :build darwin  arm64 ""  reoman-mac-apple         macos-arm64   || goto :fail
call :build linux   amd64 ""  reoman-linux-amd64       linux-x86_64  || goto :fail
call :build linux   arm64 ""  reoman-linux-arm64       linux-aarch64 || goto :fail
call :build linux   arm   7   reoman-linux-armv7       linux-armv7   || goto :fail

popd
rmdir "%WORK%"
>"%SRC%\VERSION" echo %VER%
echo Fertig: ReoMan %VER% in %SRC%\dist
exit /b 0

:build
set GOOS=%1
set GOARCH=%2
set GOARM=%~3
echo -^> dist\%4
go build -trimpath -ldflags "-s -w -X main.version=%VER%" -o dist\%4 . || exit /b 1
copy /y dist\%4 "dist\release\ReoMan-%VER%-%5" >nul
exit /b %errorlevel%

:fail
popd
rmdir "%WORK%"
echo BUILD FEHLGESCHLAGEN
exit /b 1
