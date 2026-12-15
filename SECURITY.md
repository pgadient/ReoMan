# Security

## Reporting a problem

Please report security issues privately through GitHub's
"Report a vulnerability" button (Security tab) instead of opening a public issue.

## Design

ReoMan is meant to run inside a home network. Details (in German) are in the
README under *Sicherheit*. In short:

- **Local network only.** With `lan_only` (default) requests from outside
  private networks and VPNs are refused. Do not forward a port to ReoMan; use a
  VPN instead.
- **Login.** The web password is stored as a PBKDF2-SHA256 hash. Five wrong
  passwords lock the address out for 10 minutes.
- **No plain-text passwords.** Device passwords are encrypted: with DPAPI on
  Windows, with AES-256-GCM and a random key in `reoman.key` on macOS/Linux.
  They stay on the server and are never sent to the browser.
- **Windows service** ("start with the computer") runs as the virtual account
  `NT SERVICE\ReoMan`, not as administrator or SYSTEM. It may only change its
  own folder, read ffmpeg's folder and delete its own service. For it, device
  passwords are sealed with DPAPI for the computer instead of the user.
- **Bug reports** remove device passwords and other credentials from the logs
  before they are shown.
- **No cross-site requests.** Changes need a custom header; a strict Content
  Security Policy blocks inline and third-party scripts.
- **Plain TCP only.** The listener does not use Multipath TCP, so Linux kernel
  MPTCP bugs can not be reached through ReoMan.
- **Updates.** Only taken from the latest release of `pgadient/ReoMan` on
  GitHub over HTTPS and checked against the SHA-256 checksum GitHub lists for
  the file. Releases are built by GitHub Actions from the tagged source code.
  Whoever can publish a release here can ship an update, so the account is
  protected with two-factor authentication. New versions are only shown and
  installed with a click; installing on its own is off unless switched on.
- **Supply chain.** Few dependencies, checked through `go.sum` and Dependabot.
  CI actions are pinned to commit SHAs.

## Not covered

- The connection browser ↔ ReoMan is plain HTTP inside the home network, like
  the Reolink devices themselves.
- Whoever is signed in as the Windows/macOS/Linux user running ReoMan can read
  its configuration; the encryption protects the file, not the account.
