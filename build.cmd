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
go run scripts/licenses.go || goto :fail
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
call :macpkg reoman-mac-apple macos-arm64 || goto :fail
call :macpkg reoman-mac-intel macos-x64   || goto :fail

popd
rmdir "%WORK%"
>"%SRC%\VERSION" echo %VER%
echo Fertig: ReoMan %VER% in %SRC%\dist
exit /b 0

:build
set GOOS=%1
set GOARCH=%2
set GOARM=%~3
rem Windows: a GUI program, so the tray icon and the service start without a console
rem window; started by hand it opens its console itself (console_windows.go)
set "GUI="
if "%1"=="windows" set "GUI=-H=windowsgui"
echo -^> dist\%4
go build -trimpath -ldflags "-s -w %GUI% -X main.version=%VER%" -o dist\%4 . || exit /b 1
copy /y dist\%4 "dist\release\ReoMan-%VER%-%5" >nul
exit /b %errorlevel%

rem Mac: a folder "ReoMan" with ReoMan.app (program, icon, Info.plist), install.command
rem and README-macos.txt as .tar.gz. tar takes the file modes from an mtree list, so
rem the program and the script stay executable.
:macpkg
echo -^> dist\release\ReoMan-%VER%-%2.tar.gz
set "MT=dist\mac-%2.mtree"
set "A=ReoMan/ReoMan.app/Contents"
powershell -NoProfile -Command "[IO.File]::WriteAllText('dist\Info.plist', [IO.File]::ReadAllText('packaging\macos\Info.plist').Replace('@VERSION@', '%VER%'))" || exit /b 1
>"%MT%" echo #mtree
>>"%MT%" echo ReoMan type=dir mode=0755 uid=0 gid=0
>>"%MT%" echo ReoMan/ReoMan.app type=dir mode=0755 uid=0 gid=0
>>"%MT%" echo %A% type=dir mode=0755 uid=0 gid=0
>>"%MT%" echo %A%/MacOS type=dir mode=0755 uid=0 gid=0
>>"%MT%" echo %A%/Resources type=dir mode=0755 uid=0 gid=0
>>"%MT%" echo %A%/Info.plist type=file mode=0644 uid=0 gid=0 contents=dist/Info.plist
>>"%MT%" echo %A%/MacOS/reoman type=file mode=0755 uid=0 gid=0 contents=dist/%1
>>"%MT%" echo %A%/Resources/reoman.icns type=file mode=0644 uid=0 gid=0 contents=packaging/macos/reoman.icns
>>"%MT%" echo ReoMan/install.command type=file mode=0755 uid=0 gid=0 contents=packaging/macos/install.command
>>"%MT%" echo ReoMan/README-macos.txt type=file mode=0644 uid=0 gid=0 contents=packaging/macos/README-macos.txt
tar -czf "dist\release\ReoMan-%VER%-%2.tar.gz" "@%MT%" || exit /b 1
del "%MT%" "dist\Info.plist" "dist\release\ReoMan-%VER%-%2"
exit /b 0

:fail
popd
rmdir "%WORK%"
echo BUILD FEHLGESCHLAGEN
exit /b 1
