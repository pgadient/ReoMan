ReoMan for macOS
================

ReoMan is not signed with an Apple Developer certificate. That's why macOS blocks it on the
first start, with a message like

    "ReoMan" cannot be opened because Apple cannot check it for malicious software.

or

    "ReoMan" is damaged and can't be opened.

Nothing is damaged. Gatekeeper shows this message for every downloaded program with a
"quarantine" mark that has no Apple signature. It doesn't tell unsigned and broken apart.


Quick start (recommended)
-------------------------

1. Unpack the archive (double-click). This creates a folder "ReoMan" with ReoMan.app.
2. Open Terminal and run once:

       bash ~/Downloads/ReoMan/install.command

   (Adjust the path if the folder is somewhere else. You can also drag install.command into
   the Terminal window instead of typing the path.)

The script removes the quarantine mark, offers to move ReoMan to the "Applications" folder, and
starts it. Gatekeeper never blocks a script started with "bash …", even while the file itself is
still in quarantine. Double-clicking install.command in Finder works too; if a warning about an
"unidentified developer" appears, just use the bash line above.

After that you start ReoMan like any program (Applications, Launchpad, Spotlight).


First start
-----------

ReoMan has no window of its own and no icon in the Dock: the web page is the window.

- ReoMan opens the web page in the browser on every start. On the very first start it asks for
  a password for the web page (at least 6 characters).
- From phone and tablet: http://<IP of the Mac>:8080

Settings (config.json) and logs are in

    ~/Library/Application Support/ReoMan

In Finder: Go → Go to Folder … and enter the path above.

To quit: Activity Monitor → "reoman" → Quit.


By hand
-------

    cd ~/Downloads/ReoMan
    xattr -dr com.apple.quarantine .        # <-- this step lifts the block
    open ReoMan.app

Important: unpacking (with tar in Terminal or by double-click in Finder) does NOT remove the
quarantine mark. macOS carries it over from the downloaded archive to the unpacked files. Only
the xattr line lifts the block, which is exactly what install.command does.

From macOS 15 (Sequoia) on, "right-click → Open" no longer works. Instead:
System Settings → Privacy & Security → at the very bottom "Open Anyway", after the first start
attempt was blocked.


Start in the background when signing in
---------------------------------------

In ReoMan turn on ⚙ → Program → "Start with the computer". ReoMan then starts by itself every
time you sign in to the Mac, without opening the browser. Turn it off in the same place.
If you move ReoMan.app afterwards, turn the switch off and on once.


Firewall
--------

If the macOS firewall is on, macOS asks on the first start whether ReoMan may accept incoming
connections. Choose "Allow", otherwise phone and tablet can't reach ReoMan.


Sound on a locked phone
-----------------------

The "Sound only" mode needs ffmpeg:

    brew install ffmpeg


Updates
-------

On the Mac ReoMan only shows that there is a new version. Download the new version, quit
ReoMan, replace ReoMan.app and run install.command again. The settings in Application Support
stay as they are.


Check the download (optional)
-----------------------------

A broken download leads to the same "damaged" message. To check that the archive is complete:

    tar -tzf ReoMan-*-macos-*.tar.gz >/dev/null && echo "archive is complete"

The SHA-256 checksums of all files are in the release in SHA256SUMS.txt:

    shasum -a 256 ReoMan-*-macos-*.tar.gz


Why not signed?
---------------

Signing needs a paid Apple Developer account, and for notarization every build is uploaded to
Apple. Until then, removing the quarantine mark (install.command or the xattr line above) is the
whole workaround.
