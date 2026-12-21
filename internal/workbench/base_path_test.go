package workbench

import (
	"bytes"
	"image/color"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestNormalizeBasePath(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
		ok    bool
	}{
		{"", "", true},
		{"/", "", true},
		{"/moss", "/moss", true},
		{"/moss/", "/moss", true},
		{"moss", "", false},
		{" /moss", "", false},
		{"/moss//x", "", false},
		{"/moss/../x", "", false},
		{"/moss?x=1", "", false},
		{"/moss%2fx", "", false},
	} {
		got, err := NormalizeBasePath(test.input)
		if (err == nil) != test.ok || got != test.want {
			t.Errorf("NormalizeBasePath(%q) = %q, %v; want %q, ok=%v", test.input, got, err, test.want, test.ok)
		}
	}
}

func TestSameOriginFramingMustBeExplicitlyEnabled(t *testing.T) {
	m, _ := fixture(t)
	assets := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><html><head></head><body>app</body></html>")},
	}
	request := func(options ServerOptions) string {
		s, err := NewServerWithOptions(m, assets, "agent.localhost:17880", "", options)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodGet, "http://agent.localhost:17880/moss/", nil)
		r.RemoteAddr = "127.0.0.1:12345"
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("page: %d %s", w.Code, w.Body.String())
		}
		return w.Header().Get("Content-Security-Policy")
	}
	if csp := request(ServerOptions{BasePath: "/moss"}); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("default framing policy: %q", csp)
	}
	if csp := request(ServerOptions{BasePath: "/moss", AllowSameOriginFrame: true}); !strings.Contains(csp, "frame-ancestors 'self'") || strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("same-origin framing policy: %q", csp)
	}
}

func TestServerBasePathKeepsBrowserAndLocalRoutesApart(t *testing.T) {
	m, _ := fixture(t)
	assets := fstest.MapFS{
		"index.html":    {Data: []byte("<!doctype html><html><head></head><body>app</body></html>")},
		"assets/app.js": {Data: []byte("app")},
		"theme-init.js": {Data: []byte("theme")},
		"favicon.svg":   {Data: []byte("<svg></svg>")},
	}
	s, err := NewServerWithOptions(m, assets, "agent.localhost:17880", "", ServerOptions{BasePath: "/moss/"})
	if err != nil {
		t.Fatal(err)
	}

	request := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://agent.localhost:17880"+path, nil)
		r.RemoteAddr = "127.0.0.1:12345"
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}

	redirect := request(http.MethodGet, "/moss")
	if redirect.Code != http.StatusPermanentRedirect || redirect.Header().Get("Location") != "/moss/" {
		t.Fatalf("redirect: %d %q", redirect.Code, redirect.Header().Get("Location"))
	}
	if root := request(http.MethodGet, "/"); root.Code != http.StatusNotFound {
		t.Fatalf("unprefixed root: %d", root.Code)
	}
	page := request(http.MethodGet, "/moss/session/codex:test")
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `<base href="/moss/">`) || !strings.Contains(page.Body.String(), `content="/moss"`) {
		t.Fatalf("page: %d %s", page.Code, page.Body.String())
	}
	if asset := request(http.MethodGet, "/moss/assets/app.js"); asset.Code != http.StatusOK || asset.Body.String() != "app" {
		t.Fatalf("asset: %d %q", asset.Code, asset.Body.String())
	}
	if status := request(http.MethodGet, "/moss/api/auth/status"); status.Code != http.StatusOK {
		t.Fatalf("prefixed status: %d %s", status.Code, status.Body.String())
	}
	if status := request(http.MethodGet, "/api/auth/status"); status.Code != http.StatusNotFound {
		t.Fatalf("unprefixed status: %d", status.Code)
	}
	if local := request(http.MethodGet, "/api/local/routines"); local.Code == http.StatusNotFound {
		t.Fatalf("local interface was hidden by base path: %d", local.Code)
	}
	if exposed := request(http.MethodGet, "/moss/api/local/routines"); exposed.Code != http.StatusNotFound {
		t.Fatalf("local interface exposed under browser prefix: %d", exposed.Code)
	}
	upload := httptest.NewRequest(http.MethodPost, "http://agent.localhost:17880/moss/api/uploads", bytes.NewReader(pngOf(t, 2, 2, color.RGBA{R: 255, A: 255})))
	upload.RemoteAddr = "127.0.0.1:12345"
	upload.Header.Set("Origin", "http://agent.localhost:17880")
	uploadResult := httptest.NewRecorder()
	s.ServeHTTP(uploadResult, upload)
	if uploadResult.Code != http.StatusOK || !strings.Contains(uploadResult.Body.String(), `"url":"/moss/api/uploads/`) {
		t.Fatalf("upload: %d %s", uploadResult.Code, uploadResult.Body.String())
	}
	if _, err := fs.ReadFile(assets, "index.html"); err != nil {
		t.Fatal(err)
	}
}

func TestBasePathCookieIsScopedToTheBrowserPrefix(t *testing.T) {
	m, _ := fixture(t)
	s, err := NewServerWithOptions(m, nil, "agent.localhost:17880", "", ServerOptions{BasePath: "/moss"})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.sessionCookie(w, "secret")
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Path != "/moss/" {
		t.Fatalf("cookies: %#v", cookies)
	}
}
