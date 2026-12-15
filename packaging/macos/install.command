#!/bin/bash
# ReoMan for macOS: unblocks the app once, offers to move it to Applications,
# then starts it.
# Works from Terminal with "bash install.command", even while macOS still blocks this file.
cd "$(dirname "$0")" || exit 1

APP="ReoMan.app"
if [ ! -d "$APP" ]; then
	echo "$APP is missing in this folder: $PWD"
	echo "Unpack the whole archive first, then start this script in it."
	exit 1
fi

# The download "quarantine" flag is what makes macOS refuse the unsigned app.
xattr -dr com.apple.quarantine . 2>/dev/null
chmod +x "$APP/Contents/MacOS/reoman" install.command

TARGET="$PWD/$APP"
if [ -t 0 ]; then
	printf "Move ReoMan to the Applications folder? [Y/n] "
	read -r answer
	case "$answer" in
	[Nn]*) ;;
	*)
		rm -rf "/Applications/$APP"
		if cp -R "$APP" /Applications/ 2>/dev/null; then
			xattr -dr com.apple.quarantine "/Applications/$APP" 2>/dev/null
			TARGET="/Applications/$APP"
		else
			echo "Copying to Applications did not work, ReoMan starts from here."
		fi
		;;
	esac
fi

echo "ReoMan starts and opens the web page in the browser."
echo "Settings and logs: ~/Library/Application Support/ReoMan"
open "$TARGET"
