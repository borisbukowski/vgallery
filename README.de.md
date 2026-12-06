# Gallery

Schlanke, selbst gehostete Fotogalerie in Go im Stil von Piwigo: verschachtelte Alben, Tags, Suche, Uploads und ein passwortgeschützter Admin-Bereich. Nur Standardbibliothek, eine statische Binärdatei.

- Ansehen, Thumbnails und Originale sind öffentlich.
- Hochladen, Bearbeiten und Löschen erfordern das Admin-Passwort.

## Build

Voraussetzung: Go ≥ 1.22. Es werden keine Module geladen.

```bash
gofmt -l .
go vet ./...
CGO_ENABLED=0 go build -trimpath -o gallery .
```

Templates und CSS sind eingebettet. Nach Änderungen neu bauen.

## Starten

```bash
GALLERY_PASSWORD='langes-passwort' ./gallery -addr 127.0.0.1:8080 -data /var/lib/gallery
```

Ohne `GALLERY_PASSWORD` wird bei jedem Start ein Zufallspasswort erzeugt und ins Log geschrieben.

| Option | Standard | Bedeutung |
|---|---|---|
| `-addr` | `:8080` | Listen-Adresse |
| `-data` | `data` | Verzeichnis für Fotos, Thumbnails und Datenbankdatei |
| `-import VERZ` | – | Ordnerbaum als Alben importieren, dann beenden |
| `-keep-metadata` | `false` | Originale unverändert ausliefern, inkl. EXIF/GPS |

| Umgebungsvariable | Bedeutung |
|---|---|
| `GALLERY_PASSWORD` | Admin-Passwort (ein gemeinsames Konto) |

## Admin

1. Oben rechts **Admin** wählen und anmelden.
2. Auf der Startseite ein Album anlegen, öffnen und **Upload photos** nutzen.
3. Ein Foto öffnen, um Titel, Beschreibung und Tags zu ändern oder es zu löschen.
4. Alben lassen sich umbenennen, mit Unteralben versehen oder löschen (samt Unteralben und Fotos).

Sitzungen liegen im RAM und gelten 7 Tage; ein Neustart beendet sie. Passwort ändern: Umgebungsvariable anpassen, Dienst neu starten.

## Massenimport

```bash
./gallery -data /var/lib/gallery -import ~/Bilder
```

Jeder Ordner wird ein Album, verschachtelt wie die Ordner; der angegebene Ordner ist das oberste Album. Importiert werden JPEG, PNG und GIF (Groß-/Kleinschreibung egal), versteckte Ordner werden übersprungen. Bilder, die schon im selben Album liegen, werden übersprungen. Den Dienst währenddessen stoppen, da beide Prozesse dieselbe Datenbankdatei schreiben.

## Datenlayout

```text
data/
  gallery.json     alle Metadaten
  photos/          Originale, benannt <sha256[:24]>.<ext>
  thumbs/          Cache <sha256[:24]>_thumb.jpg / _medium.jpg
```

Das ganze Verzeichnis `data` sichern. Thumbnails dürfen jederzeit gelöscht werden und werden bei Bedarf neu erzeugt.

## Verhalten und Grenzen

- Formate: JPEG, PNG, GIF (für Thumbnails das erste Bild). Kein WebP, kein Video.
- Thumbnails sind 320 px große Quadrat-Ausschnitte, die Ansicht 1400 px; beides JPEG, nie hochskaliert, nach EXIF gedreht, Transparenz wird weiß.
- Uploads über 60 Megapixel werden abgelehnt. Das ist keine harte RAM-Grenze.
- Ein Upload-Request darf bis 1 GiB groß sein.
- Dieselbe Datei kann in mehreren Alben liegen; die gespeicherte Datei wird erst mit dem letzten zugehörigen Foto gelöscht.
- Metadaten liegen im Speicher, bei jeder Änderung wird die ganze `gallery.json` neu geschrieben. Geeignet für private Sammlungen (zehntausende Fotos), nicht für sehr große.
- Nicht enthalten: mehrere Benutzer, private Alben, Kommentare, Bewertungen, EXIF-Anzeige, Verschieben von Fotos zwischen Alben, Wiederherstellen nach dem Löschen.

## Metadaten und Datenschutz

Fotos enthalten oft EXIF-Daten: GPS-Position, Aufnahmezeit, Kamera und Seriennummer, manchmal ein Vorschaubild, dazu XMP-/IPTC-Felder und Kommentare.

- Hochgeladene Dateien werden unverändert in `data/photos/` gespeichert.
- Thumbnails und Ansichtsbilder werden neu kodiert und enthalten keine Metadaten.
- Öffentliche Downloads der Originale werden im Fluss bereinigt: JPEG verliert EXIF, XMP, IPTC, MPF, Maker Notes, Kommentare und Daten hinter dem Bild; PNG verliert Text-, EXIF- und Zeit-Chunks; GIF verliert Kommentare und XMP. Die Pixel werden nicht neu kodiert, die Qualität bleibt gleich.
- Erhalten bleiben: ICC-Farbprofile, PNG-Transparenz und -Gamma, GIF-Animation und ein minimaler EXIF-Block nur mit der Orientierung.
- Lässt sich eine Datei nicht sicher verarbeiten, wird das Original nicht ausgeliefert (HTTP 422), statt Metadaten preiszugeben.
- Angemeldete Admins erhalten zusätzlich den Link „with metadata“ (`?raw=1`) mit der unveränderten Datei.
- `-keep-metadata` schaltet die Bereinigung für alle ab.
- Dateien auf der Platte und Backups behalten ihre Metadaten. Titel entsprechen zunächst dem Dateinamen, der selbst verräterisch sein kann; bei Bedarf ändern.

## Sicherheit

- Öffentlich: `/`, `/album/…`, `/photo/…`, `/img/…` (Originale ohne Metadaten), `/tag/…`, `/search`. Eine private Galerie braucht eine Zugangssperre vor der ganzen Anwendung.
- Admin-Aktionen erfordern ein Sitzungscookie (`HttpOnly`, `SameSite=Lax`, `Secure` bei HTTPS oder `X-Forwarded-Proto: https`). POST-Requests mit fremdem `Origin`-Header werden abgewiesen.
- Ein falsches Passwort wird nach 0,7 s beantwortet. Es gibt kein Limit: am Proxy begrenzen.
- Das Passwort wird zeitkonstant verglichen, steht aber im Klartext in der Umgebung. Die Env-Datei mit `chmod 600` bzw. Gruppenrechten schützen.
- Kein Logout fremder Sitzungen. HTTPS verwenden, nicht als root betreiben.

## systemd (optional)

```bash
sudo useradd --system --home /var/lib/gallery --shell /usr/sbin/nologin gallery
sudo install -d -o gallery -g gallery -m 750 /var/lib/gallery
sudo install -d -m 750 -g gallery /etc/gallery
sudo sh -c 'umask 037; echo "GALLERY_PASSWORD=langes-passwort" > /etc/gallery/env'
sudo cp gallery /usr/local/bin/gallery
sudo cp gallery.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now gallery
journalctl -u gallery -f
```

`ProtectHome=true` blendet Home-Verzeichnisse für den Dienst aus. `-import` manuell als Benutzer `gallery` mit einer Kopie der Fotos außerhalb von `/home` ausführen.

## Reverse Proxy

TLS am Proxy beenden und an `127.0.0.1:8080` weiterleiten. `X-Forwarded-Proto`, Cookies sowie `Origin`/`Host` unverändert durchreichen. Das Body-Limit des Proxys für Uploads erhöhen (z. B. nginx `client_max_body_size 1g`).

## Testen

Diese Version wurde nicht kompiliert oder ausgeführt (kein Go-Compiler in der Erstellungsumgebung). Zuerst `go vet ./...`, dann mit einer Kopie der Bilder prüfen:

- Anonyme Besucher sehen Alben und Fotos, aber keine Admin-Formulare; jedes `/admin/*`-POST leitet auf `/login`.
- Falsches Passwort liefert 401 und kein Cookie.
- Upload, Bearbeiten, Tags, Suche und Löschen funktionieren; Löschen entfernt Datei und Thumbnails.
- Ein gedrehtes Handyfoto (EXIF-Orientierung 6) erscheint aufrecht, Breite/Höhe sind vertauscht.
- Dieselbe Datei zweimal in ein Album hochladen wird abgelehnt; ebenso Nicht-Bilder.
- POST mit fremdem `Origin`-Header liefert 403.
- Ein heruntergeladenes Original enthält keine GPS-Daten (mit `exiftool` prüfen), erscheint aber aufrecht; der Admin-Link „with metadata“ liefert die unveränderte Datei.
- Nach einem Neustart sind alte Sitzungscookies ungültig.
