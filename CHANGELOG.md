# Changelog

Newest version first. A version's section becomes the text of its GitHub release
(see `.github/workflows/release.yml`). Add a section `## <version>` before every release.

## 0.1.35

- Tray icon: "Quit ReoMan" stops the service and removes the icon, instead of "Hide icon".
  Starting ReoMan by hand starts a stopped service again.
- Updated libraries: gortsplib 5.7.1, mediacommon 2.10.1, pion/rtp 1.10.6, golang.org/x/sys 0.51.0.

## 0.1.34

- First start without editing files: the web page asks for its password. From another device
  (e.g. a Raspberry Pi without a screen) it needs the one-time setup code that ReoMan prints
  when it starts.
- Windows: tray icon that shows whether ReoMan is running, with open, restart and stop/start.
- README, changelog and release notes in English.

## 0.1.31

First public version.

- Watch and listen to several Reolink cameras at once in the browser, with volume and sound
  level per camera
- "Sound only" mode: the sound keeps playing while the phone is locked (needs ffmpeg)
- Find devices in the network and set them up right on the web page; passwords are only stored
  encrypted
- "Prevent camera standby" per camera, so battery cameras have a picture right away
- Stable with the Reolink NVR: connections to the same device are set up one after the other,
  and a camera without a picture no longer holds up the others
- Start with the computer: Windows service, Mac LaunchAgent, Linux systemd
- Program icons for Windows, Mac (ReoMan.app) and Linux (app menu)
- The tile view fits tablets
- Languages: German, Swiss German, English, French, Italian, Spanish, Portuguese
- Updates from GitHub: new versions are shown and installed with one click (Windows and Linux;
  Mac shows a note). Installing automatically can be turned on under ⚙ → Program, it is off by
  default.
