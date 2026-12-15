# ReoMan

Watch **and listen to** several Reolink cameras at once in the browser. The sound of all chosen
cameras plays mixed together. When a battery camera falls asleep, the page reconnects on its own.

*Independent open source project, not made by Reolink.*

![ReoMan with four cameras: picture and sound at once, the nursery is loud right now](docs/screenshot.png)

<sub>Demo picture with drawn example cameras.</sub>

[![Buy me a coffee](https://img.shields.io/badge/Ko--fi-buy%20me%20a%20coffee-FF5E5B?logo=ko-fi&logoColor=white)](https://ko-fi.com/pascalmontico)
[![AI-generated](https://img.shields.io/badge/code-AI--generated%20with%20Claude-D97757?logo=anthropic&logoColor=white)](#ai-generated)

- Picture and sound of all chosen cameras at once, with a volume per camera (up to 300 %)
- Sound level per camera: the frame glows red when it gets loud there, plus "loud X min ago"
- "Sound only" mode: a compact view without pictures. **The sound keeps playing when the phone is locked**
- Reconnects on its own when a stream breaks (Argus standby)
- Finds devices in the network and sets them up right on the web page, with a connection test
- Battery level and sleep state of battery cameras
- Always on per camera (☀ "Prevent camera standby"): keeps the camera awake even without viewers
- Update with one click on the web page, "Report bug" with logs (without passwords)
- One single program file, no cloud. Runs on Windows, Mac and Linux (Raspberry Pi too)
- Web page in German, Swiss German, English, French, Italian, Spanish and Portuguese

## 1. Prepare the NVR

In the Reolink app or client: **Settings → Network → Advanced → Server Settings** (called
"Port Settings" on some firmware): turn on **RTSP** and **HTTPS** (or HTTP).

Best create a separate user for ReoMan on the NVR (role "User", not admin) and use that one here.

## 2. Start

1. Download the file for your computer from [Releases](https://github.com/pgadient/ReoMan/releases/latest)
   and put it on the computer that should run ReoMan:

   | Computer | File |
   |---|---|
   | Windows PC | `ReoMan-<version>-win-x64.exe` |
   | Windows on ARM (e.g. Surface Pro X) | `ReoMan-<version>-win-arm64.exe` |
   | Mac with M1 or newer | `ReoMan-<version>-macos-arm64.tar.gz` |
   | Mac with Intel | `ReoMan-<version>-macos-x64.tar.gz` |
   | Linux PC / NAS | `ReoMan-<version>-linux-x86_64` |
   | Raspberry Pi 4/5 (64-bit) | `ReoMan-<version>-linux-aarch64` |
   | Older Raspberry Pi (32-bit) | `ReoMan-<version>-linux-armv7` |

   When you build it yourself (see below), the same programs are in `dist\`.

2. Start it. Windows asks once about the firewall: allow **"Private networks" only**.
3. On the first start the browser opens a page that asks for a password for the web page
   (Windows, Mac and Linux desktop). It is only stored as a hash. Nothing to edit in files.
   - Without a screen (e.g. Raspberry Pi, NAS): open `http://<IP of the computer>:8080` from
     another device. There the page also asks for the **setup code**, which ReoMan prints when
     it starts (in its window and in `server.log`, e.g. `ABCD-EFGH`). This way nobody else in
     the network can set the password before you.
4. After that, open `http://<IP of the computer>:8080` in a browser (phone, tablet, PC on the
   Wi-Fi) and sign in.
5. The **Devices** window opens by itself (later via ⚙):
   **🔍 Search the network** → **Use** on the NVR → enter user and password of the NVR →
   **Test connection** (shows e.g. "✓ Connected: RP-PN16 · 16 channels") → **Save**.
6. Under **📷 Cameras** pick the cameras you want, then turn on the **Sound** switch at the top.
   Sound starts off because browsers only allow sound after a tap.

On Linux, make the file executable once, e.g. `chmod +x ReoMan-*-linux-aarch64`.
On a Linux desktop (e.g. Ubuntu) ReoMan adds itself with its icon to the app menu when it starts
(`~/.local/share/applications/reoman.desktop`); from then on you can start it from there.

**Mac:** download `ReoMan-<version>-macos-arm64.tar.gz` (M1 and newer) or `…-macos-x64.tar.gz`
(Intel) from the release and unpack it. It contains `ReoMan.app`. ReoMan is not signed by Apple,
so macOS blocks the first start. Run `bash ~/Downloads/ReoMan/install.command` once in Terminal
(path of the unpacked folder): it lifts the block, moves ReoMan to "Applications" if you want,
and starts it. On the Mac the settings are in `~/Library/Application Support/ReoMan`. More in
[README-macos.txt](packaging/macos/README-macos.txt), which is in the archive too.

## Sound on a locked phone

Phones pause videos as soon as the screen is locked. That's why in **🎧 Sound only** mode the
server mixes the sound of all chosen cameras into **one** audio stream, like an internet radio.
iPhone and Android keep playing it with the screen locked, with controls on the lock screen.
If a camera is asleep, the stream simply goes on quietly until it sends sound again.

How: choose **Sound only** → turn on the **Sound** switch (it turns green) → lock the phone.

For this the server needs **ffmpeg** (free standard program for audio and video):

- Windows: `winget install Gyan.FFmpeg`
- Mac: `brew install ffmpeg`
- Raspberry Pi / Linux: `sudo apt install ffmpeg`

Or put `ffmpeg(.exe)` next to the ReoMan file, or enter its path at `"ffmpeg"` in `config.json`.
Without ffmpeg everything else works as usual, only the sound stops when the phone is locked.

## Configuration

Password, devices and "always on" are set on the web page and saved in `config.json`.
More options:

```json
{
  "listen": ":8080",
  "password": "...",
  "lan_only": true,
  "stream": "sub",
  "devices": [ { "host": "192.168.1.20", "user": "reoman", "password": "..." } ],
  "keep_alive": [ "192-168-1-20-ch5" ],
  "cameras": []
}
```

- `stream`: `"sub"` (small, H.264, recommended) or `"main"` (full resolution). The 4K cameras
  (P840) mostly send H.265 in the main stream, which not all browsers can play. For the overview
  `sub` is plenty.
- `cameras`: empty = all channels of all devices. If you only want certain cameras, or your own
  names:

  ```json
  "cameras": [
    { "name": "Nursery", "device": "192.168.1.20", "channel": 5 },
    { "name": "Garden", "device": "192.168.1.20", "channel": 1, "stream": "main" }
  ]
  ```

## Battery cameras (Argus)

Argus cameras fall asleep after a few minutes, even on a USB power supply. ReoMan notices
(after 4 seconds without a picture at the latest) and reconnects at once, which wakes the
camera up again. So now and then it may stall for a few seconds, then it goes on by itself.

- **Battery level** (🔋 / ⚡ charging / 🪫 below 20 %) and **💤 asleep** come every 5 minutes from
  the NVR's official Reolink interface.
- **☀ Prevent camera standby** (button at the bottom right of the tile) keeps the camera awake
  even without viewers. The picture is there at once, but the battery runs down fast. Only
  sensible on a power supply.

Neolink is not used on purpose: the NVR itself reports battery level and sleep state, and Neolink
can't force a real "never sleep" mode either. It also just keeps the stream open, exactly like
"Prevent camera standby" here.

### Reolink NVR

The NVR answers RTSP requests one after the other, and setting up a stream can take several
seconds, during which it also holds back the pictures of its other streams. ReoMan therefore
connects to the cameras of one device one at a time, doesn't count that waiting time as a broken
picture, and asks a channel that never sends a picture (e.g. an empty one) less and less often,
at most every 2 minutes.

## Language and look

The web page comes in German, Swiss German, English, French, Italian, Spanish and Portuguese.
Without a choice it follows the browser's language (de-CH → Swiss German). At the top right
(already on the sign-in page) you can fix it per device with the flag. Next to it you choose the
look: ◐ automatic (follows the system's light/dark mode), ☀ light or ☾ dark. The texts are in
`web/i18n.js`.

The switches show their state: **Sound** is a slide switch (green = on), "Video + sound" /
"Sound only" marks the chosen view, and on every tile ☀ "Prevent camera standby" or
☾ "Allow camera standby" shows whether the camera is kept awake.

## Version and updates

The version is shown at the bottom of the page and in the browser tab's title. When there is a
newer one, the button **Update to 0.x.y** appears at the top: one click, and ReoMan downloads the
new version, restarts and reloads the page. Under ⚙ → **Program** you can also check for updates
by hand.

- ReoMan looks on GitHub (`pgadient/ReoMan`) shortly after starting and then every 12 hours.
  A new version is only shown; it is installed with a click.
- **Installing automatically** is off by default, because new code then runs without asking.
  Turn it on under ⚙ → **Program** → "Install updates automatically". ReoMan then installs new
  versions as soon as nobody is watching or listening: it replaces its program file (same name)
  and restarts in the same window (as a service, the system restarts it). The switch is saved in
  `config.json` as `"auto_update"`.
- Checked: download only from GitHub over HTTPS (also after redirects), the SHA-256 checksum must
  match the one GitHub lists for the file, and it must be a complete program for this system.
  On purpose **without** a signing key of its own, so there is no key or certificate to look after.
- On the Mac ReoMan only shows that there is a new version (the file is not signed by Apple, so
  replace it by hand there).

## Start with the computer

Turn on ⚙ → **Program** → **Start with the computer**. ReoMan then runs in the background,
without an open window, and restarts by itself after a crash or an update.

| System | How | Starts |
|---|---|---|
| Windows | Windows service "ReoMan" | with the computer, also without anyone signed in |
| Mac | LaunchAgent (`~/Library/LaunchAgents/io.github.pgadient.reoman.plist`) | when signing in |
| Linux as root | systemd service `reoman.service` | with the computer |
| Linux as a user | systemd user service `reoman.service` | with the computer if "linger" is allowed, otherwise when signing in |

**Windows in detail:**

- When you turn it on, Windows asks **once on the computer** for administrator rights (also
  if the switch was pressed on the phone). Then the ReoMan window closes, the service takes over
  and the page reloads.
- The service runs with its own restricted account (`NT SERVICE\ReoMan`), **not** as
  administrator or SYSTEM. It only gets write access to the ReoMan folder (configuration, logs,
  updates), read access to the ffmpeg folder and the right to remove its own service.
- For this the device passwords are bound to **this computer** instead of the user account
  (`"dpapim:…"`, `"machine_secrets": true` in `config.json`), otherwise the service couldn't read
  them.
- Turning it off needs no administrator rights. ReoMan keeps running until the computer
  restarts. At the next normal start the passwords are bound to the user account again.
- **Tray icon:** while the service is set up, an icon in the taskbar's notification area shows
  whether ReoMan is running (blue = running, orange = starting or not answering, grey =
  stopped). A click opens the web page; the
  menu (right-click) has **Open in browser**, **Restart**, **Stop** / **Start** and **Quit ReoMan**
  (stops the service and removes the icon). These need administrator rights, so Windows asks.
  The icon appears at sign-in.
- Starting ReoMan by hand while the service is set up shows the tray icon and opens the web page;
  if the service was stopped (e.g. with "Quit ReoMan"), it starts it again first.
- By hand (as administrator): `ReoMan-<version>-win-x64.exe -service install` or
  `-service uninstall`.

## Security

- Use it in the home network only, **no port forwarding** in the router. When away, use a VPN to
  home (WireGuard, Tailscale). As an extra safeguard, `lan_only` blocks all access that doesn't
  come from a private network or VPN.
- The web page is password protected (5 wrong tries → locked for 10 minutes). The sign-in is
  kept for 30 days on the device. Changing the password signs out all devices.
- **No plain text passwords in `config.json`:**
  - The web page's password is only stored as a hash (PBKDF2-SHA256, 600 000 rounds).
    It is set on the first start (only from this computer or with the one-time setup code).
    To change it later, enter a new one at `"password"` in `config.json` and restart ReoMan.
    It is replaced by the hash right away again.
  - Device passwords are encrypted. On Windows with **DPAPI**, i.e. bound to the Windows user
    account on this computer (`"dpapi:…"`), as a Windows service to this computer
    (`"dpapim:…"`, see "Start with the computer"). On Mac/Linux with AES-256-GCM and a random key
    in `reoman.key` (`"aes:…"`).
  - An older `config.json` with plain text is converted automatically on the first start.
  - If the configuration is copied to another computer or user, the device passwords can't be
    read there. ReoMan says so under ⚙; enter them again there.
  - Limit: whoever is signed in as this user can start ReoMan, and ReoMan needs the passwords to
    connect. The encryption protects the file, not the account.
- Device passwords stay on the server and are never sent back to the browser.
- Devices can only be set up with addresses in the home network. Changes need a special header,
  so other web pages can't change anything in the browser's name.
- The network search doesn't sign in to any device. It only asks, without signing in, whether a
  device has a Reolink interface. That doesn't count as a failed try.
- Still, don't pass on `config.json`, `session.key` and `reoman.key`.
- The connection browser ↔ ReoMan is unencrypted in the home network (HTTP), like the NVR itself.
- Dependencies: only `gortsplib` / `mediacommon` (MediaMTX project) with their sub-libraries,
  checked through the Go checksum database (`go.sum`). Optionally ffmpeg for the background sound.
  No third-party code in the browser.

See also [SECURITY.md](SECURITY.md).

## Building it yourself

Install Go (`winget install GoLang.Go`), then in the folder:

- Windows: double-click `build.cmd`
- Mac/Linux: `sh build.sh`

All versions end up in `dist\`. Every build gets the next version (0.1.0, 0.1.1, …); the last one
is in `VERSION`.

Icons: the originals are in `assets/icons/`. After changing them:

- `python scripts/make_icons.py` (needs Pillow) creates the web page's icons in `web/icons/`
  (also used for the Linux app menu) and `packaging/macos/reoman.icns` for `ReoMan.app`.
- `python scripts/make_syso.py` (no extra packages) creates `rsrc_windows_*.syso`, the icon of the
  Windows program. `go build` picks these files up by itself.

Publishing a release: add a section `## <version>` to [CHANGELOG.md](CHANGELOG.md), commit, then
tag the number from `VERSION` and push both:

```bash
git tag -a v0.1.31 -m "ReoMan 0.1.31"
git push origin main v0.1.31
```

The [release workflow](.github/workflows/release.yml) builds all versions on GitHub, checks that
tag and `VERSION` match, and publishes the release with the text from `CHANGELOG.md`,
`ReoMan-<version>-win-x64.exe` etc. and `SHA256SUMS.txt`. Don't change the names, the update
looks for exactly these.

## License

MIT, see [LICENSE](LICENSE).

ReoMan contains open source libraries (MIT and BSD licenses, among them gortsplib, mediacommon
and pion). Their license texts are built into the program: "Open source licenses" at the bottom
of the web page. When building, `go run scripts/licenses.go` writes them to `web/licenses.txt`.

## AI-generated

The code and texts of ReoMan were written with an AI (Claude by Anthropic), guided, tested and
used every day by a human. Review it like any other code from the internet before you rely on
it; issues and pull requests are welcome.

## Trademark

ReoMan is an independent project and doesn't belong to Reolink. "Reolink" is a trademark of its
owner and is only named here to say which devices ReoMan works with.

## Report a bug

At the bottom of the page: **Report bug** opens an issue on GitHub (version already filled in),
copies the logs, sends them by e-mail (default `debug@pcproblem.ch`, changeable with
`"support_email"` in `config.json`) or saves them as a file. The logs contain version, devices,
cameras and the end of `server.log` and `client.log`, without passwords, but with camera names
and local IP addresses.
Next to it: **Buy me a coffee** ☕.

## Troubleshooting for advanced users

- `ReoMan-<version>-win-x64.exe -diag` queries all devices and shows the raw data
  (channels, battery, capabilities), without passwords.
- `ReoMan-<version>-win-x64.exe -probe 192.168.1.20#3` records channel 3 for 40 seconds and
  shows per second how much picture and sound arrives.
- `server.log` next to `config.json` collects the server's messages and, after a crash, its cause
  (stack trace). From 2 MB on, the old file is kept as `server.log.old`.
- `client.log` next to it collects events of the video players in the browsers.

## Problems

| Message | Cause |
|---|---|
| Network search finds nothing | Different network than the server, or HTTP/HTTPS off on the device. Enter the IP by hand (the Reolink app shows it under device info). |
| "Wrong user name or password" | Check the device's credentials. After several wrong tries Reolink locks for a short while. |
| "no connection" | Wrong IP, or HTTP/HTTPS not turned on on the device. |
| "Camera does not answer" | RTSP not turned on on the NVR, or the camera is off. |
| "Format not supported" | H.265 stream; use `"stream": "sub"`. |
| Sound stops when locking the phone | Use "Sound only" mode and install ffmpeg on the server. |
