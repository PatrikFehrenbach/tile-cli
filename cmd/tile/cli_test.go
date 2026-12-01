package main

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// fakeServer mimics the blog API: PUT stores Markdown, GET returns it, lists posts.
type fakeServer struct {
	mu    sync.Mutex
	posts map[string]string
	auth  []string
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.URL.Path == "/api/v1/me/":
		io.WriteString(w, `{"email":"ada@example.com","organizations":[{"slug":"acme"}],"current_organization":{"slug":"acme"}}`)
	case r.URL.Path == "/api/v1/blog/":
		io.WriteString(w, `{"id":"1","title":"Acme News","is_public":true,"url":"https://acme.tile.md/blog/","feed_url":"https://acme.tile.md/blog/feed.xml"}`)
	case r.URL.Path == "/api/v1/blog/posts/":
		var parts []string
		for slug := range f.posts {
			parts = append(parts, `{"slug":"`+slug+`"}`)
		}
		io.WriteString(w, `{"results":[`+strings.Join(parts, ",")+`]}`)
	case strings.HasPrefix(r.URL.Path, "/api/v1/blog/posts/"):
		slug := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/blog/posts/"), "/")
		if r.Method == "PUT" {
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), "date: soon") {
				w.WriteHeader(400)
				io.WriteString(w, `["date 'soon' is not an ISO date like 2026-12-01."]`)
				return
			}
			f.posts[slug] = string(body)
			io.WriteString(w, `{"slug":"`+slug+`","state":"live","url":"https://acme.tile.md/blog/`+slug+`/"}`)
			return
		}
		w.Header().Set("Content-Type", "text/markdown")
		io.WriteString(w, f.posts[slug])
	default:
		w.WriteHeader(404)
		io.WriteString(w, `{"detail":"Not found."}`)
	}
}

func setup(t *testing.T) (*fakeServer, string) {
	t.Helper()
	fake := &fakeServer{posts: map[string]string{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	home := t.TempDir()
	t.Setenv("TILE_CONFIG", filepath.Join(home, "config.json"))
	t.Setenv("TILE_TOKEN", "")
	t.Setenv("TILE_SERVER", "")
	t.Setenv("TILE_ORG", "")
	if err := run([]string{"login", "--server", srv.URL, "--token", "secret-token"}); err != nil {
		t.Fatal(err)
	}
	return fake, home
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoginStoresTheTokenPrivately(t *testing.T) {
	fake, home := setup(t)
	info, err := os.Stat(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode %v", info.Mode().Perm())
	}
	if c := loadConfig(); c.Token != "secret-token" || c.Organization != "acme" {
		t.Fatalf("saved %+v", c)
	}
	if fake.auth[0] != "Token secret-token" {
		t.Fatalf("auth header %q", fake.auth[0])
	}
}

func TestBlogPushPullAndErrors(t *testing.T) {
	fake, home := setup(t)
	posts := filepath.Join(home, "posts")
	write(t, filepath.Join(posts, "first-post.md"), "---\ntitle: First\n---\nHello.\n")
	write(t, filepath.Join(posts, "2026", "notes.md"), "---\ntitle: Notes\nslug: release-notes\n---\nV2.\n")
	write(t, filepath.Join(posts, "README.md"), "# Not a post\n")
	write(t, filepath.Join(posts, ".drafts", "secret.md"), "# Hidden\n")

	if err := run([]string{"blog", "push", posts, "--dry-run"}); err != nil {
		t.Fatal(err)
	}
	if len(fake.posts) != 0 {
		t.Fatal("dry run sent posts")
	}
	if err := run([]string{"blog", "push", posts}); err != nil {
		t.Fatal(err)
	}
	if len(fake.posts) != 2 || !strings.Contains(fake.posts["release-notes"], "V2.") {
		t.Fatalf("posts %v", fake.posts)
	}
	target := filepath.Join(home, "pulled")
	if err := run([]string{"blog", "pull", target}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(target, "first-post.md")); !bytes.Contains(data, []byte("title: First")) {
		t.Fatalf("pulled %q", data)
	}
	write(t, filepath.Join(posts, "broken.md"), "---\ndate: soon\n---\n# Broken\n")
	err := run([]string{"blog", "push", posts})
	if err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("expected a failure, got %v", err)
	}
	os.Remove(filepath.Join(posts, "broken.md"))
	write(t, filepath.Join(posts, "dup.md"), "---\nslug: first-post\n---\nx\n")
	if err := run([]string{"blog", "push", posts}); err == nil || !strings.Contains(err.Error(), "both use the address") {
		t.Fatalf("expected duplicate address error, got %v", err)
	}
}

func TestPostSlug(t *testing.T) {
	cases := map[string][2]string{
		"Hello World.md": {"text", "hello-world"},
		"x.md":           {"---\nslug: 'Custom Slug'\n---\nbody", "custom-slug"},
		"y.md":           {"\uFEFF---\ntitle: t\n---\nbody", "y"},
	}
	for name, c := range cases {
		got, err := postSlug(name, c[0])
		if err != nil || got != c[1] {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, c[1])
		}
	}
	if _, err := postSlug("!!!.md", "x"); err == nil {
		t.Error("expected an error for an empty address")
	}
}

func TestArgsAndSafety(t *testing.T) {
	spec := Spec{Bools: []string{"merge"}, Values: []string{"message"}, Aliases: map[string]string{"m": "message"}, MaxArgs: 1}
	a, err := parseArgs([]string{"dir", "-m", "Fix", "--merge", "--org=acme"}, spec)
	if err != nil || a.Arg(0) != "dir" || a.Get("message") != "Fix" || !a.Bool("merge") || a.Get("org") != "acme" {
		t.Fatalf("parsed %+v, %v", a, err)
	}
	if _, err := parseArgs([]string{"--nope"}, Spec{MaxArgs: 0}); err == nil {
		t.Error("unknown option accepted")
	}
	for _, bad := range []string{"../x", "/etc/passwd", "a/../../b", "a\\b", ""} {
		if safeRel(bad) != "" {
			t.Errorf("safeRel(%q) accepted", bad)
		}
	}
	if safeRel("guides/install.md") != "guides/install.md" {
		t.Error("safeRel rejected a normal path")
	}
	if _, err := checkServer("http://example.com"); err == nil {
		t.Error("plain http to another host accepted")
	}
}

func TestBundle(t *testing.T) {
	data, err := bundle(map[string][]byte{"a.md": []byte("new")}, map[string][]byte{"a.md": []byte("old")})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "files/a.md,base/a.md" {
		t.Fatalf("zip %v", names)
	}
}
