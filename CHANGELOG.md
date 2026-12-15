# Änderungen

Neueste Version zuerst. Der Abschnitt einer Version wird beim Release als Text auf GitHub
übernommen (siehe `.github/workflows/release.yml`). Vor jedem Release hier einen Abschnitt
`## <Version>` ergänzen.

## 0.1.31

Erste öffentliche Version.

- Mehrere Reolink-Kameras gleichzeitig im Browser ansehen und hören, mit Lautstärke und
  Pegelanzeige pro Kamera
- Modus „Nur Ton“: der Ton läuft weiter, wenn das Handy gesperrt ist (braucht ffmpeg)
- Geräte im Netzwerk suchen und direkt auf der Webseite einrichten; Passwörter werden nur
  verschlüsselt gespeichert
- „Kamera-Standby verhindern“ pro Kamera, damit Akku-Kameras sofort ein Bild haben
- Stabil am Reolink-NVR: Verbindungen zum gleichen Gerät werden nacheinander aufgebaut, und eine
  Kamera ohne Bild bremst die anderen nicht mehr aus
- Mit dem Computer starten: Windows-Dienst, Mac-LaunchAgent, Linux-systemd
- Programm-Icons für Windows, Mac (ReoMan.app) und Linux (App-Menü)
- Kachelansicht passt sich an Tablets an
- Sprachen: Deutsch, Schweizerdeutsch, Englisch, Französisch, Italienisch, Spanisch, Portugiesisch
- Updates von GitHub: neue Versionen werden angezeigt und mit einem Klick installiert
  (Windows und Linux; Mac mit Hinweis). Automatisch installieren lässt sich unter ⚙ → Programm
  einschalten, standardmässig ist es aus.
