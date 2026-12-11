package webui

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/users"
)

type ctxKey int

const userCtxKey ctxKey = iota

// requireAuth gates an HTML page: unauthenticated requests are redirected
// to the login page.
func (h *Handler) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := h.authenticatedUser(r)
		if err != nil {
			if h.sessionCheckFailed(w, err) {
				return
			}
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userCtxKey, user)))
	})
}

// requireAuthAPI gates a JSON endpoint: unauthenticated requests get a 401
// instead of a redirect, since the caller here is fetch(), not a browser
// navigation.
func (h *Handler) requireAuthAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := h.authenticatedUser(r)
		if err != nil {
			if h.sessionCheckFailed(w, err) {
				return
			}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userCtxKey, user)))
	})
}

// errAuthUnavailableText is the body of every 502 the web UI answers when
// the auth backend couldn't give an answer.
const errAuthUnavailableText = "auth service unavailable"

// sessionCheckFailed answers 502 and reports true when a session check
// failed with anything but ErrInvalidSession: ErrUnavailable, ErrInternal,
// ErrRateLimited or any other error means the session's state is unknown
// (extraction plan §4.4). Never a 401 or a redirect, which auth-fetch.js
// treats as "logged out", so an outage doesn't throw every user back to the
// login page. It logs the error (never the token: no auth error carries
// it). The local implementation only ever returns ErrInvalidSession.
func (h *Handler) sessionCheckFailed(w http.ResponseWriter, err error) bool {
	if errors.Is(err, auth.ErrInvalidSession) {
		return false
	}
	h.logger.Warn("auth: session check failed", "error", err)
	http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
	return true
}

// authUnavailable answers 502 and reports true when err is ErrUnavailable:
// the auth backend couldn't be reached. Used where every other error has
// its own answer (the login and passkey endpoints).
func authUnavailable(w http.ResponseWriter, err error) bool {
	if !errors.Is(err, auth.ErrUnavailable) {
		return false
	}
	http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
	return true
}

// passkeysEnabled asks the Authenticator whether passkeys are on. It is
// asked whenever it is needed, never once at start-up, so an auth outage
// while Miranda starts doesn't break the web UI; the remote implementation
// caches GET /v1/info for 60 s (authclient.InfoCacheTTL).
func (h *Handler) passkeysEnabled(ctx context.Context) (bool, error) {
	info, err := h.authn.Info(ctx)
	if err != nil {
		return false, err
	}
	return info.WebAuthnEnabled, nil
}

// requirePasskeys gates every /api/webauthn/* route on Info: 404
// WEBAUTHN_DISABLED while passkeys are off (the routes were never
// registered before, also a 404), 502 when Info fails. It runs before the
// session check, so a disabled route is a 404 for everyone.
func (h *Handler) requirePasskeys(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enabled, err := h.passkeysEnabled(r.Context())
		if err != nil {
			h.logger.Warn("auth: info failed", "error", err)
			http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
			return
		}
		if !enabled {
			http.Error(w, "WEBAUTHN_DISABLED", http.StatusNotFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handleSessionCheck is a deliberately trivial authenticated GET —
// requireAuthAPI does all the actual work — that reconnecting-ws.js pings
// after a WebSocket close. A WS handshake the server rejected for a dead
// session (see internal/httpapi/server.go's authorize()) surfaces to the
// browser as a generic, reason-less close (browsers don't expose the HTTP
// status a rejected Upgrade request got); this endpoint gives that dead-end
// a way back into the ordinary fetch()-based 401/403 handling in
// auth-fetch.js instead of retrying the WS forever with no explanation.
func (h *Handler) handleSessionCheck(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

// authenticatedUser validates the session cookie, if any, and resolves it
// to the full User record. A session whose user the registry doesn't know
// is treated as no session (ErrInvalidSession).
func (h *Handler) authenticatedUser(r *http.Request) (users.User, error) {
	cookie, err := r.Cookie(auth.CookieName)
	if err != nil {
		return users.User{}, auth.ErrInvalidSession
	}
	sess, err := h.sessions.Validate(r.Context(), cookie.Value)
	if err != nil {
		return users.User{}, err
	}
	u, ok := h.users.Get(sess.User.Username)
	if !ok {
		return users.User{}, auth.ErrInvalidSession
	}
	return u, nil
}

// currentUser reads the User a requireAuth*/requireAuthAPI middleware
// already resolved and stashed in the request context.
func currentUser(r *http.Request) *users.User {
	u, ok := r.Context().Value(userCtxKey).(users.User)
	if !ok {
		return nil
	}
	return &u
}

// handleLoginPage renders the login form. While the auth backend can't
// answer — the cookie's session check failed with anything but
// ErrInvalidSession, or Info failed — it still renders the form, but with
// status 502, the "auth service unavailable" banner (never the
// wrong-password or expired one) and no passkey button: the user sees why
// nothing works instead of a bare error page, and a cookie whose state is
// unknown is kept (§4.4), so the session resumes once the service is back.
func (h *Handler) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	_, err := h.authenticatedUser(r)
	if err == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	outage := false
	if !errors.Is(err, auth.ErrInvalidSession) {
		h.logger.Warn("auth: session check failed", "error", err)
		outage = true
	}
	passkeys, err := h.passkeysEnabled(r.Context())
	if err != nil {
		h.logger.Warn("auth: info failed", "error", err)
		outage = true
	}
	passkeys = passkeys && !outage

	lang := h.resolveLanguage(r, nil)
	text := localizedStrings(lang)
	query := r.URL.Query()
	data := loginPageData{
		Lang:            lang,
		Strings:         text,
		StringsJSON:     stringsJSON(text),
		Error:           !outage && query.Get("error") == "1",
		Unavailable:     outage || query.Get("error") == "unavailable",
		RateLimited:     !outage && query.Get("error") == "rate_limited",
		RateLimitedText: strings.ReplaceAll(text["login_rate_limited"], "{minutes}", strconv.Itoa(parseRetryMinutes(query.Get("retry")))),
		Expired:         !outage && query.Get("expired") == "1",
		Languages:       languageOptions(lang),
		WebAuthnEnabled: passkeys,
		AssetVersion:    h.assetVersion,
	}

	// no-store: same reasoning as handleIndex — the login page is just as
	// valid a PWA entry point (see login.html's manifest link) and must
	// never be served stale from cache either.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if outage {
		w.WriteHeader(http.StatusBadGateway)
	}
	_ = h.loginTmpl.Execute(w, data)
}

// Caps on the password form, checked before the auth backend is called:
// generous for any real username or password, and well under miranda-auth's
// 64 KB body limit, so an oversized submit is a wrong-password answer
// decided here instead of a 400 that reads as an outage, and it counts no
// failure against anyone's rate limit.
const (
	maxLoginFormBytes     = 16 << 10
	maxLoginUsernameBytes = 256
	maxLoginPasswordBytes = 4096
)

// handleLoginSubmit logs in with the password form. The Authenticator
// verifies the password, unlocks the user's key best-effort (a keyring
// failure never fails a login) and creates the session. A failure redirects
// back to the login page: only ErrInvalidCredentials (and an unparseable
// or oversized form, which never reaches the backend) with ?error=1, the
// wrong-password message; a RATE_LIMITED refusal with
// ?error=rate_limited&retry=N (minutes); every other failure with
// ?error=unavailable ("auth service unavailable"), ErrInternal from the
// backend included (the local implementation returns it only if
// crypto/rand fails, which in practice it doesn't).
func (h *Handler) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
		return
	}
	username, password := r.FormValue("username"), r.FormValue("password")
	if len(username) > maxLoginUsernameBytes || len(password) > maxLoginPasswordBytes {
		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
		return
	}

	sess, err := h.authn.LoginPassword(r.Context(), username, password)
	limited, isLimited := errors.AsType[*auth.RateLimitedError](err)
	switch {
	case err == nil:
	case errors.Is(err, auth.ErrInvalidCredentials):
		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
		return
	case isLimited:
		// Not the username: it is unverified, and people type passwords
		// into username boxes.
		h.logger.Info("auth: password login rate-limited", "retry_after", limited.RetryAfter)
		http.Redirect(w, r, "/login?error=rate_limited&retry="+strconv.Itoa(retryMinutes(limited.RetryAfter)), http.StatusSeeOther)
		return
	default:
		// ErrUnavailable and anything else (ErrInternal, a code the
		// password login never answers): a fault, never "wrong
		// password", so nobody retries a right password into the rate
		// limiter.
		h.logger.Warn("auth: password login failed, auth service unavailable", "error", err)
		http.Redirect(w, r, "/login?error=unavailable", http.StatusSeeOther)
		return
	}
	user, ok := h.users.Get(sess.User.Username)
	if !ok {
		h.dropOrphanSession(r.Context(), sess)
		http.Redirect(w, r, "/login?error=1", http.StatusSeeOther)
		return
	}

	h.setSessionCookie(w, r, user, sess)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// maxRetryMinutes caps the "try again in N min" the login page shows, so a
// hand-edited ?retry= can't print nonsense.
const maxRetryMinutes = 24 * 60

// retryMinutes rounds a RATE_LIMITED retry delay up to whole minutes, at
// least 1 (extraction plan §5.2).
func retryMinutes(d time.Duration) int {
	return min(max(1, int(math.Ceil(d.Minutes()))), maxRetryMinutes)
}

// parseRetryMinutes reads ?retry= back, clamped to 1..maxRetryMinutes.
func parseRetryMinutes(v string) int {
	n, err := strconv.Atoi(v)
	if err != nil {
		return 1
	}
	return min(max(1, n), maxRetryMinutes)
}

// dropOrphanSession logs out a session the auth backend issued for a user
// Miranda's registry doesn't know (a config mismatch; extraction plan
// §5.2), so no session, and no unlocked key, is left behind that nothing
// uses. Unreachable with the local implementation, which only knows
// registry users.
func (h *Handler) dropOrphanSession(ctx context.Context, sess auth.Session) {
	h.logger.Warn("auth: login for a user missing from users.yaml, session dropped", "username", sess.User.Username)
	if err := h.authn.Logout(ctx, sess.Token); err != nil {
		h.logger.Warn("auth: dropping orphan session failed", "username", sess.User.Username, "error", err)
	}
}

// setSessionCookie sets the session cookie — the final step shared by
// every login method (password form, WebAuthn — see webauthn.go's
// login/finish handler), so the two auth paths can never drift apart on
// cookie attributes or first-login language adoption.
func (h *Handler) setSessionCookie(w http.ResponseWriter, r *http.Request, user users.User, sess auth.Session) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    sess.Token,
		Path:     "/",
		HttpOnly: true,
		// Lax rather than Strict: still blocks the cookie on cross-site POSTs
		// (the CSRF-relevant case) while allowing normal top-level navigation
		// to work. No separate CSRF token — this is a small home-LAN
		// dashboard, not a multi-tenant public service.
		SameSite: http.SameSiteLaxMode,
		MaxAge:   cookieMaxAge(sess.ExpiresAt),
		Secure:   h.cookieSecure,
	})

	// First login this session: adopt the account's preferred language if
	// nothing's been explicitly chosen via the switcher yet.
	if user.Language != "" {
		if _, err := r.Cookie(langCookieName); err != nil {
			setLangCookie(w, user.Language)
		}
	}
}

// SetCookieSecure sets whether the session cookie carries the Secure
// attribute (config web_ui.cookie_secure; off by default). Call it before
// the Handler serves its first request.
func (h *Handler) SetCookieSecure(secure bool) {
	h.cookieSecure = secure
}

// cookieMaxAge is the cookie lifetime in whole seconds until expiresAt,
// rounded up: a session issued with a 30-day TTL gets exactly 30 days, as
// it did when Max-Age was the store's TTL. A session that has already
// expired gets -1 (Max-Age=0, delete the cookie): 0 would mean no Max-Age
// at all, a cookie that lives until the browser closes.
func cookieMaxAge(expiresAt time.Time) int {
	n := int(math.Ceil(time.Until(expiresAt).Seconds()))
	if n <= 0 {
		return -1
	}
	return n
}

// handleLogout ends the session and clears the cookie. If the auth backend
// couldn't end it (any error but ErrInvalidSession, which means there is
// nothing left to end), the session may still be live: answer 502 and keep
// the cookie, so the user can try again instead of believing they are
// logged out.
func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(auth.CookieName); err == nil {
		// Logout also locks the user's master key (see
		// authlocal.Authenticator.Logout for the exact rule).
		if err := h.authn.Logout(r.Context(), cookie.Value); err != nil && !errors.Is(err, auth.ErrInvalidSession) {
			h.logger.Warn("auth: logout failed, session kept", "error", err)
			http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Secure:   h.cookieSecure,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
