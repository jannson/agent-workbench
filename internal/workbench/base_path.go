package workbench

import (
	"errors"
	"html"
	pathpkg "path"
	"strings"
)

// ServerOptions configures the browser-facing HTTP Adapter. Local agent
// routes remain rooted at /api/local regardless of BasePath.
type ServerOptions struct {
	BasePath             string
	ControlToken         string
	AllowSameOriginFrame bool
}

// NormalizeBasePath returns an empty path for a root deployment and a clean,
// slash-prefixed path without a trailing slash for a subpath deployment.
func NormalizeBasePath(value string) (string, error) {
	if value == "" || value == "/" {
		return "", nil
	}
	if value != strings.TrimSpace(value) || !strings.HasPrefix(value, "/") || strings.ContainsAny(value, "?#\\") {
		return "", errors.New("base path must be an absolute URL path without query, fragment, whitespace, or backslash")
	}
	trimmed := strings.TrimSuffix(value, "/")
	clean := pathpkg.Clean(trimmed)
	if clean == "." || clean == "/" {
		return "", nil
	}
	if clean != trimmed || strings.Contains(value, "//") {
		return "", errors.New("base path must be normalized")
	}
	for _, r := range clean {
		if r <= 0x20 || r == 0x7f || r == '%' {
			return "", errors.New("base path contains an unsafe character")
		}
	}
	return clean, nil
}

func (s *Server) publicPath(value string) string {
	if value == "" {
		value = "/"
	}
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	if s.BasePath == "" {
		return value
	}
	if value == "/" {
		return s.BasePath + "/"
	}
	return s.BasePath + value
}

// browserPath maps the public browser path to the root-relative path used by
// the existing Workbench handlers. The exact base path redirects to its
// trailing-slash form so relative Vite assets and browser routes are stable.
func (s *Server) browserPath(value string) (string, bool, bool) {
	if s.BasePath == "" {
		return value, true, false
	}
	if value == s.BasePath {
		return "", true, true
	}
	if !strings.HasPrefix(value, s.BasePath+"/") {
		return "", false, false
	}
	value = strings.TrimPrefix(value, s.BasePath)
	if value == "" {
		value = "/"
	}
	return value, true, false
}

func browserIndex(data []byte, basePath string) []byte {
	base := "/"
	if basePath != "" {
		base = basePath + "/"
	}
	injected := `<base href="` + html.EscapeString(base) + `"><meta name="agent-workbench-base-path" content="` + html.EscapeString(basePath) + `">`
	return []byte(strings.Replace(string(data), "<head>", "<head>"+injected, 1))
}
