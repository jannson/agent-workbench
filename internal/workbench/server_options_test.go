package workbench

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSameOriginFramingMustBeExplicitlyEnabled(t *testing.T) {
	manager, _ := fixture(t)
	request := func(options ServerOptions) string {
		server, err := NewServerWithOptions(manager, nil, "magi.localhost:17880", "", options)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "http://magi.localhost:17880/api/auth/status", nil)
		r.RemoteAddr = "127.0.0.1:12345"
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		return w.Header().Get("Content-Security-Policy")
	}
	if csp := request(ServerOptions{}); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("default framing policy: %q", csp)
	}
	if csp := request(ServerOptions{AllowSameOriginFrame: true}); !strings.Contains(csp, "frame-ancestors 'self'") || strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("same-origin framing policy: %q", csp)
	}
}
