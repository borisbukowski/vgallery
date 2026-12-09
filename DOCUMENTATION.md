# vgallery – Code Documentation

Technical reference for the Go sources of vgallery: a database-free web gallery for JPEG and static WebP files with public browsing and admin-only "move to trash".

Scope: `main.go` and the embedded template `gallery.html`. Requires Go 1.26 or newer, as set in `go.mod` (`os.Root` and `rand.Text` need Go 1.24).

## 1. Overview

```text
Browser ──HTTPS──> reverse proxy (Apache) ──HTTP──> vgallery (127.0.0.1:8080)
                                                      │
                          ┌───────────────────────────┼──────────────────────────┐
                          │                           │                          │
                   photo directory              derivative cache            htpasswd file
                  (read, trash moves, order file)         (thumbnails, previews)       (admin accounts)
```

- No database and no import step: the directory tree is read on every page request.
- Subdirectories are albums; images are `.jpg`, `.jpeg`, `.webp` (case-insensitive).
- Thumbnails and previews are generated on first request and stored in a cache directory outside the photo tree.
- The public gallery needs no login. Only the admin routes (`POST /trash`, `POST /admin/order`) require an admin session.
- The HTML template is embedded with `//go:embed gallery.html`; changing it requires a rebuild.

## 2. Command-line flags

| Flag | Default | Meaning |
|---|---|---|
| `-dir` | `/var/www/vgallery` | Photo root. Needs write access for trash moves and the album order file. |
| `-listen` | `127.0.0.1:8080` | HTTP listen address. |
| `-cache` | user cache dir + `/vgallery` | Derivative cache; must be outside `-dir`. |
| `-title` | `Fotogalerie` | Page title. |
| `-thumb` | `480` | Maximum thumbnail edge in pixels. |
| `-preview` | `1920` | Maximum preview edge in pixels; must be ≥ `-thumb`. |
| `-workers` | `2` | Maximum concurrent image conversions. |
| `-max-pixels` | `60000000` | Maximum source pixels per image. |
| `-cache-days` | `90` | Days unused derivatives stay in the cache before the janitor removes them. `0` disables pruning. |
| `-secure-cookie` | `true` | Sets the `Secure` flag on the admin cookie. Disable only for local HTTP tests. |
| `-htpasswd` | `/etc/vgallery/htpasswd` | Apache htpasswd file with bcrypt entries. Under systemd it can be `%d/htpasswd` (see section 12). |

`~` and `~/…` are expanded in `-dir`, `-cache`, and `-htpasswd`.

The HTTP server uses `ReadHeaderTimeout` 10 s, `IdleTimeout` 60 s and `MaxHeaderBytes` 1 MiB. There is no read or write timeout. SIGTERM and SIGINT trigger a graceful shutdown with a 10 s deadline; in-memory sessions are lost in any case.

## 3. HTTP routes

| Route | Auth | Handler | Purpose |
|---|---|---|---|
| `GET /{$}` | public | `browse` | Album or folder view (HTML). `p` selects the folder. |
| `GET /thumb?p=…` | public | `derivative` | Cached JPEG thumbnail. |
| `GET /preview?p=…` | public | `derivative` | Cached JPEG preview. |
| `GET /original?p=…` | public | `original` | Unmodified source file, including any EXIF/GPS data. |
| `GET /admin/login` | Basic auth | `adminLogin` | Verifies credentials, sets session cookie, redirects to `/`. |
| `POST /trash?p=…` | session + CSRF | `requireAdmin(trashImage)` | Moves an image to `.trash`. |
| `POST /admin/order?p=…` | session + CSRF | `requireAdmin(saveOrder)` | Saves the album order of folder `p` (JSON array of names). |
| `GET /robots.txt` | public | inline | `Disallow: /` for all crawlers. |

All responses go through a wrapper that adds `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, and a Content-Security-Policy (`default-src 'self'`, `connect-src 'self'`, `img-src 'self'`, `object-src 'none'`, `base-uri 'none'`, `frame-ancestors 'none'`; script-src and style-src are `'none'`). The gallery page replaces that policy with one in which its inline script and style are whitelisted by a per-response nonce (`script-src 'nonce-…'`, `style-src 'nonce-…'`); inline event handlers and other inline scripts are therefore blocked everywhere. External resources such as images from other hosts are always blocked.

## 4. Global state

| Variable | Type | Role |
|---|---|---|
| `root` | `*os.Root` | Confines all photo-tree file access to the photo directory. |
| `cache` | `string` | Resolved absolute cache path. |
| `thumb`, `preview`, `maxPixels` | numbers | Rendering configuration. |
| `slots` | `chan struct{}` | Counting semaphore limiting concurrent conversions to `-workers`. |
| `cacheDays` | `int` | Days an unused derivative stays in the cache; `0` keeps everything. Set from `-cache-days`. |
| `locks` | `[128]sync.Mutex` | Striped locks; one is selected by the first byte of the cache key. |
| `trashMu` | `sync.Mutex` | Serializes trash moves. |
| `orderMu` | `sync.Mutex` | Serializes writes of the album order file. |
| `csrfToken` | `string` | Random token generated at startup; shared by all sessions. |
| `adminPasswords` | `map[string][]byte` | Username → bcrypt hash, loaded once at startup. |
| `sessions` | `map[string]time.Time` | Session token → expiry; in memory only. |
| `page` | `*template.Template` | Parsed embedded `gallery.html`. |

## 5. Data types

`Item` describes one entry in a folder: `Name`, `Link` (album URL), `Thumb`, `Preview`, `Original`, `Trash` (all URLs with an escaped `p` query parameter), and `Album`.

`Page` is the template input: `Admin`, `OrderURL`, `CSRFToken`, `Nonce`, `Title`, `Current`, `Parent`, `HasParent`, and `Items`.

## 6. Functions

### Path handling

- `expand(p)`: expands a leading `~`.
- `supported(p)`: checks the extension only. The decoded format is verified later in `render`.
- `link(route, p)`: builds `route?p=<escaped path>`.
- `requestPath(r)`: reads and validates `p`.
  - Empty or `.` means the root.
  - Rejects backslashes and anything failing `fs.ValidPath` (absolute paths, `..`, empty components).
  - Rejects any component starting with `.`, which blocks `.trash` and other hidden entries on every route.
  - Walks every path component with `root.Lstat` and rejects missing paths and symlinks.
  - Returns the path in native separators.
- `regular(p)`: stats the file; it must be a regular file with a supported extension.

### Listing

- `albumCover(dir)`: the lexicographically greatest supported, non-hidden, non-symlink image directly inside the folder. This is the first image of the album view, because images are listed by name in descending order. Returns a `/thumb` URL, or an empty string if there is none.
- `hasImages(dir)`: recursively reports whether a folder or visible subfolder contains a supported image. Albums without images are hidden.
- `browse`: lists a folder and renders the template.
  - Skips hidden entries and symlinks.
  - Shows folders as albums only if `hasImages` is true.
  - Sorts with `sortItems`: albums before images; albums in the saved order (see "Album order"), unlisted albums and all images by name in descending order.
  - Sends `Cache-Control: no-store` and `Vary: Cookie`, because admin controls depend on the session.

### Album order

The order of albums is stored per folder in `.vgallery-order.txt` (constant `orderFileName`): one folder name per line, taken literally, no comments. The leading dot hides it from every route.

- `readOrder(dir)`: returns the names without duplicates. A missing, oversized (> `maxOrderBytes` = 1 MiB) or non-regular file means "no manual order".
- `sortItems(items, order)`: albums first; listed albums keep the file order, unlisted ones follow by name descending; images always by name descending.
- `visibleAlbums(dir)`: the album names `browse` would show (not hidden, not symlinks, no line breaks in the name, `hasImages`).
- `saveOrder`: for `POST /admin/order`. Validates the path, reads a JSON array (limit 1 MiB, no trailing data) and, under `orderMu`, requires it to contain exactly the currently visible albums once each; otherwise it answers `409` ("Folder list changed; reload the page"). It writes `.order-<random>.tmp` in the same folder (`O_EXCL`, `0644`), renames it over the order file and answers `204`. On failure the temporary file is removed and the error is logged.

### Image delivery

- `original`: validates the path and serves the file with `http.ServeContent`. Sets `Cache-Control: private, no-cache, must-revalidate` and a weak ETag derived from root, path, size, and modification time. `ServeContent` supplies `Last-Modified`, range requests, and `304` handling.
- `derivative`: serves `/thumb` or `/preview`.
  1. Computes the cache key (section 7).
  2. Takes the striped lock for that key.
  3. If the requested cache file is missing, waits for a free worker slot (or aborts if the client disconnects) and calls `render`.
  4. Releases the lock and serves the cached JPEG with `no-cache`-style headers and ETag `W/"<key>-thumb.jpg"` or `W/"<key>-preview.jpg"`.
  - Render failures return `422` and are logged as `render "<path>": <error>`.
- `render(p, st, small, large)`: converts one source into both sizes.
  1. Reads the dimensions with `image.DecodeConfig`.
  2. Rejects formats other than JPEG and WebP, and images above `-max-pixels`. The check uses division to avoid overflow.
  3. Rewinds and decodes with EXIF orientation applied.
  4. Flattens transparency onto white.
  5. Writes the preview, then the thumbnail, using `imaging.Fit` with Lanczos resampling (never upscales).
  6. Re-stats the source. If size or modification time changed during rendering, removes both outputs and returns an error.
- `saveJPEG(name, img)`: encodes at quality 85 into a temporary file in the cache directory, then renames it into place, so readers never see partial files.

### Authentication and sessions

- `loadAdminCredentials(name)`: returns the bcrypt entries from the htpasswd file or an error on any problem (missing file, malformed or duplicate entry, non-bcrypt hash, no users). Only bcrypt (`$2a$`, `$2b$`, `$2y$`) is accepted; create entries with `htpasswd -B`.
- `adminLogin`: checks Basic-auth credentials with `bcrypt.CompareHashAndPassword`. On success it creates a random token, stores it with an eight-hour expiry (pruning expired sessions), sets the `vgallery_admin` cookie (`HttpOnly`, `SameSite=Strict`, `Secure` per flag), and redirects to `/`. On failure it answers `401` with a `WWW-Authenticate` challenge.
- `isAdmin(r)`: validates the session cookie and removes expired sessions.
- `requireAdmin(next)`: wraps a handler. Requires a valid session (`401` otherwise) and a matching `X-CSRF-Token` header (`403` otherwise). It does not send a Basic-auth challenge, so background `fetch` calls fail cleanly.

### Trash

`trashImage` moves an original without decoding it, so damaged files work too.

1. Takes `trashMu` and validates the path with `requestPath` and `regular`.
2. Creates `.trash` if needed and refuses to use it if it is a symlink or not a directory.
3. Creates a fresh directory `.trash/<UTC timestamp>-<random id>` (`0700`) and never reuses existing entries.
4. Writes `original-path.txt` containing the previous relative path.
5. Renames the image into that directory. There is no copy-and-delete fallback, so moves across filesystems fail.
6. If anything fails, the unused metadata file and directory are removed. Success returns `204`.

There is no automatic emptying, restore function, or permanent delete. To restore an image, move it back to the path in `original-path.txt`.

## 7. Cache design

The cache key is the SHA-256 of

```text
v1:<root name>:<relative path>:<size>:<mtime in ns>:<thumb size>:<preview size>
```

Files are stored as `<hex key>-thumb.jpg` and `<hex key>-preview.jpg` in the cache directory.

- Changing a file's size or modification time, or the `-thumb`/`-preview` settings, produces a new key.
- A replacement with identical size and modification time is not detected.
- Old variants are removed by a janitor (`sweepLoop`, hourly): derivatives unused for `-cache-days` are deleted; render temporaries (`.render-…`) older than 24 hours count as crashed and are always removed. Every cache hit updates the file's modification time, so access time drives retention; files that are not gallery derivatives are never touched.
- A janitor sweep between the stat and open of a derivative causes a failed request and re-render at worst.
- Both sizes are written by one `render` call, but `derivative` checks only the requested file. A missing thumbnail is regenerated even if the preview exists.
- The key is computed in `derivative`; any tool that pre-generates the cache must use the identical formula.

## 8. Concurrency

- Handlers run concurrently, one goroutine per request.
- A per-key striped lock prevents duplicate rendering of the same image. Different images can share a lock (128 stripes) and then serialize.
- The `slots` channel caps the number of simultaneous conversions. While waiting for a slot the request still holds its stripe lock.
- Session data is protected by `sessionMu`; trash operations by `trashMu`; order file writes by `orderMu`.
- Rendering continues once started, even if the client disconnects. Only the wait for a slot observes cancellation.
- On SIGTERM or SIGINT the server stops accepting connections and waits up to 10 s for running requests; conversions still running after that are interrupted.

## 9. Template (`gallery.html`)

- Server-rendered with `html/template`, so values are context-escaped.
- A CSS block and an inline script live in the same file (whitelisted by the per-response nonce in the CSP).
- Albums render as links; images render as buttons carrying `data-preview`, `data-original`, `data-trash`, and `data-name`.
- When `Admin` is true, an order panel (`<details>`, `data-url` = `OrderURL`) lists the albums with up/down buttons. "Reihenfolge speichern" sends the names as JSON with the `X-CSRF-Token` header and reloads the page on success. The script removes the panel when the folder has fewer than two albums.
- The lightbox (`<dialog>`) supports previous/next buttons, arrow keys, Home/End, and Escape.
- When `Admin` is true, a "move to trash" button appears. It confirms, sends `POST` with the `X-CSRF-Token` header, and removes the image from the page only after a successful response. The viewer is locked while the request runs.
- The footer shows the photo copyright line (author and e-mail) and a link to the project repository.

## 10. Security model

Controls present in the code:

- `os.Root` confines file access to the photo tree.
- Paths are validated; hidden components and symlinks are rejected.
- Admin passwords are stored as bcrypt hashes; the server refuses to start with missing or invalid credentials.
- Trash and order requests need a session cookie and a CSRF token. The cookie is `HttpOnly` and `SameSite=Strict`.
- Rendering has size, pixel, and concurrency limits.

Known limitations:

- Browsing and `/original` are public, including EXIF/GPS data. Protect the whole site at the proxy if the photos are private.
- Basic authentication sends credentials with every login request. Use HTTPS.
- There is no login rate limiting; apply it at the reverse proxy.
- There is no logout. Sessions last eight hours and disappear on restart.
- The CSRF token is one per process, not one per session.
- Every account in the htpasswd file is a full admin.
- Credentials are read only at startup; changes need a restart. With `LoadCredential` the service also gets its private copy only at start.
- Do not let untrusted local users modify the photo tree while the service runs.
- ETags are metadata-based and weak, not content hashes.

## 11. Extending the code

- **New image format:** add the extension to `supported`, import the decoder, and extend the format check in `render`.
- **Different sizes:** change `-thumb`/`-preview`; new keys are created automatically.
- **Permanent delete or restore:** add a new admin route behind `requireAdmin` and validate paths with `requestPath`.
- **Per-session CSRF tokens:** store the token in the `sessions` entry instead of the global variable.
- **Pre-generating the cache:** reuse `render` and the exact key formula from `derivative`; do not run it concurrently with the service against the same cache.

## 12. Build, test, run

```bash
go mod tidy
gofmt -l .
go vet ./...
go test ./...
CGO_ENABLED=0 go build -trimpath -o vgallery .

./vgallery -dir /srv/photos -cache /var/cache/vgallery \
    -listen 127.0.0.1:8080 -htpasswd /etc/vgallery/htpasswd
```

`main_test.go` covers the pure and security-critical helpers: extension filtering (`supported`), path validation (`requestPath`), album ordering (`readOrder`, `sortItems`), htpasswd parsing (`loadAdminCredentials`), and the cache janitor (`isDerivative`, `sweepCache`). Tests set the package-level `root` global with a temp directory; the helpers `tempRoot` and `pathRequest` build the fixtures.

Under systemd the unit shipped as `vgallery.service` passes the password file with `LoadCredential=htpasswd:/etc/vgallery/htpasswd` and starts the program with `-htpasswd %d/htpasswd` (`%d` is the credentials directory; systemd ≥ 247). The source file can stay `root:root`, mode `600`; the service user gets a private runtime copy.

The optional units `vgallery-restart.path` and `vgallery-restart.service` restart the service after a deployment: the path unit watches `/opt/vgallery/vgallery` (`PathChanged=`) and triggers the oneshot service, which runs `systemctl restart vgallery.service` as root. Deploy with `install -m 755`, which replaces a running binary without "text file busy". The restart ends all sessions and triggers the graceful shutdown described in section 8. Changes to the htpasswd file or to unit files are not watched.

Manual checks after changes:

1. `/thumb`, `/preview`, and `/original` return `200`, valid images, and `Cache-Control`/`ETag` headers.
2. A request with a matching `If-None-Match` returns `304`.
3. `POST /trash` without a session returns `401`; with a session but no token it returns `403`.
4. Requests for `.trash`, `..`, and symlink paths are rejected.
5. A moved image appears under `.trash/<id>/` with its `original-path.txt`.
6. Admin controls (trash button, order panel) are hidden when not logged in.
7. `POST /admin/order` without a session returns `401`; without the token `403`; with a list that misses or adds a folder `409`.
8. A saved order creates a hidden `.vgallery-order.txt`; it is not reachable via any route and no `.order-*.tmp` stays behind.
