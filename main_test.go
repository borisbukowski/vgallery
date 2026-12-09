package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// tempRoot builds a photo tree and points the root global at it. Tree keys are
// slash paths; a trailing "/" creates a directory, anything else a file with
// the given content.
func tempRoot(t *testing.T, tree map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range tree {
		full := filepath.Join(dir, filepath.FromSlash(name))

		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	old := root
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	root = r
	t.Cleanup(func() { root = old; r.Close() })

	return dir
}

// pathRequest builds a GET request whose p parameter holds the given value.
func pathRequest(p string) *http.Request {
	req := httptest.NewRequest("GET", "http://localhost/", nil)
	req.URL.RawQuery = "p=" + p
	return req
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSupported(t *testing.T) {
	for _, p := range []string{"a.jpg", "a.jpeg", "a.JPG", "a.webp", "sub/jpg.webp"} {
		if !supported(p) {
			t.Errorf("supported(%q) = false, want true", p)
		}
	}
	for _, p := range []string{"a.png", "a", "a.jpg.txt", "a.jpgx", "a.WebpX", "a.webp.txt"} {
		if supported(p) {
			t.Errorf("supported(%q) = true, want false", p)
		}
	}
}

func TestRequestPath(t *testing.T) {
	dir := tempRoot(t, map[string]string{
		"album/":                 "",
		"album/beginnings.jpg":   "data",
		"album/empty/nested.jpg": "",
		"album/.hidden.jpg":      "data",
	})

	// Symlinks inside the root must be rejected on every route.
	symlinks := map[string]string{
		"sym.jpg":       filepath.Join(dir, "album", "beginnings.jpg"),
		"symdir":        filepath.Join(dir, "album"),
		"album/sym.jpg": filepath.Join(dir, "album", "beginnings.jpg"),
	}
	for link, target := range symlinks {
		if err := os.Symlink(target, filepath.Join(dir, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct{ raw, want string }{
		{"", "."},
		{".", "."},
		{"album", "album"},
		{"album/beginnings.jpg", "album/beginnings.jpg"},
	} {
		got, err := requestPath(pathRequest(tc.raw))
		if err != nil {
			t.Errorf("requestPath(%q): %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("requestPath(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	for _, raw := range []string{
		"../escape",
		"a/../b",
		`no\pe`,
		".trash",
		".trash/x.jpg",
		"album/.hidden.jpg",
		".vgallery-order.txt",
		"missing.jpg",
		"missing/nested.jpg",
		"sym.jpg",
		"symdir/beginnings.jpg",
		"album/sym.jpg",
	} {
		if _, err := requestPath(pathRequest(raw)); err == nil {
			t.Errorf("requestPath(%q) accepted; want error", raw)
		}
	}
}

func TestAlbumCover(t *testing.T) {
	dir := tempRoot(t, map[string]string{
		"album/a.jpg":  "data",
		"album/n.webp": "data",
		"album/z.jpg":  "data",
		"album/.h.jpg": "data",
		"album/sub/":   "",
		"empty/":       "",
	})
	if err := os.Symlink(
		filepath.Join(dir, "album", "z.jpg"),
		filepath.Join(dir, "album", "link.jpg"),
	); err != nil {
		t.Fatal(err)
	}

	// Browse sorts images in descending order, so the cover must be z.jpg.
	if got, want := albumCover("album"), link("/thumb", "album/z.jpg"); got != want {
		t.Errorf("albumCover(%q) = %q, want %q", "album", got, want)
	}
	if got := albumCover("empty"); got != "" {
		t.Errorf("albumCover(empty) = %q, want empty", got)
	}
	if got := albumCover("missing"); got != "" {
		t.Errorf("albumCover(missing) = %q, want empty", got)
	}
}

func TestCsp(t *testing.T) {
	if got := csp(""); !strings.Contains(got, "script-src 'none'") {
		t.Errorf("csp(\"\") = %q, want script-src 'none'", got)
	}
	got := csp("abc")
	for _, want := range []string{
		"script-src 'nonce-abc'",
		"style-src 'nonce-abc'",
		"'self'",
		"object-src 'none'",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("csp(abc) = %q, want it to contain %q", got, want)
		}
	}
}

func TestReadOrder(t *testing.T) {
	dir := tempRoot(t, map[string]string{
		"ordered/":        "",
		"empty/":          "",
		"big/":            "",
		"linked/":         "",
		"linked/real.txt": "",
	})

	big := strings.Repeat("a\n", maxOrderBytes/2+2)
	ordered := filepath.Join(dir, "ordered", orderFileName)
	if err := os.WriteFile(ordered,
		[]byte("zulu\nalpha\nalpha\n\ngamma\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big", orderFileName),
		[]byte(big), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(
		filepath.Join(dir, "linked", "real.txt"),
		filepath.Join(dir, "linked", orderFileName),
	); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		folder string
		want   []string
	}{
		{"ordered", []string{"zulu", "alpha", "gamma"}},
		{"empty", nil},
		{"big", nil},
		{"linked", nil},
		{"missing", nil},
	} {
		got := readOrder(tc.folder)
		if !equalStrings(got, tc.want) {
			t.Errorf("readOrder(%q) = %q, want %q", tc.folder, got, tc.want)
		}
	}
}

func TestSortItems(t *testing.T) {
	items := []Item{
		{Name: "3"},
		{Name: "z", Album: true},
		{Name: "1"},
		{Name: "m", Album: true},
		{Name: "a", Album: true},
	}

	sortItems(items, []string{"a", "m"})

	var got []string
	for _, item := range items {
		got = append(got, item.Name)
	}
	want := []string{"a", "m", "z", "3", "1"}
	if !equalStrings(got, want) {
		t.Errorf("sortItems order = %q, want %q", got, want)
	}
}

func TestLoadAdminCredentials(t *testing.T) {
	hash := func(pw string) string {
		h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		return string(h)
	}

	missing := filepath.Join(t.TempDir(), "nope")

	for _, tc := range []struct {
		name    string
		content string
	}{
		{"empty file", ""},
		{"comment only", "# nothing here\n"},
		{"no colon", "boris\n"},
		{"empty user", ":" + hash("pw") + "\n"},
		{"duplicate user",
			"boris:" + hash("a") + "\nboris:" + hash("b") + "\n"},
		{"plaintext entry", "boris:secret"},
		{"non-bcrypt hash", "boris:" + strings.Repeat("x", 60)},
		{"invalid bcrypt cost", "boris:$2a$99$" + strings.Repeat("a", 53)},
		{"missing file", ""},
	} {
		name := tc.name

		path := filepath.Join(t.TempDir(), "htpasswd")
		if tc.name != "missing file" {
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
		} else {
			path = missing
		}

		if _, err := loadAdminCredentials(path); err == nil {
			t.Errorf("loadAdminCredentials(%s) accepted; want error", name)
		}
	}

	path := filepath.Join(t.TempDir(), "htpasswd")
	content := "# comment\nboris:" + hash("pw1") + "\n\nmaria:" + hash("pw2") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	users, err := loadAdminCredentials(path)
	if err != nil {
		t.Fatalf("loadAdminCredentials: %v", err)
	}
	if _, ok := users["boris"]; !ok {
		t.Error("boris missing from credentials")
	}
	if _, ok := users["maria"]; !ok {
		t.Error("maria missing from credentials")
	}
	if len(users) != 2 {
		t.Errorf("got %d users, want 2", len(users))
	}
}

func TestIsDerivative(t *testing.T) {
	hex := strings.Repeat("ab", 32)

	for _, name := range []string{hex + "-thumb.jpg", hex + "-preview.jpg"} {
		if !isDerivative(name) {
			t.Errorf("isDerivative(%q) = false, want true", name)
		}
	}
	for _, name := range []string{
		hex + "-other.jpg",
		strings.Repeat("ab", 31) + "-thumb.jpg",
		strings.Repeat("ag", 32) + "-thumb.jpg",
		"short-thumb.jpg",
		"readme.txt",
		".render-123456",
	} {
		if isDerivative(name) {
			t.Errorf("isDerivative(%q) = true, want false", name)
		}
	}
}

func TestSweepCache(t *testing.T) {
	oldCacheDays := cacheDays
	cacheDays = 90
	t.Cleanup(func() { cacheDays = oldCacheDays })

	dir := t.TempDir()
	now := time.Now()

	type entry struct {
		name string
		age  time.Duration
		gone bool
	}
	for _, e := range []entry{
		{strings.Repeat("ab", 32) + "-thumb.jpg", 100 * 24 * time.Hour, true},
		{strings.Repeat("cd", 32) + "-preview.jpg", 100 * 24 * time.Hour, true},
		{strings.Repeat("ef", 32) + "-thumb.jpg", 24 * time.Hour, false},
		{strings.Repeat("12", 32) + "-preview.jpg", time.Hour, false},
		{".render-old", 48 * time.Hour, true},
		{".render-new", time.Hour, false},
		{"readme.txt", 100 * 24 * time.Hour, false},
		{strings.Repeat("ab", 32) + ".jpg", 100 * 24 * time.Hour, false},
	} {
		path := filepath.Join(dir, e.name)
		if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
		mod := now.Add(-e.age)
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}

	sweepCache(dir, now)

	for _, e := range []entry{
		{strings.Repeat("ab", 32) + "-thumb.jpg", 0, true},
		{strings.Repeat("cd", 32) + "-preview.jpg", 0, true},
		{strings.Repeat("ef", 32) + "-thumb.jpg", 0, false},
		{strings.Repeat("12", 32) + "-preview.jpg", 0, false},
		{".render-old", 0, true},
		{".render-new", 0, false},
		{"readme.txt", 0, false},
		{strings.Repeat("ab", 32) + ".jpg", 0, false},
	} {
		_, err := os.Stat(filepath.Join(dir, e.name))
		if e.gone && err == nil {
			t.Errorf("%q still present after sweep", e.name)
		}
		if !e.gone && err != nil {
			t.Errorf("%q removed by sweep: %v", e.name, err)
		}
	}
}
