# vgallery

Deutsch: [README_de.md](README_de.md)

A lightweight Go web gallery for JPEG and static WebP files. No database, no import: subdirectories are albums.

- The gallery and the original files are public.
- Only moving images to the trash requires admin login.

## Build

Requirement: Go ≥ 1.26 (as in `go.mod`; internet access for modules on the first build).

```bash
CGO_ENABLED=0 go build -trimpath -o vgallery .
```

`gallery.html` is embedded at build time, so rebuild after template changes. Run the unit tests with `go test ./...`.

## Admin access

On startup the app reads `/etc/vgallery/htpasswd` (use `-htpasswd` for another path).

- bcrypt entries only (`htpasswd -B`).
- All users have the same admin rights.
- A missing, empty or invalid file prevents startup.
- Changes require a restart, which also ends all sessions.

Setup (Debian/Ubuntu; the shipped unit runs the service as `www-data`):

```bash
sudo apt install apache2-utils
sudo install -d -m 755 /etc/vgallery
sudo sh -c 'umask 077; htpasswd -cB /etc/vgallery/htpasswd boris'
sudo install -d -o www-data -g www-data -m 750 /var/www/vgallery
```

The password file stays `root:root` with mode `600`: the shipped unit hands it to the service with `LoadCredential` (see "systemd"). If you start the program without systemd, make the file readable by the user that runs it. If your photos already exist, give that user read and write access to them instead of creating the directory.

`-c` creates the file anew and overwrites an existing one. To add users or change passwords, omit `-c` and restart the service.

## Running

Locally over HTTP, without the system paths used by default:

```bash
htpasswd -cB ./htpasswd admin
./vgallery -dir ~/Pictures -cache /tmp/vgallery-cache -htpasswd ./htpasswd \
    -listen 127.0.0.1:8080 -secure-cookie=false
```

Behind an HTTPS reverse proxy:

```bash
./vgallery -cache /var/cache/vgallery -listen 127.0.0.1:8080 \
    -workers 2 -thumb 480 -preview 1920 -title "My Photos"
```

| Option | Default | Meaning |
|---|---|---|
| `-dir` | `/var/www/vgallery` | Photo directory (write access needed for trash) |
| `-listen` | `127.0.0.1:8080` | Listen address |
| `-cache` | user cache dir/vgallery | Cache, outside the photo root |
| `-title` | `Fotogalerie` | Gallery title |
| `-thumb` / `-preview` | 480 / 1920 | Maximum edge length in px |
| `-workers` | 2 | Concurrent conversions |
| `-max-pixels` | 60000000 | Maximum pixels per image |
| `-cache-days` | 90 | Days unused derivatives stay in cache (0 disables pruning) |
| `-secure-cookie` | `true` | Cookie over HTTPS only; disable only locally |
| `-htpasswd` | `/etc/vgallery/htpasswd` | Password file |

The proxy must forward `Authorization` headers and cookies.

## Login and security

- Public: `/`, `/thumb`, `/preview`, `/original`.
- Log in via "Admin anmelden" (`/admin/login`) using HTTP Basic Auth. The server then sets a session cookie (`HttpOnly`, `SameSite=Strict`, `Secure`).
- Sessions live in RAM and last 8 hours. A restart ends them.
- `POST /trash` and `POST /admin/order` check session and CSRF token in the backend.
- There are no roles, no logout and no login rate limit.
- Basic Auth is not encrypted: use HTTPS. For internet exposure, rate-limit login attempts at the proxy.
- Login does not protect images from being read. A private gallery needs an access barrier in front of the whole application.
- Originals are served including EXIF/GPS data.
- Do not run as root.

## Trash

1. Log in as admin and open an image in the preview.
2. Choose "In den Papierkorb" (move to trash) and confirm.

The original is moved within the photo root, not deleted:

```text
/var/www/vgallery/
  Urlaub/Strand.jpg
  .trash/
    <UTC-timestamp>-<random-id>/
      Berge.webp
      original-path.txt   # e.g. Urlaub/Berge.webp
```

- `.trash` is hidden in the gallery and not retrievable.
- There is no automatic emptying, no permanent deletion and no restore in the UI.
- To restore: read the path from `original-path.txt`, move the file back manually (never overwrite), reload the gallery.
- Moving uses rename. Across filesystem boundaries (e.g. mounted subdirectories) it fails.
- Old thumbnails and previews stay in the cache until they have gone unused for `-cache-days` days.
- The trash is not a backup.

## Album order

Albums are sorted by name (descending) by default. In a folder with at least two albums, logged-in admins get the panel "Alben sortieren (Admin)": move albums up or down and save with "Reihenfolge speichern".

- The order is stored per folder in the hidden text file `.vgallery-order.txt` inside the photo tree: one folder name per line, taken literally.
- Albums that are not listed (for example new folders) follow the listed ones in the default order. Images always use the default order.
- Only albums that are shown (with at least one image) can be ordered. If folders were added or removed in the meantime, saving fails with "Folder list changed; reload the page".
- Saving needs write permission on that folder: a temporary `.order-<id>.tmp` is written and renamed. The request checks session and CSRF token.
- The file is hidden in the gallery and not retrievable, is limited to 1 MiB, and belongs in your backup. Deleting it restores the default order.

## Behavior and limits

- Formats: JPG, JPEG, static WebP (case-insensitive). No animated WebP.
- The directory is re-read on every request.
- Thumbnails and previews are JPEG (transparency becomes white), created on first request, never upscaled, EXIF-rotated.
- Cache key: path, size, mtime and target sizes. If an image changes with identical size and mtime, clear the cache.
- A janitor removes derivatives that were not requested for `-cache-days` days (default 90, `0` disables it) and leftover render temporaries older than 24 hours. Every cache hit renews the file's age. The cache may also be deleted while the service is stopped.
- The pixel limit is not a hard RAM limit.
- Hidden paths and symlinks are rejected even on direct requests. `os.Root` confines file access to the photo root.
- Use trusted local collections only.
- Broken files stay visible but get no thumbnail.
- Not included: uploads, comments, search, Piwigo compatibility.

## Customization and license

- The interface is German. All page texts, including the footer with the photo copyright line, live in `gallery.html`; edit them before publishing your own gallery and rebuild.
- License: GNU GPL v2, see `LICENSE`.

## systemd (optional)

Copy the binary to `/opt/vgallery/vgallery`. The shipped unit runs it as `www-data` (`User=` and `Group=`; change them for a dedicated user and adjust the owners in the setup commands above). TLS terminates at the reverse proxy.

Notes:

- The service needs read and traverse permissions on the photos. For the trash it also needs write permissions on source directories, the photo root and `.trash`. Saving the album order needs write permission on the affected folder.
- The shipped unit passes the password file with `LoadCredential=htpasswd:/etc/vgallery/htpasswd` and starts the program with `-htpasswd %d/htpasswd` (systemd ≥ 247). systemd reads the file as root and gives the service a private copy, so it can stay `root:root` with mode `600`. Without `LoadCredential` the file must be readable by the service user. It must not be inside the photo root. Changes need a restart, because the copy is made at start.
- Read-only mounts or sandbox rules for `/var/www/vgallery` prevent trash actions. `ReadWritePaths` does not replace Unix permissions.

The shipped unit already sets `ReadWritePaths=/var/www/vgallery`. For a custom unit, add it with:

```bash
sudo systemctl edit vgallery
```

```ini
[Service]
ReadWritePaths=/var/www/vgallery
```

First installation:

```bash
sudo cp vgallery.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now vgallery
```

After changes:

```bash
sudo systemctl daemon-reload
sudo systemctl restart vgallery
journalctl -u vgallery -f
```

Automatic restart after a binary update (optional):

`vgallery-restart.path` watches `/opt/vgallery/vgallery` and starts `vgallery-restart.service`, a oneshot unit that runs `systemctl restart vgallery.service` as root. Change `PathChanged=` if the binary lives elsewhere.

```bash
sudo cp vgallery-restart.path vgallery-restart.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now vgallery-restart.path
```

Deploy a new build with `install`, which replaces a running binary without "text file busy":

```bash
sudo install -m 755 vgallery /opt/vgallery/vgallery
```

- The restart ends all admin sessions; running requests get up to 10 seconds to finish.
- If the new binary fails to start, the service stays down: check `journalctl -u vgallery -f`.
- Only the binary is watched. Changes to the htpasswd file or to a unit file still need a manual `systemctl restart vgallery` (plus `daemon-reload` after unit changes).
- Status: `systemctl status vgallery-restart.path`.

## Testing

Before first use and after changes, test with a copy of your images:

- Without login, the gallery and originals are reachable and the trash button is absent.
- `POST /trash` is rejected without a session or without a valid CSRF token.
- Login over HTTPS works with the secure cookie.
- An action moves only the chosen image and creates `original-path.txt`.
- `.trash`, hidden paths and symlinks are unreachable via HTTP.
- Missing write permissions and cross-filesystem moves return an error.
- After a restart, old session cookies are invalid.
- With the restart path unit enabled, replacing `/opt/vgallery/vgallery` restarts the service within a few seconds.
- On a fresh install that follows the setup section, `www-data` can list the gallery and move an image to the trash.
- Saving the album order writes `.vgallery-order.txt`, the order is applied after reload, and adding or removing a folder in between returns "Folder list changed".
