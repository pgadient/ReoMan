#!/bin/bash
# ReoMan for macOS: unblocks the app once, offers to move it to Applications,
# then starts it.
# Works from Terminal with "bash install.command", even while macOS still blocks this file.
cd "$(dirname "$0")" || exit 1

APP="ReoMan.app"
if [ ! -d "$APP" ]; then
	echo "$APP fehlt in diesem Ordner: $PWD"
	echo "Zuerst das ganze Archiv entpacken, dann dieses Skript darin starten."
	exit 1
fi

# The download "quarantine" flag is what makes macOS refuse the unsigned app.
xattr -dr com.apple.quarantine . 2>/dev/null
chmod +x "$APP/Contents/MacOS/reoman" install.command

TARGET="$PWD/$APP"
if [ -t 0 ]; then
	printf "ReoMan in den Ordner Programme verschieben? [J/n] "
	read -r answer
	case "$answer" in
	[Nn]*) ;;
	*)
		rm -rf "/Applications/$APP"
		if cp -R "$APP" /Applications/ 2>/dev/null; then
			xattr -dr com.apple.quarantine "/Applications/$APP" 2>/dev/null
			TARGET="/Applications/$APP"
		else
			echo "Kopieren nach Programme ging nicht, ReoMan startet von hier."
		fi
		;;
	esac
fi

echo "ReoMan startet und öffnet die Webseite im Browser."
echo "Einstellungen und Logs: ~/Library/Application Support/ReoMan"
open "$TARGET"
