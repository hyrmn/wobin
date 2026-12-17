package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"wobin/internal/client"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": msg},
	})
}

// decodeStrictJSON decodes r's body into v, rejecting unknown fields and
// trailing content after the first JSON value.
func decodeStrictJSON(r *http.Request, max int64, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, max))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("body must contain a single JSON value")
	}
	return nil
}

// hashToken returns the sha256 hex of a full PAT secret.
func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// requirePAT authenticates /api/v1 requests via "Authorization: Bearer wob_…".
// On success the token's owner is placed in the request context and
// last_used_at is bumped. Failures get a 401 JSON error per docs/api.md.
func (s *Server) requirePAT(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		const prefix = "Bearer "
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, prefix) {
			writeAPIError(w, http.StatusUnauthorized, "auth", "missing bearer token")
			return
		}
		tok := strings.TrimSpace(h[len(prefix):])
		if tok == "" {
			writeAPIError(w, http.StatusUnauthorized, "auth", "missing bearer token")
			return
		}
		// The DB stores only the sha256 hex; the secret never touches SQL.
		t, err := s.store.TokenByHash(r.Context(), hashToken(tok))
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "internal", "token lookup failed")
			return
		}
		if t == nil {
			writeAPIError(w, http.StatusUnauthorized, "auth", "invalid token")
			return
		}
		u, err := s.store.UserByID(r.Context(), t.UserID)
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "internal", "user lookup failed")
			return
		}
		if u == nil {
			writeAPIError(w, http.StatusUnauthorized, "auth", "invalid token")
			return
		}
		_ = s.store.TouchToken(r.Context(), t.ID) // best-effort; never blocks the call
		next(w, r.WithContext(withUser(r, u)))
	}
}

func (s *Server) apiMe(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	writeJSON(w, http.StatusOK, client.UserView{ID: u.ID, Email: u.Email, Name: u.Name})
}

func (s *Server) apiPutDay(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	date := r.PathValue("date")
	if !validISODate(date) {
		writeAPIError(w, http.StatusBadRequest, "validation", "invalid date (want YYYY-MM-DD)")
		return
	}
	var body struct {
		Status client.Status `json:"status"`
	}
	if err := decodeStrictJSON(r, 4096, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "validation", err.Error())
		return
	}
	if !body.Status.Valid() {
		writeAPIError(w, http.StatusBadRequest, "validation", "unknown status (want home|office|vacation|sick)")
		return
	}
	if err := s.store.UpsertDay(r.Context(), u.ID, date, string(body.Status)); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "could not save day")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// apiDeleteDay clears a day. Idempotent per docs/api.md: always 204, even
// when no entry existed.
func (s *Server) apiDeleteDay(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	date := r.PathValue("date")
	if !validISODate(date) {
		writeAPIError(w, http.StatusBadRequest, "validation", "invalid date (want YYYY-MM-DD)")
		return
	}
	if _, err := s.store.DeleteDay(r.Context(), u.ID, date); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "could not delete day")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) apiListDays(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if !validISODate(from) || !validISODate(to) {
		writeAPIError(w, http.StatusBadRequest, "validation", "from and to are required ISO dates")
		return
	}
	if from > to {
		writeAPIError(w, http.StatusBadRequest, "validation", "from is after to")
		return
	}
	if spanDays(from, to) > maxRangeSpan {
		writeAPIError(w, http.StatusBadRequest, "validation", "range too large (max 366 days)")
		return
	}
	days, err := s.store.ListDays(r.Context(), u.ID, from, to)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "could not list days")
		return
	}
	out := make([]dayJSON, 0, len(days))
	for _, d := range days {
		out = append(out, dayJSON{Date: d.Date, Status: client.Status(d.Status)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": out})
}

type dayJSON struct {
	Date   string        `json:"date"`
	Status client.Status `json:"status"`
}

func (s *Server) apiBulk(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var req client.BulkRequest
	if err := decodeStrictJSON(r, 1<<20, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "validation", err.Error())
		return
	}
	days, skipped, errs := expandBulk(req)
	if len(errs) > 0 {
		writeAPIError(w, http.StatusBadRequest, "validation", strings.Join(errs, "; "))
		return
	}
	if len(days) == 0 {
		writeJSON(w, http.StatusOK, client.BulkResponse{Applied: 0, Skipped: skipped})
		return
	}
	applied, err := s.store.ApplyDays(r.Context(), u.ID, days)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal", "could not apply days")
		return
	}
	writeJSON(w, http.StatusOK, client.BulkResponse{Applied: applied, Skipped: skipped})
}
