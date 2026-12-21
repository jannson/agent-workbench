package workbench

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	controlAPIPrefix       = "/api/control/v1/"
	controlMaxRequestBytes = 32 << 10
)

var controlKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,200}$`)

type controlStatus struct {
	APIVersion string            `json:"apiVersion"`
	Version    string            `json:"version"`
	Configured bool              `json:"configured"`
	Assistant  *controlAssistant `json:"assistant,omitempty"`
	Routines   []Routine         `json:"routines"`
}

type controlAssistant struct {
	Name    string `json:"name"`
	Agent   string `json:"agent"`
	Enabled bool   `json:"enabled"`
	Error   string `json:"error,omitempty"`
}

type controlMessageReceipt struct {
	SessionID string `json:"sessionId"`
	Queued    bool   `json:"queued"`
	Sent      bool   `json:"sent"`
}

func (s *Server) controlAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.controlAuthorized(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, controlAPIPrefix)
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	switch {
	case r.Method == http.MethodGet && rest == "status":
		s.controlStatus(w)
	case r.Method == http.MethodGet && rest == "routines":
		routines, err := s.Manager.Routines()
		if err != nil {
			http.Error(w, "could not read routines", http.StatusInternalServerError)
			return
		}
		writeJSON(w, routines)
	case r.Method == http.MethodGet && len(parts) == 3 && parts[0] == "routines" && parts[2] == "runs":
		runs, err := s.Manager.RoutineRuns(parts[1])
		if err != nil {
			bad(w, err)
			return
		}
		writeJSON(w, runs)
	case r.Method == http.MethodPost && rest == "messages":
		s.controlMutation(w, r, func(body []byte) (any, error) {
			var input struct {
				Text string `json:"text"`
			}
			if err := strictJSON(body, &input); err != nil {
				return nil, err
			}
			input.Text = strings.TrimSpace(input.Text)
			if input.Text == "" || len(input.Text) > agentMessageMax {
				return nil, errors.New("text must be between 1 and 8192 bytes")
			}
			session, result, err := s.Manager.AssistantSteerWith("main", input.Text, nil, "", nil)
			if err != nil {
				return nil, err
			}
			return controlMessageReceipt{SessionID: session.ID, Queued: result.Queued, Sent: result.Sent}, nil
		})
	case r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "routines" && parts[2] == "run":
		s.controlMutation(w, r, func(body []byte) (any, error) {
			if len(strings.TrimSpace(string(body))) > 0 && string(body) != "{}" {
				return nil, errors.New("run does not accept a request body")
			}
			return s.Manager.RunRoutine(parts[1])
		})
	case r.Method == http.MethodPost && len(parts) == 5 && parts[0] == "routines" && parts[2] == "runs" && parts[4] == "decision":
		s.controlMutation(w, r, func(body []byte) (any, error) {
			var input struct {
				Approve *bool `json:"approve"`
			}
			if err := strictJSON(body, &input); err != nil || input.Approve == nil {
				return nil, errors.New("send {approve}")
			}
			return s.Manager.ApproveRun(parts[1], parts[3], *input.Approve)
		})
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) controlAuthorized(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !localAddress(net.ParseIP(host)) || s.controlToken == "" || r.Header.Get("Origin") != "" {
		return false
	}
	for _, name := range proxyHeaders {
		if r.Header.Get(name) != "" {
			return false
		}
	}
	authorization := r.Header.Get("Authorization")
	if !strings.HasPrefix(authorization, "Bearer ") {
		return false
	}
	provided := strings.TrimPrefix(authorization, "Bearer ")
	return len(provided) == len(s.controlToken) && subtle.ConstantTimeCompare([]byte(provided), []byte(s.controlToken)) == 1
}

func (s *Server) controlStatus(w http.ResponseWriter) {
	status := controlStatus{APIVersion: "v1", Version: Version, Routines: []Routine{}}
	for _, assistant := range s.Manager.Assistants() {
		if assistant.Dir == "main" {
			status.Configured = true
			status.Assistant = &controlAssistant{Name: assistant.Name, Agent: assistant.Agent, Enabled: assistant.Enabled, Error: assistant.Error}
			break
		}
	}
	routines, err := s.Manager.Routines()
	if err != nil {
		http.Error(w, "could not read routines", http.StatusInternalServerError)
		return
	}
	status.Routines = routines
	writeJSON(w, status)
}

func strictJSON(body []byte, value any) error {
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("request must contain one JSON value")
	}
	return nil
}

// controlMutation makes a mutation replayable across Hub or Workbench
// restarts. A claimed-but-unfinished key remains in progress rather than
// risking a duplicate side effect after an unknown outcome.
func (s *Server) controlMutation(w http.ResponseWriter, r *http.Request, mutate func([]byte) (any, error)) {
	key := r.Header.Get("Idempotency-Key")
	if !controlKeyPattern.MatchString(key) {
		http.Error(w, "a valid Idempotency-Key is required", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, controlMaxRequestBytes))
	if err != nil {
		http.Error(w, "request is too large", http.StatusRequestEntityTooLarge)
		return
	}
	hash := sha256.Sum256(append([]byte(r.Method+" "+r.URL.Path+"\n"), body...))
	payloadHash := hex.EncodeToString(hash[:])
	state, response, err := s.claimControlReceipt(key, payloadHash)
	if err != nil {
		http.Error(w, "could not record command", http.StatusInternalServerError)
		return
	}
	switch state {
	case "conflict":
		http.Error(w, "idempotency key was used for a different command", http.StatusConflict)
		return
	case "pending":
		http.Error(w, "command outcome is still pending", http.StatusConflict)
		return
	case "done":
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Idempotent-Replay", "true")
		_, _ = w.Write(response)
		return
	case "failed":
		w.Header().Set("X-Idempotent-Replay", "true")
		http.Error(w, string(response), http.StatusBadRequest)
		return
	}
	result, err := mutate(body)
	if err != nil {
		if _, updateErr := s.Manager.store.db.Exec(`UPDATE control_receipts SET status='failed',response=? WHERE id=? AND payload_hash=? AND status='pending'`, err.Error(), key, payloadHash); updateErr != nil {
			http.Error(w, "could not record command failure", http.StatusInternalServerError)
			return
		}
		bad(w, err)
		return
	}
	response, err = json.Marshal(result)
	if err != nil {
		http.Error(w, "could not encode command result", http.StatusInternalServerError)
		return
	}
	if _, err = s.Manager.store.db.Exec(`UPDATE control_receipts SET status='done',response=? WHERE id=? AND payload_hash=? AND status='pending'`, string(response), key, payloadHash); err != nil {
		http.Error(w, "could not record command result", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(response)
}

func (s *Server) claimControlReceipt(key, payloadHash string) (string, []byte, error) {
	result, err := s.Manager.store.db.Exec(`INSERT INTO control_receipts(id,payload_hash,status,response,created) VALUES(?,?,'pending','',?) ON CONFLICT(id) DO NOTHING`, key, payloadHash, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return "", nil, err
	}
	if inserted, _ := result.RowsAffected(); inserted == 1 {
		return "claimed", nil, nil
	}
	var haveHash, status string
	var response []byte
	if err := s.Manager.store.db.QueryRow(`SELECT payload_hash,status,response FROM control_receipts WHERE id=?`, key).Scan(&haveHash, &status, &response); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "pending", nil, nil
		}
		return "", nil, err
	}
	if haveHash != payloadHash {
		return "conflict", nil, nil
	}
	return status, response, nil
}
