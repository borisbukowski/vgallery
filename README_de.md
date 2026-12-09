# vgallery

English: [README.md](README.md)

Schlanke Go-Webgalerie für JPEG und statische WebP-Dateien. Ohne Datenbank, ohne Import: Unterverzeichnisse sind Alben.

- Galerie und Originale sind öffentlich.
- Nur das Verschieben in den Papierkorb erfordert eine Admin-Anmeldung.

## Build

Voraussetzung: Go ≥ 1.26 (wie in `go.mod`; beim ersten Build Internet für Module).

```bash
CGO_ENABLED=0 go build -trimpath -o vgallery .
```

`gallery.html` wird eingebettet. Nach Template-Änderungen neu bauen. Die Unit-Tests laufen mit `go test ./...`.

## Admin-Zugang

Beim Start wird `/etc/vgallery/htpasswd` gelesen (anderer Pfad: `-htpasswd`).

- Nur bcrypt-Einträge (`htpasswd -B`).
- Alle Benutzer haben dieselben Admin-Rechte.
- Eine fehlende, leere oder ungültige Datei verhindert den Start.
- Änderungen erfordern einen Neustart und beenden alle Sitzungen.

Einrichtung (Debian/Ubuntu; die mitgelieferte Unit startet den Dienst als `www-data`):

```bash
sudo apt install apache2-utils
sudo install -d -m 755 /etc/vgallery
sudo sh -c 'umask 077; htpasswd -cB /etc/vgallery/htpasswd boris'
sudo install -d -o www-data -g www-data -m 750 /var/www/vgallery
```

Die Passwortdatei bleibt `root:root` mit Modus `600`: Die mitgelieferte Unit reicht sie per `LoadCredential` an den Dienst weiter (siehe „systemd“). Wird das Programm ohne systemd gestartet, muss die Datei für den ausführenden Benutzer lesbar sein. Existieren die Fotos schon, diesem Benutzer Lese- und Schreibrechte darauf geben, statt das Verzeichnis neu anzulegen.

`-c` legt die Datei neu an und überschreibt sie. Für weitere Benutzer oder neue Passwörter `-c` weglassen und den Dienst neu starten.

## Starten

Lokal über HTTP, ohne die standardmäßigen Systempfade:

```bash
htpasswd -cB ./htpasswd admin
./vgallery -dir ~/Bilder -cache /tmp/vgallery-cache -htpasswd ./htpasswd \
    -listen 127.0.0.1:8080 -secure-cookie=false
```

Hinter einem HTTPS-Reverse-Proxy:

```bash
./vgallery -cache /var/cache/vgallery -listen 127.0.0.1:8080 \
    -workers 2 -thumb 480 -preview 1920 -title "Meine Fotos"
```

| Option | Standard | Bedeutung |
|---|---|---|
| `-dir` | `/var/www/vgallery` | Fotoverzeichnis (Schreibrechte für Papierkorb nötig) |
| `-listen` | `127.0.0.1:8080` | Listen-Adresse |
| `-cache` | User-Cache/vgallery | Cache, außerhalb der Fotowurzel |
| `-title` | `Fotogalerie` | Titel |
| `-thumb` / `-preview` | 480 / 1920 | Maximale Kantenlänge in px |
| `-workers` | 2 | Parallele Konvertierungen |
| `-max-pixels` | 60000000 | Maximale Pixel pro Bild |
| `-cache-days` | 90 | Tage, die ungenutzte Derivate im Cache bleiben (0 schaltet das Aufräumen ab) |
| `-secure-cookie` | `true` | Cookie nur über HTTPS; nur lokal abschalten |
| `-htpasswd` | `/etc/vgallery/htpasswd` | Passwortdatei |

Der Proxy muss `Authorization` und Cookies durchreichen.

## Anmeldung und Sicherheit

- Öffentlich: `/`, `/thumb`, `/preview`, `/original`.
- Anmeldung über „Admin anmelden“ (`/admin/login`) per HTTP Basic Auth. Danach setzt der Server ein Sitzungscookie (`HttpOnly`, `SameSite=Strict`, `Secure`).
- Sitzungen liegen im RAM und gelten 8 Stunden. Ein Neustart beendet sie.
- `POST /trash` und `POST /admin/order` prüfen im Backend Sitzung und CSRF-Token.
- Es gibt keine Rollen, keinen Logout und kein Login-Limit.
- Basic Auth ist unverschlüsselt: HTTPS verwenden. Bei Internetzugang Anmeldeversuche am Proxy begrenzen.
- Die Anmeldung schützt Bilder nicht vor Lesezugriff. Eine private Galerie braucht eine Zugangssperre vor der ganzen Anwendung.
- Originale werden samt EXIF-/GPS-Daten ausgeliefert.
- Nicht als root betreiben.

## Papierkorb

1. Als Admin anmelden und ein Bild in der Vorschau öffnen.
2. „In den Papierkorb“ wählen und bestätigen.

Das Original wird innerhalb der Fotowurzel verschoben, nicht gelöscht:

```text
/var/www/vgallery/
  Urlaub/Strand.jpg
  .trash/
    <UTC-Zeitstempel>-<Zufallskennung>/
      Berge.webp
      original-path.txt   # z. B. Urlaub/Berge.webp
```

- `.trash` ist in der Galerie verborgen und nicht abrufbar.
- Es gibt keine automatische Leerung, kein endgültiges Löschen und keine Wiederherstellung in der Oberfläche.
- Wiederherstellen: Pfad aus `original-path.txt` lesen, Datei manuell zurückverschieben (nichts überschreiben), Galerie neu laden.
- Verschoben wird per Rename. Über Dateisystemgrenzen (z. B. gemountete Unterverzeichnisse) schlägt das fehl.
- Alte Thumbnails und Vorschauen bleiben im Cache, bis sie `-cache-days` Tage lang nicht abgerufen wurden.
- Der Papierkorb ersetzt kein Backup.

## Albumreihenfolge

Alben sind standardmäßig nach Name absteigend sortiert. In einem Ordner mit mindestens zwei Alben erhalten angemeldete Admins das Feld „Alben sortieren (Admin)“: Alben nach oben oder unten schieben und mit „Reihenfolge speichern“ sichern.

- Die Reihenfolge liegt pro Ordner in der versteckten Textdatei `.vgallery-order.txt` im Fotoverzeichnis: ein Ordnername pro Zeile, wörtlich.
- Nicht aufgeführte Alben (z. B. neue Ordner) folgen den aufgeführten in der Standardreihenfolge. Bilder bleiben immer in der Standardreihenfolge.
- Nur sichtbare Alben (mit mindestens einem Bild) lassen sich sortieren. Wurden Ordner inzwischen hinzugefügt oder entfernt, schlägt das Speichern mit „Folder list changed; reload the page“ fehl.
- Das Speichern braucht Schreibrechte auf den Ordner: eine temporäre `.order-<id>.tmp` wird geschrieben und umbenannt. Der Aufruf prüft Sitzung und CSRF-Token.
- Die Datei ist in der Galerie verborgen und nicht abrufbar, auf 1 MiB begrenzt und gehört ins Backup. Löschen stellt die Standardreihenfolge wieder her.

## Verhalten und Grenzen

- Formate: JPG, JPEG, statisches WebP (Groß-/Kleinschreibung egal). Keine animierten WebP.
- Das Verzeichnis wird bei jedem Aufruf neu gelesen.
- Thumbnail und Vorschau sind JPEG (Transparenz wird weiß), werden beim ersten Abruf erzeugt, nie hochskaliert und nach EXIF gedreht.
- Cache-Schlüssel: Pfad, Größe, mtime und Zielgrößen. Ändert sich ein Bild bei gleicher Größe und mtime, den Cache leeren.
- Ein Aufräumer entfernt Derivate, die `-cache-days` Tage lang nicht abgerufen wurden (Standard 90, `0` schaltet ihn ab), sowie liegengebliebene Render-Temporärdateien älter als 24 Stunden. Jeder Cache-Treffer erneuert das Alter der Datei. Bei gestopptem Dienst darf der Cache zusätzlich gelöscht werden.
- Das Pixellimit ist keine harte RAM-Grenze.
- Versteckte Pfade und Symlinks werden auch bei direktem Aufruf abgewiesen. `os.Root` beschränkt den Dateizugriff auf die Fotowurzel.
- Nur vertrauenswürdige lokale Bestände verwenden.
- Defekte Dateien bleiben sichtbar, erhalten aber kein Thumbnail.
- Nicht enthalten: Uploads, Kommentare, Suche, Piwigo-Kompatibilität.

## Anpassung und Lizenz

- Die Oberfläche ist deutsch. Alle Seitentexte, einschließlich der Fußzeile mit dem Foto-Copyright, stehen in `gallery.html`; vor der Veröffentlichung einer eigenen Galerie anpassen und neu bauen.
- Lizenz: GNU GPL v2, siehe `LICENSE`.

## systemd (optional)

Binary nach `/opt/vgallery/vgallery` kopieren. Die mitgelieferte Unit startet es als `www-data` (`User=` und `Group=`; für einen eigenen Benutzer ändern und die Besitzer in den Einrichtungsbefehlen oben anpassen). TLS terminiert am Reverse Proxy.

Hinweise:

- Der Dienst braucht Lese- und Durchquerungsrechte auf die Fotos. Für den Papierkorb braucht er zusätzlich Schreibrechte auf Quellverzeichnisse, Fotowurzel und `.trash`. Das Speichern der Albumreihenfolge braucht Schreibrechte auf den betroffenen Ordner.
- Die mitgelieferte Unit übergibt die Passwortdatei mit `LoadCredential=htpasswd:/etc/vgallery/htpasswd` und startet das Programm mit `-htpasswd %d/htpasswd` (systemd ≥ 247). systemd liest die Datei als root und gibt dem Dienst eine private Kopie, die Datei kann daher `root:root` mit Modus `600` bleiben. Ohne `LoadCredential` muss sie für den Dienstbenutzer lesbar sein. Sie darf nicht in der Fotowurzel liegen. Änderungen erfordern einen Neustart, da die Kopie beim Start entsteht.
- Schreibgeschützte Mounts oder Sandbox-Regeln für `/var/www/vgallery` verhindern den Papierkorb. `ReadWritePaths` ersetzt keine Unix-Rechte.

Die mitgelieferte Unit setzt `ReadWritePaths=/var/www/vgallery` bereits. Für eine eigene Unit ergänzen:

```bash
sudo systemctl edit vgallery
```

```ini
[Service]
ReadWritePaths=/var/www/vgallery
```

Erstinstallation:

```bash
sudo cp vgallery.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now vgallery
```

Nach Änderungen:

```bash
sudo systemctl daemon-reload
sudo systemctl restart vgallery
journalctl -u vgallery -f
```

Automatischer Neustart nach einem Binary-Update (optional):

`vgallery-restart.path` beobachtet `/opt/vgallery/vgallery` und startet `vgallery-restart.service`, eine Oneshot-Unit, die als root `systemctl restart vgallery.service` ausführt. `PathChanged=` anpassen, wenn das Binary woanders liegt.

```bash
sudo cp vgallery-restart.path vgallery-restart.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now vgallery-restart.path
```

Neuen Build mit `install` einspielen; das ersetzt auch ein laufendes Binary ohne „Text file busy“:

```bash
sudo install -m 755 vgallery /opt/vgallery/vgallery
```

- Der Neustart beendet alle Admin-Sitzungen; laufende Anfragen haben bis zu 10 Sekunden zum Abschluss.
- Startet das neue Binary nicht, bleibt der Dienst aus: `journalctl -u vgallery -f` prüfen.
- Beobachtet wird nur das Binary. Änderungen an der htpasswd-Datei oder an einer Unit-Datei erfordern weiterhin einen manuellen `systemctl restart vgallery` (nach Unit-Änderungen zusätzlich `daemon-reload`).
- Status: `systemctl status vgallery-restart.path`.

## Testen

Vor dem ersten Einsatz und nach Änderungen mit einer Kopie der Bilder prüfen:

- Ohne Anmeldung sind Galerie und Originale erreichbar, die Papierkorb-Schaltfläche fehlt.
- `POST /trash` wird ohne Sitzung oder ohne gültigen CSRF-Token abgewiesen.
- Die Anmeldung über HTTPS funktioniert mit Secure-Cookie.
- Ein Vorgang verschiebt nur das gewählte Bild und legt `original-path.txt` an.
- `.trash`, versteckte Pfade und Symlinks sind per HTTP nicht erreichbar.
- Fehlende Schreibrechte und Moves über Dateisystemgrenzen liefern einen Fehler.
- Nach einem Neustart sind alte Sitzungscookies ungültig.
- Ist die Restart-Path-Unit aktiviert, startet das Ersetzen von `/opt/vgallery/vgallery` den Dienst innerhalb weniger Sekunden neu.
- Bei einer frischen Installation nach dem Einrichtungsabschnitt kann `www-data` die Galerie auflisten und ein Bild in den Papierkorb verschieben.
- Das Speichern der Albumreihenfolge schreibt `.vgallery-order.txt`, die Reihenfolge gilt nach dem Neuladen, und ein dazwischen hinzugefügter oder entfernter Ordner liefert „Folder list changed“.
