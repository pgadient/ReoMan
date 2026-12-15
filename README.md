# ReoMan

Mehrere Reolink-Kameras gleichzeitig im Browser ansehen **und hören**. Der Ton
aller gewählten Kameras läuft gemischt. Wenn eine Akku-Kamera einschläft,
verbindet sich die Seite automatisch neu.

*Unabhängiges Open-Source-Projekt, nicht von Reolink.*

![ReoMan mit vier Kameras: Bild und Ton gleichzeitig, das Kinderzimmer ist gerade laut](docs/screenshot.png)

<sub>Demo-Bild mit gezeichneten Beispiel-Kameras.</sub>

[![Buy me a coffee](https://img.shields.io/badge/Ko--fi-buy%20me%20a%20coffee-FF5E5B?logo=ko-fi&logoColor=white)](https://ko-fi.com/pascalmontico)

- Bild und Ton von allen gewählten Kameras gleichzeitig, mit Lautstärke pro Kamera (bis 300 %)
- Pegelanzeige pro Kamera: Der Rahmen leuchtet rot, wenn es dort laut wird, dazu „laut vor X min“
- Modus „Nur Ton“: kompakte Ansicht ohne Bild. **Der Ton läuft weiter, wenn das Handy gesperrt wird**
- Automatischer Neuaufbau, wenn ein Stream abbricht (Argus-Standby)
- Geräte im Netzwerk suchen und direkt auf der Webseite einrichten, mit Verbindungstest
- Akkustand und Schlafstatus der Akku-Kameras
- Dauerbetrieb pro Kamera (☀ „Kamera-Standby verhindern“): hält die Kamera wach, auch ohne Zuschauer
- Update mit einem Klick direkt auf der Webseite, „Fehler melden“ mit Logs (ohne Passwörter)
- Eine einzige Programmdatei, keine Cloud. Läuft auf Windows, Mac und Linux (auch Raspberry Pi)

## 1. NVR vorbereiten

In der Reolink-App oder im Client: **Einstellungen → Netzwerk → Erweitert → Server-Einstellungen**
(je nach Firmware „Port-Einstellungen“): **RTSP** und **HTTPS** (oder HTTP) aktivieren.

Für den NVR am besten einen eigenen Benutzer anlegen (Rolle „Benutzer“, nicht Admin)
und diesen hier verwenden.

## 2. Starten

1. Unter [Releases](https://github.com/pgadient/ReoMan/releases/latest) die passende Datei
   herunterladen und auf den Rechner legen, der laufen soll:

   | Rechner | Datei |
   |---|---|
   | Windows PC | `ReoMan-<Version>-win-x64.exe` |
   | Windows auf ARM (z. B. Surface Pro X) | `ReoMan-<Version>-win-arm64.exe` |
   | Mac mit M1 und neuer | `ReoMan-<Version>-macos-arm64.tar.gz` |
   | Mac mit Intel | `ReoMan-<Version>-macos-x64.tar.gz` |
   | Linux PC / NAS | `ReoMan-<Version>-linux-x86_64` |
   | Raspberry Pi 4/5 (64-bit) | `ReoMan-<Version>-linux-aarch64` |
   | Älterer Raspberry Pi (32-bit) | `ReoMan-<Version>-linux-armv7` |

   Selbst gebaut (siehe unten) liegen die gleichen Programme in `dist\`.

2. Einmal starten. Dabei wird `config.json` daneben angelegt.
3. In `config.json` bei `password` ein Passwort für die Webseite eintragen und nochmals starten.
   Das Passwort wird dabei sofort durch einen Hash ersetzt.
   Windows fragt einmal nach der Firewall: **nur „Private Netzwerke“** erlauben.
4. Im Browser (Handy, Tablet, PC im WLAN) `http://<IP des Rechners>:8080` öffnen und anmelden.
5. Das Fenster **Geräte** öffnet sich von selbst (später über ⚙):
   **🔍 Netzwerk durchsuchen** → beim NVR auf **Übernehmen** → Benutzer und Passwort des NVR
   eingeben → **Verbindung testen** (zeigt z. B. „✓ Verbunden: RP-PN16 · 16 Kanäle“) → **Speichern**.
6. Unter **📷 Kameras** die gewünschten Kameras wählen, dann den **Ton**-Schalter oben einschalten.
   Der Ton ist am Anfang aus, weil Browser Ton erst nach einem Tipp erlauben.

Auf Linux muss die Datei einmal ausführbar gemacht werden, z. B. `chmod +x ReoMan-*-linux-aarch64`.
Auf einem Linux-Desktop (z. B. Ubuntu) trägt sich ReoMan beim Start mit seinem Icon ins App-Menü
ein (`~/.local/share/applications/reoman.desktop`), danach startet man es von dort.

**Mac:** aus dem Release `ReoMan-<Version>-macos-arm64.tar.gz` (M1 und neuer) oder
`…-macos-x64.tar.gz` (Intel) laden und entpacken. Darin liegt `ReoMan.app`. ReoMan ist nicht von
Apple signiert, deshalb blockiert macOS den ersten Start. Einmal im Terminal
`bash ~/Downloads/ReoMan/install.command` ausführen (Pfad zum entpackten Ordner): Das hebt die
Sperre auf, verschiebt ReoMan auf Wunsch nach „Programme“ und startet es. Die Einstellungen liegen
auf dem Mac in `~/Library/Application Support/ReoMan`; beim ersten Start öffnet sich dort
`config.json` in TextEdit für das Passwort. Mehr dazu in
[README-macos.txt](packaging/macos/README-macos.txt), das auch im Archiv liegt.

## Ton bei gesperrtem Handy

Handys pausieren Videos, sobald der Bildschirm gesperrt ist. Im Modus **🎧 Nur Ton** mischt
deshalb der Server den Ton aller gewählten Kameras zu **einem** Audiostream, wie ein Internetradio.
Den spielen iPhone und Android auch mit gesperrtem Bildschirm weiter, mit Steuerung auf dem Sperrbildschirm.
Schläft eine Kamera, läuft der Stream einfach still weiter, bis sie wieder Ton liefert.

So geht's: **Nur Ton** wählen → den **Ton**-Schalter einschalten (er wird grün) → Handy sperren.

Dafür braucht der Server **ffmpeg** (freies Standardprogramm für Audio/Video):

- Windows: `winget install Gyan.FFmpeg`
- Mac: `brew install ffmpeg`
- Raspberry Pi / Linux: `sudo apt install ffmpeg`

Alternativ `ffmpeg(.exe)` neben die ReoMan-Datei legen oder den Pfad in `config.json` bei
`"ffmpeg"` eintragen. Ohne ffmpeg läuft alles andere normal, nur der Ton stoppt beim Sperren.

## Konfiguration

Geräte und Dauerbetrieb werden auf der Webseite eingestellt und in `config.json` gespeichert.
Von Hand braucht es nur das Passwort. Weitere Optionen:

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

- `stream`: `"sub"` (klein, H.264, empfohlen) oder `"main"` (volle Auflösung). Die 4K-Kameras
  (P840) senden im Main-Stream meist H.265, das spielen nicht alle Browser ab. Für die Übersicht
  reicht `sub` völlig.
- `cameras`: leer = alle Kanäle aller Geräte. Wer nur bestimmte Kameras oder eigene Namen will:

  ```json
  "cameras": [
    { "name": "Kinderzimmer", "device": "192.168.1.20", "channel": 5 },
    { "name": "Garten", "device": "192.168.1.20", "channel": 1, "stream": "main" }
  ]
  ```

## Akku-Kameras (Argus)

Die Argus-Kameras schlafen nach ein paar Minuten ein, auch am USB-Netzteil. ReoMan merkt das
(nach spätestens 8 Sekunden ohne Daten) und verbindet sofort neu. Das weckt die Kamera wieder.
Es kann also ab und zu ein paar Sekunden stocken, danach läuft es von selbst weiter.

- **Akkustand** (🔋 / ⚡ lädt / 🪫 unter 20 %) und **💤 schläft** kommen alle 5 Minuten über die
  offizielle Reolink-Schnittstelle des NVR.
- **Dauerbetrieb ♾** (Knopf unten rechts in der Kachel) hält die Kamera auch ohne Zuschauer wach.
  Das Bild ist dann sofort da, aber der Akku ist schnell leer. Nur am Netzteil sinnvoll.

Neolink wird bewusst nicht verwendet: Akkustand und Schlafstatus liefert der NVR selbst, und
einen echten „Nie schlafen“-Modus kann auch Neolink nicht erzwingen. Es hält ebenfalls nur den
Stream offen, genau wie der Dauerbetrieb hier.

## Sprache und Aussehen

Die Webseite gibt es auf Deutsch, Schweizerdeutsch, Englisch, Französisch, Italienisch, Spanisch
und Portugiesisch. Ohne Auswahl folgt sie der Sprache des Browsers (de-CH → Schweizerdeutsch).
Oben rechts (auch schon auf der Anmeldeseite) lässt sie sich mit der Flagge pro Gerät fest
einstellen. Daneben wählt man das Aussehen: ◐ automatisch (folgt dem Hell/Dunkel-Modus des
Systems), ☀ hell oder ☾ dunkel. Die Texte stehen in `web/i18n.js`.

Die Schalter zeigen ihren Zustand: **Ton** ist ein Schiebeschalter (grün = an), „Bild + Ton“ /
„Nur Ton“ markiert die gewählte Ansicht, und auf jeder Kachel zeigt ☀ „Kamera-Standby verhindern“ bzw.
☾ „Kamera-Standby erlauben“, ob der Dauerbetrieb an ist.

## Version und Updates

Die Version steht oben neben „ReoMan“ und im Titel des Browser-Tabs. Ist eine neuere da,
erscheint oben der Knopf **Update auf 0.x.y**: ein Klick, und ReoMan lädt die neue Version,
startet neu und lädt die Seite selbst neu. Unter ⚙ → **Programm** lässt sich auch von Hand nach
Updates suchen.

- ReoMan schaut kurz nach dem Start und dann alle 12 Stunden auf GitHub (`pgadient/ReoMan`) nach.
  Eine neue Version wird nur angezeigt, installiert wird sie erst mit einem Klick.
- **Automatisch installieren** ist standardmässig aus, weil dabei neuer Code ohne Rückfrage
  läuft. Einschalten unter ⚙ → **Programm** → „Updates automatisch installieren“. Dann
  installiert ReoMan neue Versionen, sobald gerade niemand zuschaut oder zuhört: Es ersetzt seine
  Programmdatei (gleicher Name) und startet im selben Fenster neu (als Dienst startet ihn das
  System neu). Der Schalter steht in `config.json` als `"auto_update"`.
- Geprüft wird: Download nur von GitHub über HTTPS (auch nach Weiterleitungen), die SHA-256-Prüfsumme
  muss zu der passen, die GitHub für die Datei angibt, und es muss ein vollständiges Programm für
  dieses System sein. Bewusst **ohne** eigenen Signaturschlüssel, damit kein Schlüssel oder
  Zertifikat gepflegt werden muss.
- Auf dem Mac wird nur angezeigt, dass es eine neue Version gibt (die Datei ist nicht von Apple
  signiert, darum dort von Hand ersetzen).

## Mit dem Computer starten

Unter ⚙ → **Programm** → **Mit dem Computer starten** einschalten. ReoMan läuft dann im
Hintergrund, ohne offenes Fenster, und startet nach einem Absturz oder Update von selbst neu.

| System | Wie | Startet |
|---|---|---|
| Windows | Windows-Dienst „ReoMan“ | mit dem Computer, auch ohne Anmeldung |
| Mac | LaunchAgent (`~/Library/LaunchAgents/io.github.pgadient.reoman.plist`) | beim Anmelden |
| Linux als root | systemd-Dienst `reoman.service` | mit dem Computer |
| Linux als Benutzer | systemd-Benutzerdienst `reoman.service` | mit dem Computer, wenn „linger“ erlaubt ist, sonst beim Anmelden |

**Windows im Detail:**

- Beim Einschalten fragt Windows **einmal am Computer** nach Administratorrechten (auch wenn
  der Schalter auf dem Handy gedrückt wurde). Danach schliesst sich das ReoMan-Fenster, der
  Dienst übernimmt und die Seite lädt neu.
- Der Dienst läuft mit einem eigenen, eingeschränkten Konto (`NT SERVICE\ReoMan`), **nicht** als
  Administrator oder SYSTEM. Er bekommt nur Schreibrechte auf den ReoMan-Ordner (Konfiguration,
  Logs, Updates), Leserechte auf den ffmpeg-Ordner und das Recht, seinen eigenen Dienst zu
  entfernen.
- Die Geräte-Passwörter werden dafür an **diesen Computer** statt an das Benutzerkonto gebunden
  (`"dpapim:…"`, `"machine_secrets": true` in `config.json`), sonst könnte der Dienst sie nicht
  lesen.
- Ausschalten geht ohne Administratorrechte. ReoMan läuft dann weiter, bis der Computer neu
  startet. Beim nächsten normalen Start werden die Passwörter wieder ans Benutzerkonto gebunden.
- Läuft der Dienst schon, beendet sich ein von Hand gestartetes ReoMan mit einem Hinweis.
- Von Hand (als Administrator): `reoman-windows-amd64.exe -service install` bzw.
  `-service uninstall`.

## Sicherheit

- Nur im Heimnetz verwenden, **keine Portweiterleitung** im Router. Für unterwegs ein VPN nach
  Hause (WireGuard, Tailscale). `lan_only` blockiert alle Zugriffe, die nicht aus einem privaten
  Netz oder VPN kommen, als zusätzliche Sicherung.
- Die Webseite ist passwortgeschützt (5 Fehlversuche → 10 Minuten Sperre). Das Login bleibt
  30 Tage auf dem Gerät gespeichert. Passwort ändern meldet alle Geräte ab.
- **Keine Passwörter im Klartext in `config.json`:**
  - Das Passwort der Webseite wird nur als Hash gespeichert (PBKDF2-SHA256, 600 000 Runden).
    Ändern: bei `"password"` ein neues eintragen und ReoMan neu starten. Es wird dann sofort
    wieder durch den Hash ersetzt.
  - Geräte-Passwörter sind verschlüsselt. Unter Windows mit **DPAPI**, also an das
    Windows-Benutzerkonto auf diesem Computer gebunden (`"dpapi:…"`), als Windows-Dienst an
    diesen Computer (`"dpapim:…"`, siehe „Mit dem Computer starten“). Auf Mac/Linux mit
    AES-256-GCM und einem Zufallsschlüssel in `reoman.key` (`"aes:…"`).
  - Eine ältere `config.json` mit Klartext wird beim ersten Start automatisch umgewandelt.
  - Wird die Konfiguration auf einen anderen Computer oder Benutzer kopiert, sind die
    Geräte-Passwörter dort nicht lesbar. ReoMan meldet das unter ⚙, dort neu eingeben.
  - Grenze: Wer als dieser Benutzer angemeldet ist, kann ReoMan starten, und ReoMan braucht
    die Passwörter zum Verbinden. Die Verschlüsselung schützt die Datei, nicht das Konto.
- Geräte-Passwörter bleiben auf dem Server und werden nie an den Browser zurückgeschickt.
- Geräte können nur mit Adressen im Heimnetz eingerichtet werden. Änderungen brauchen einen
  speziellen Header, damit fremde Webseiten nichts im Namen des Browsers ändern können.
- Die Netzwerksuche meldet sich bei keinem Gerät an. Sie fragt nur ohne Login, ob ein Gerät
  eine Reolink-Schnittstelle hat. Das zählt nicht als Fehlversuch.
- `config.json`, `session.key` und `reoman.key` trotzdem nicht weitergeben.
- Die Verbindung Browser ↔ ReoMan ist im Heimnetz unverschlüsselt (HTTP), wie beim NVR selbst.
- Abhängigkeiten: nur `gortsplib` / `mediacommon` (MediaMTX-Projekt) mit ihren Unterbibliotheken,
  geprüft über die Go-Prüfsummendatenbank (`go.sum`). Optional ffmpeg für den Hintergrund-Ton.
  Kein fremder Code im Browser.

## Selber bauen

Go installieren (`winget install GoLang.Go`), dann im Ordner:

- Windows: `build.cmd` doppelklicken
- Mac/Linux: `sh build.sh`

Alle Versionen landen in `dist\`. Jeder Build bekommt die nächste Version (0.1.0, 0.1.1, …), die
letzte steht in `VERSION`.

Icons: Die Vorlagen liegen in `assets/icons/`. Nach einer Änderung dort:

- `python scripts/make_icons.py` (braucht Pillow) erzeugt die Icons der Webseite in `web/icons/`
  (daraus auch das Icon im Linux-App-Menü) und `packaging/macos/reoman.icns` für `ReoMan.app`.
- `python scripts/make_syso.py` (ohne Zusatzpakete) erzeugt `rsrc_windows_*.syso`, das Icon des
  Windows-Programms. `go build` bindet diese Dateien von selbst ein.

Release veröffentlichen: committen, dann einen Tag mit der Nummer aus `VERSION` setzen und beides
pushen:

```bash
git tag v0.1.14
git push origin main v0.1.14
```

Der [Release-Workflow](.github/workflows/release.yml) baut auf GitHub alle Versionen, prüft, dass
Tag und `VERSION` übereinstimmen, und veröffentlicht das Release mit `ReoMan-<Version>-win-x64.exe`
usw. und `SHA256SUMS.txt`. Die Namen nicht ändern, das Update sucht genau danach.

## Lizenz

MIT, siehe [LICENSE](LICENSE).

ReoMan enthält Open-Source-Bibliotheken (MIT- und BSD-Lizenz, u. a. gortsplib, mediacommon,
pion). Ihre Lizenztexte sind ins Programm eingebaut: auf der Webseite unten
„Open-Source-Lizenzen“. Beim Bauen schreibt `go run scripts/licenses.go` sie nach
`web/licenses.txt`.

ReoMan ist ein unabhängiges Projekt und gehört nicht zu Reolink. „Reolink“ ist eine Marke
ihres Inhabers und wird hier nur genannt, um zu sagen, mit welchen Geräten ReoMan funktioniert.

## Fehler melden

Unten auf der Seite: **Fehler melden** öffnet ein Issue auf GitHub (Version schon ausgefüllt),
kopiert die Logs, schickt sie per E-Mail (Standard `debug@pcproblem.ch`, änderbar mit
`"support_email"` in `config.json`) oder speichert sie als Datei. Die Logs enthalten Version,
Geräte, Kameras und das Ende von `server.log` und `client.log`, ohne Passwörter.
Daneben: **Buy me a coffee** ☕.

## Fehlersuche für Fortgeschrittene

- `reoman-windows-amd64.exe -diag` fragt alle Geräte ab und zeigt die Rohdaten
  (Kanäle, Akku, Fähigkeiten), ohne Passwörter.
- `reoman-windows-amd64.exe -probe 192.168.1.20#3` schneidet Kanal 3 für 40 Sekunden mit und
  zeigt pro Sekunde, wie viel Bild und Ton ankommt.
- `server.log` neben der `config.json` sammelt die Meldungen des Servers und bei einem Absturz
  dessen Ursache (Stacktrace). Ab 2 MB wird die alte Datei als `server.log.old` behalten.
- `client.log` daneben sammelt Ereignisse der Video-Player in den Browsern.

## Probleme

| Anzeige | Ursache |
|---|---|
| Netzwerksuche findet nichts | Anderes Netz als der Server, oder HTTP/HTTPS am Gerät aus. IP von Hand eingeben (steht in der Reolink-App unter Geräteinfo). |
| „Benutzername oder Passwort falsch“ | Zugangsdaten des Geräts prüfen. Nach mehreren Fehlversuchen sperrt Reolink kurz. |
| „Gerät nicht erreichbar“ | IP falsch, oder HTTP/HTTPS am Gerät nicht aktiviert. |
| „kamera antwortet nicht“ | RTSP am NVR nicht aktiviert, oder die Kamera ist aus. |
| „Format nicht unterstützt“ | H.265-Stream, `"stream": "sub"` verwenden. |
| Ton stoppt beim Sperren | „Nur Ton“-Modus verwenden, und ffmpeg auf dem Server installieren. |
