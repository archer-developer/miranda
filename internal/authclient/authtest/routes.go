package authtest

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Request bodies, decoded strictly: exactly the §4.2 fields.
type (
	passwordLogin struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	loginFinish struct {
		ChallengeID string          `json:"challenge_id"`
		Credential  json.RawMessage `json:"credential"`
	}
	tokenOnly struct {
		SessionToken string `json:"session_token"`
	}
	registerFinish struct {
		SessionToken string          `json:"session_token"`
		Credential   json.RawMessage `json:"credential"`
		Nickname     string          `json:"nickname"`
	}
	credentialRef struct {
		SessionToken string `json:"session_token"`
		CredentialID string `json:"credential_id"`
	}
	probeFinish struct {
		SessionToken string          `json:"session_token"`
		Credential   json.RawMessage `json:"credential"`
	}
)

type route struct {
	newRequest func() any // nil: the endpoint takes no body
	handle     func(s *Server, w http.ResponseWriter, r *http.Request, req any)
}

type userView struct {
	Username string `json:"username"`
	FullName string `json:"full_name,omitempty"`
}

// passkeyRoute wraps a /v1/webauthn/* handler: 404 WEBAUTHN_DISABLED while
// passkeys are off, then (when session is set) 401 INVALID_SESSION for a
// dead session_token.
func passkeyRoute(newRequest func() any, session func(any) string, h func(s *Server, w http.ResponseWriter, req any)) route {
	return route{newRequest: newRequest, handle: func(s *Server, w http.ResponseWriter, _ *http.Request, req any) {
		if !s.webauthn {
			writeError(w, http.StatusNotFound, "WEBAUTHN_DISABLED", "passkeys are disabled")
			return
		}
		if session != nil {
			if _, ok := s.liveLocked(session(req)); !ok {
				writeError(w, http.StatusUnauthorized, "INVALID_SESSION", "session is not active")
				return
			}
		}
		h(s, w, req)
	}}
}

func tokenOf(req any) string {
	switch v := req.(type) {
	case *tokenOnly:
		return v.SessionToken
	case *registerFinish:
		return v.SessionToken
	case *credentialRef:
		return v.SessionToken
	case *probeFinish:
		return v.SessionToken
	}
	return ""
}

var routes = map[string]route{
	"GET /v1/info": {handle: func(s *Server, w http.ResponseWriter, _ *http.Request, _ any) {
		writeJSON(w, http.StatusOK, map[string]bool{"webauthn_enabled": s.webauthn})
	}},
	"GET /v1/users": {handle: func(s *Server, w http.ResponseWriter, _ *http.Request, _ any) {
		list := make([]userView, 0, len(s.order))
		for _, name := range s.order {
			list = append(list, userView{Username: name, FullName: s.users[name].fullName})
		}
		writeJSON(w, http.StatusOK, map[string]any{"users": list})
	}},
	"POST /v1/login/password": {
		newRequest: func() any { return &passwordLogin{} },
		handle: func(s *Server, w http.ResponseWriter, _ *http.Request, req any) {
			in := req.(*passwordLogin)
			u, ok := s.users[in.Username]
			if !ok || u.password == "" || u.password != in.Password {
				writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid username or password")
				return
			}
			s.writeSession(w, in.Username, s.createLocked(in.Username, true))
		},
	},
	"POST /v1/webauthn/login/begin": passkeyRoute(nil, nil, func(_ *Server, w http.ResponseWriter, _ any) {
		writeJSON(w, http.StatusOK, map[string]any{
			"challenge_id":       "ceremony-1",
			"public_key_options": map[string]any{"publicKey": map[string]string{"challenge": "Y2hhbGxlbmdl"}},
		})
	}),
	"POST /v1/webauthn/login/finish": passkeyRoute(func() any { return &loginFinish{} }, nil, func(s *Server, w http.ResponseWriter, _ any) {
		if s.passkeyUser == "" {
			writeError(w, http.StatusUnauthorized, "INVALID_ASSERTION", "passkey login failed")
			return
		}
		s.writeSession(w, s.passkeyUser, s.createLocked(s.passkeyUser, true))
	}),
	"POST /v1/sessions/introspect": {
		newRequest: func() any { return &tokenOnly{} },
		handle: func(s *Server, w http.ResponseWriter, _ *http.Request, req any) {
			sess, ok := s.liveLocked(req.(*tokenOnly).SessionToken)
			if !ok {
				writeJSON(w, http.StatusOK, map[string]bool{"active": false})
				return
			}
			out := map[string]any{
				"active":     true,
				"user":       userView{Username: sess.username, FullName: s.users[sess.username].fullName},
				"expires_at": sess.expiresAt.UTC().Format(time.RFC3339Nano),
			}
			if sess.keyBearing {
				out["key_bearing"] = true
			}
			writeJSON(w, http.StatusOK, out)
		},
	},
	"POST /v1/logout": {
		newRequest: func() any { return &tokenOnly{} },
		handle: func(s *Server, w http.ResponseWriter, _ *http.Request, req any) {
			token := req.(*tokenOnly).SessionToken
			if sess, ok := s.sessions[token]; ok {
				delete(s.sessions, token)
				if sess.keyBearing && !s.hasLiveKeyBearingLocked(sess.username) {
					s.unlocked[sess.username] = false
				}
			}
			writeJSON(w, http.StatusOK, struct{}{})
		},
	},
	"GET /v1/keys/": {handle: func(s *Server, w http.ResponseWriter, r *http.Request, _ any) {
		name := strings.TrimPrefix(r.URL.Path, "/v1/keys/")
		u, ok := s.users[name]
		if !ok || !s.unlocked[name] {
			writeError(w, http.StatusConflict, "KEY_LOCKED", "the user's key is not unlocked")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"key_hex": hex.EncodeToString(u.key)})
	}},
	"POST /v1/webauthn/register/begin": passkeyRoute(func() any { return &tokenOnly{} }, tokenOf, func(_ *Server, w http.ResponseWriter, _ any) {
		writeJSON(w, http.StatusOK, map[string]any{"public_key_options": map[string]any{"publicKey": map[string]string{"challenge": "cmVn"}}})
	}),
	"POST /v1/webauthn/register/finish": passkeyRoute(func() any { return &registerFinish{} }, tokenOf, func(_ *Server, w http.ResponseWriter, req any) {
		writeJSON(w, http.StatusOK, map[string]string{
			"id": "Y3JlZC0x", "nickname": req.(*registerFinish).Nickname, "transports": "internal", "created_at": "2026-12-11T10:00:00Z",
		})
	}),
	"POST /v1/webauthn/register/probe-begin": passkeyRoute(func() any { return &credentialRef{} }, tokenOf, func(_ *Server, w http.ResponseWriter, _ any) {
		writeJSON(w, http.StatusOK, map[string]any{"public_key_options": map[string]any{"publicKey": map[string]string{"challenge": "cHJvYmU"}}})
	}),
	"POST /v1/webauthn/register/probe-finish": passkeyRoute(func() any { return &probeFinish{} }, tokenOf, func(_ *Server, w http.ResponseWriter, _ any) {
		w.WriteHeader(http.StatusNoContent)
	}),
	"POST /v1/webauthn/credentials/list": passkeyRoute(func() any { return &tokenOnly{} }, tokenOf, func(_ *Server, w http.ResponseWriter, _ any) {
		writeJSON(w, http.StatusOK, map[string]any{"credentials": []any{}})
	}),
	"POST /v1/webauthn/credentials/delete": passkeyRoute(func() any { return &credentialRef{} }, tokenOf, func(_ *Server, w http.ResponseWriter, _ any) {
		w.WriteHeader(http.StatusNoContent)
	}),
}

func (s *Server) writeSession(w http.ResponseWriter, username, token string) {
	sess := s.sessions[token]
	writeJSON(w, http.StatusOK, map[string]any{
		"session_token": token,
		"expires_at":    sess.expiresAt.UTC().Format(time.RFC3339Nano),
		"key_bearing":   sess.keyBearing,
		"user":          userView{Username: username, FullName: s.users[username].fullName},
	})
}

func (s *Server) hasLiveKeyBearingLocked(username string) bool {
	now := time.Now()
	for _, sess := range s.sessions {
		if sess.username == username && sess.keyBearing && now.Before(sess.expiresAt) {
			return true
		}
	}
	return false
}
