ReoMan für macOS
================

ReoMan ist nicht mit einem Apple-Developer-Zertifikat signiert. Beim ersten Start blockiert macOS
das Programm deshalb, mit einer Meldung wie

    „ReoMan“ kann nicht geöffnet werden, da Apple nicht überprüfen kann, ob es frei von Schadsoftware ist.

oder

    „ReoMan“ ist beschädigt und kann nicht geöffnet werden.

Nichts ist beschädigt. Diese Meldung zeigt Gatekeeper für jedes heruntergeladene Programm mit
„Quarantäne“-Markierung, das keine Apple-Signatur hat. Unsigniert und kaputt unterscheidet sie nicht.


Schnellstart (empfohlen)
------------------------

1. Das Archiv entpacken (Doppelklick). Es entsteht ein Ordner „ReoMan“ mit ReoMan.app.
2. Terminal öffnen und einmal ausführen:

       bash ~/Downloads/ReoMan/install.command

   (Pfad anpassen, falls der Ordner woanders liegt. Man kann install.command auch ins
   Terminal-Fenster ziehen, statt den Pfad zu tippen.)

Das Skript entfernt die Quarantäne-Markierung, bietet an, ReoMan in den Ordner „Programme“ zu
verschieben, und startet es. Ein Skript mit „bash …“ zu starten blockiert Gatekeeper nie, auch wenn
die Datei selbst noch in Quarantäne ist. Doppelklick auf install.command im Finder geht auch;
erscheint dabei eine Warnung „nicht verifizierter Entwickler“, einfach die bash-Zeile oben verwenden.

Danach startet man ReoMan wie jedes Programm (Programme, Launchpad, Spotlight).


Erster Start
------------

ReoMan hat kein eigenes Fenster und kein Symbol im Dock: die Webseite ist das Fenster.

- Beim allerersten Start öffnet sich config.json in TextEdit. Bei „password“ ein Passwort für die
  Webseite eintragen (mind. 6 Zeichen), speichern und ReoMan nochmals öffnen.
- Danach öffnet ReoMan bei jedem Start die Webseite im Browser. Von Handy und Tablet:
  http://<IP des Mac>:8080

Einstellungen (config.json) und Logs liegen in

    ~/Library/Application Support/ReoMan

Im Finder: Gehe zu → Gehe zum Ordner … und den Pfad oben eingeben.

Beenden: Aktivitätsanzeige → „reoman“ → Beenden.


Von Hand
--------

    cd ~/Downloads/ReoMan
    xattr -dr com.apple.quarantine .        # <-- dieser Schritt hebt die Sperre auf
    open ReoMan.app

Wichtig: Entpacken (mit tar im Terminal oder per Doppelklick im Finder) entfernt die
Quarantäne-Markierung NICHT. macOS überträgt sie vom heruntergeladenen Archiv auf die entpackten
Dateien. Erst die xattr-Zeile hebt die Sperre auf, genau das macht install.command.

Ab macOS 15 (Sequoia) funktioniert „Rechtsklick → Öffnen“ nicht mehr. Alternativ:
Systemeinstellungen → Datenschutz & Sicherheit → ganz unten „Trotzdem öffnen“, nachdem der erste
Startversuch blockiert wurde.


Im Hintergrund beim Anmelden starten
------------------------------------

In ReoMan unter ⚙ → Programm → „Mit dem Computer starten“ einschalten. ReoMan startet dann bei
jeder Anmeldung am Mac von selbst, ohne den Browser zu öffnen. Ausschalten am gleichen Ort.
Wird ReoMan.app danach verschoben, den Schalter einmal aus- und wieder einschalten.


Firewall
--------

Ist die macOS-Firewall eingeschaltet, fragt macOS beim ersten Start, ob ReoMan eingehende
Verbindungen annehmen darf. „Erlauben“ wählen, sonst erreichen Handy und Tablet ReoMan nicht.


Ton bei gesperrtem Handy
------------------------

Für den Modus „Nur Ton“ braucht ReoMan ffmpeg:

    brew install ffmpeg


Updates
-------

Auf dem Mac zeigt ReoMan nur an, dass es eine neue Version gibt. Die neue Version herunterladen,
ReoMan beenden, ReoMan.app ersetzen und install.command nochmals ausführen. Die Einstellungen in
Application Support bleiben erhalten.


Download prüfen (optional)
--------------------------

Ein abgebrochener Download führt zur gleichen „beschädigt“-Meldung. Prüfen, ob das Archiv
vollständig ist:

    tar -tzf ReoMan-*-macos-*.tar.gz >/dev/null && echo "Archiv ist vollständig"

Die SHA-256-Prüfsummen aller Dateien stehen im Release in SHA256SUMS.txt:

    shasum -a 256 ReoMan-*-macos-*.tar.gz


Warum nicht signiert?
---------------------

Signieren braucht ein kostenpflichtiges Apple-Developer-Konto, und für die Notarisierung wird
jeder Build zu Apple hochgeladen. Bis dahin ist das Entfernen der Quarantäne-Markierung
(install.command oder die xattr-Zeile oben) der ganze Workaround.
