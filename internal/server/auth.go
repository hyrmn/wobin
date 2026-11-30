package server

import (
	"context"
	"net/http"

	"wobin/internal/server/store"
)

type ctxKey int

const userCtxKey ctxKey = 0

// currentUser returns the authenticated user for the request, if any.
//
// Wave 2 (backend) replaces the dev bypass with a real session lookup: the
// scs session stores the user ID after login and this method loads it.
func (s *Server) currentUser(r *http.Request) *store.User {
	if s.cfg.DevAuthBypass {
		return &store.User{ID: 1, Email: "dev@wobin.local", Name: "Dev"}
	}
	if u, ok := s.session.Get(r.Context(), "user").(*store.User); ok {
		return u
	}
	return nil
}

// userFrom reads the user set by requireUser out of the request context.
func userFrom(r *http.Request) *store.User {
	u, _ := r.Context().Value(userCtxKey).(*store.User)
	return u
}

// requireUser guards page routes: unauthenticated requests are redirected
// to /login.
func (s *Server) requireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u := s.currentUser(r); u != nil {
			next(w, r.WithContext(context.WithValue(r.Context(), userCtxKey, u)))
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	}
}
