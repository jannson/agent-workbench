package workbench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testControlToken = "0123456789abcdef0123456789abcdef"

func controlRequest(s *Server, method, path, key string, body []byte) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "http://127.0.0.1:17880"+path, bytes.NewReader(body))
	request.RemoteAddr = "127.0.0.1:12345"
	request.Header.Set("Authorization", "Bearer "+testControlToken)
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	response := httptest.NewRecorder()
	s.ServeHTTP(response, request)
	return response
}

func TestControlAPIIsLoopbackTokenOnlyAndOutsideBrowserBasePath(t *testing.T) {
	manager, _ := fixture(t)
	if _, err := SaveBasePath(manager.store, "/moss"); err != nil {
		t.Fatal(err)
	}
	server, err := NewServerWithOptions(manager, nil, "magi.localhost:17880", "", ServerOptions{ControlToken: testControlToken})
	if err != nil {
		t.Fatal(err)
	}
	status := controlRequest(server, http.MethodGet, "/api/control/v1/status", "", nil)
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"apiVersion":"v1"`) || !strings.Contains(status.Body.String(), `"configured":false`) {
		t.Fatalf("status=%d %s", status.Code, status.Body.String())
	}
	for name, mutate := range map[string]func(*http.Request){
		"wrong token": func(r *http.Request) { r.Header.Set("Authorization", "Bearer wrong") },
		"remote":      func(r *http.Request) { r.RemoteAddr = "192.0.2.5:1234" },
		"origin":      func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:17880") },
		"proxy":       func(r *http.Request) { r.Header.Set("X-Forwarded-For", "127.0.0.1") },
	} {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:17880/api/control/v1/status", nil)
			request.RemoteAddr = "127.0.0.1:12345"
			request.Header.Set("Authorization", "Bearer "+testControlToken)
			mutate(request)
			response := httptest.NewRecorder()
			server.ServeHTTP(response, request)
			if response.Code != http.StatusForbidden {
				t.Fatalf("status=%d", response.Code)
			}
		})
	}
	if exposed := controlRequest(server, http.MethodGet, "/moss/api/control/v1/status", "", nil); exposed.Code != http.StatusNotFound {
		t.Fatalf("browser control API=%d", exposed.Code)
	}
}

func TestControlAPIMutationsArePersistentlyIdempotent(t *testing.T) {
	manager, _ := fixture(t)
	routine := Routine{ID: "routine-one", Name: "Check tasks", Enabled: true, When: When{Kind: "interval", Minutes: 60}, Command: &RoutineCommand{Run: "true", Dir: filepath.Clean(t.TempDir())}, CreatedBy: "page", Created: nowStamp()}
	if err := manager.store.saveRoutine(routine); err != nil {
		t.Fatal(err)
	}
	server, err := NewServerWithOptions(manager, nil, "magi.localhost:17880", "", ServerOptions{ControlToken: testControlToken})
	if err != nil {
		t.Fatal(err)
	}
	first := controlRequest(server, http.MethodPost, "/api/control/v1/routines/routine-one/run", "run:one", nil)
	second := controlRequest(server, http.MethodPost, "/api/control/v1/routines/routine-one/run", "run:one", nil)
	if first.Code != http.StatusOK || second.Code != http.StatusOK || first.Body.String() != second.Body.String() || second.Header().Get("X-Idempotent-Replay") != "true" {
		t.Fatalf("first=%d %s second=%d %s replay=%q", first.Code, first.Body.String(), second.Code, second.Body.String(), second.Header().Get("X-Idempotent-Replay"))
	}
	runs, err := manager.store.runs(routine.ID, 0)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs=%d err=%v", len(runs), err)
	}
	conflict := controlRequest(server, http.MethodPost, "/api/control/v1/messages", "run:one", []byte(`{"text":"hello"}`))
	if conflict.Code != http.StatusConflict {
		t.Fatalf("conflict=%d %s", conflict.Code, conflict.Body.String())
	}
	missingKey := controlRequest(server, http.MethodPost, "/api/control/v1/messages", "", []byte(`{"text":"hello"}`))
	if missingKey.Code != http.StatusBadRequest {
		t.Fatalf("missing key=%d", missingKey.Code)
	}
	var run RoutineRun
	if err := json.Unmarshal(first.Body.Bytes(), &run); err != nil || run.ID == "" {
		t.Fatalf("run=%+v err=%v", run, err)
	}
}

func TestControlReceiptsArePrunedDuringHourlyTidy(t *testing.T) {
	manager, _ := fixture(t)
	old := time.Now().UTC().Add(-31 * 24 * time.Hour).Format(time.RFC3339)
	recent := time.Now().UTC().Format(time.RFC3339)
	if _, err := manager.store.db.Exec(`INSERT INTO control_receipts(id,payload_hash,status,response,created) VALUES('old','a','done','{}',?),('recent','b','done','{}',?)`, old, recent); err != nil {
		t.Fatal(err)
	}
	manager.store.Tidy()
	var count int
	if err := manager.store.db.QueryRow(`SELECT count(*) FROM control_receipts`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("receipts=%d err=%v", count, err)
	}
}
