// Package webui serves Miranda's monitoring dashboard: a server-rendered Go
// template plus a small vanilla-JS client, styled with Tailwind CSS v4
// (compiled ahead of time by the standalone CLI — see scripts/build-css.sh —
// so there's no Node/npm runtime dependency, only a build-time one). The
// live log tail itself is served by internal/httpapi's /ws/logs endpoint;
// this package serves the page shell, static assets, the dialog history
// JSON API, and — since login is mandatory — the whole auth flow (see
// auth.go) and UI language selection (see lang.go).
package webui

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	texttemplate "text/template"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/history"
	"github.com/archer-developer/miranda/internal/notify"
	"github.com/archer-developer/miranda/internal/replyformat"
	"github.com/archer-developer/miranda/internal/users"
)

//go:embed templates/index.html templates/login.html templates/manifest.webmanifest
var templatesFS embed.FS

//go:embed static
var staticFS embed.FS

const defaultDialogLimit = 20

// History is the subset of *history.Store the dashboard needs to browse
// past conversations.
type History interface {
	RecentConversations(ctx context.Context, userID string, limit int) ([]history.Conversation, error)
	ConversationMessages(ctx context.Context, conversationID string) ([]history.Message, error)
	GetConversation(ctx context.Context, conversationID string) (*history.Conversation, error)
}

// Memory is the subset of *memory.Store the dashboard needs to show and let
// the logged-in user edit their own memory file.
type Memory interface {
	Read(userID string) (string, error)
	Write(userID, content string) error
}

// TurnTracker is the subset of *agentloop.Orchestrator the dashboard needs
// to answer "is a turn currently running for this user, and since when" —
// see handleTurnStatus / GET /api/turn-status. Named/scoped narrowly
// (rather than importing all of internal/agent_loop into webui) the same
// way History/Memory already are.
type TurnTracker interface {
	TurnStatus(userID string) (inProgress bool, startedAt time.Time)
}

// Notify is the subset of *notify.Service the dashboard needs for the
// bell/notifications screen and the optional Web Push subscribe/unsubscribe
// endpoints. A nil Notify passed to New disables every /api/notifications
// and /api/push/* route entirely — see New's doc comment.
type Notify interface {
	ListForUser(ctx context.Context, userID string, limit int) ([]notify.Notification, error)
	UnreadCount(ctx context.Context, userID string) (int, error)
	MarkAllRead(ctx context.Context, userID string) error
	Subscribe(ctx context.Context, sub notify.Subscription) error
	Unsubscribe(ctx context.Context, endpoint, userID string) error
	// WebPushEnabled reports whether the nested browser-push leg is
	// configured — gates whether /api/push/* is registered at all,
	// distinct from Notify itself being nil (feed-only deployments still
	// want /api/notifications without ever exposing /api/push/*).
	WebPushEnabled() bool
	VAPIDPublicKey() string
}

// Handler serves the dashboard page, its static assets, the auth flow, the
// dialog history JSON API, the current user's memory file API, and
// (optionally) passkey registration/login.
type Handler struct {
	mux             *http.ServeMux
	indexTmpl       *template.Template
	loginTmpl       *template.Template
	manifestTmpl    *texttemplate.Template // text/template, not html/template: the output is JSON, not HTML
	history         History
	memory          Memory
	turns           TurnTracker
	notify          Notify // nil disables /api/notifications and /api/push/* entirely
	authn           auth.Authenticator
	sessions        auth.SessionValidator
	passkeys        auth.PasskeyService
	users           *users.Registry
	defaultLanguage string
	avatarsDir      string // see New's doc comment; "" disables avatar upload/serving entirely
	assetVersion    string // see staticAssetVersion; templates embed this in /static/v<version>/ URLs
	cookieSecure    bool   // see SetCookieSecure
	logger          *slog.Logger
}

// staticAssetVersion hashes every embedded static file's content into a
// short hex digest. Since staticFS is compiled into the binary via go:embed,
// this value is stable for a given build and changes automatically whenever
// any static asset changes — which is what lets templates serve assets at
// /static/v<version>/... and have that path change (and therefore bust
// every client's cache) on every new build, with zero manual bookkeeping.
func staticAssetVersion(fsys fs.FS) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(fsys, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		f, err := fsys.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err := io.WriteString(h, path+"\x00"); err != nil {
			return err
		}
		_, err = io.Copy(h, f)
		return err
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// New builds a Handler. authn, sessions and passkeys (internal/auth) back
// the mandatory login flow (see auth.go) and passkey management (see
// webauthn.go); usersRegistry resolves a session's username to the full
// account — with an empty registry, nobody can log in and the dashboard is
// unreachable, which is the intended fail-closed state rather than a bug to
// work around. avatarsDir, if non-empty, is served at /static/avatars/ for
// UserConfig.Avatar values that name a local file rather than an http(s)
// URL.
//
// New never calls the auth backend, so an auth outage while Miranda starts
// doesn't stop the web UI. Whether passkeys are on is asked per request
// (authn.Info): with passkeys disabled (config.WebAuthnConfig.Enabled
// false, the default) the eight /api/webauthn/* routes answer 404
// WEBAUTHN_DISABLED and the templates hide the passkey UI; when Info fails
// they answer 502.
func New(h History, mem Memory, turns TurnTracker, notifySvc Notify, authn auth.Authenticator, sessions auth.SessionValidator, passkeys auth.PasskeyService, usersRegistry *users.Registry, defaultLanguage, avatarsDir string, logger *slog.Logger) (*Handler, error) {
	indexTmpl, err := template.ParseFS(templatesFS, "templates/index.html")
	if err != nil {
		return nil, fmt.Errorf("webui: parse index template: %w", err)
	}
	loginTmpl, err := template.ParseFS(templatesFS, "templates/login.html")
	if err != nil {
		return nil, fmt.Errorf("webui: parse login template: %w", err)
	}
	manifestTmpl, err := texttemplate.ParseFS(templatesFS, "templates/manifest.webmanifest")
	if err != nil {
		return nil, fmt.Errorf("webui: parse manifest template: %w", err)
	}
	assetVersion, err := staticAssetVersion(staticFS)
	if err != nil {
		return nil, fmt.Errorf("webui: hash static assets: %w", err)
	}

	handler := &Handler{
		indexTmpl:       indexTmpl,
		loginTmpl:       loginTmpl,
		manifestTmpl:    manifestTmpl,
		history:         h,
		memory:          mem,
		turns:           turns,
		notify:          notifySvc,
		authn:           authn,
		sessions:        sessions,
		passkeys:        passkeys,
		users:           usersRegistry,
		defaultLanguage: defaultLanguage,
		avatarsDir:      avatarsDir,
		assetVersion:    assetVersion,
		logger:          logger,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", handler.handleLoginPage)
	mux.HandleFunc("POST /login", handler.handleLoginSubmit)
	mux.HandleFunc("POST /logout", handler.handleLogout)
	mux.HandleFunc("GET /set-lang", handler.handleSetLanguage)
	mux.Handle("GET /static/", http.FileServerFS(staticFS)) // public: needed to render the login page itself
	// Serve the service worker at /sw.js (root scope) rather than its actual
	// location under /static/. A SW's default scope equals its path prefix, so
	// serving from /static/ would restrict it to /static/ — not the whole app.
	// no-cache so browsers re-fetch it on every page load and pick up deploys.
	mux.HandleFunc("GET /sw.js", handler.handleServiceWorker)
	// Registered as a more specific pattern than "/static/" above (same
	// precedence rule the avatarsDir block below relies on), so this wins
	// for exactly this one path — templates/manifest.webmanifest is
	// rendered here instead of served from staticFS so its icon URLs can
	// embed AssetVersion (see handleManifest and that template's own
	// comment for why the manifest's own URL still can't be versioned).
	mux.HandleFunc("GET /static/manifest.webmanifest", handler.handleManifest)
	// The versioned alias templates actually link to: same content, but at a
	// path that changes on every build, so it's safe to tell browsers to
	// cache it forever instead of revalidating on every page load (the
	// plain /static/ above never got a Cache-Control header at all, which is
	// why nothing was being cached — see New's doc comment).
	versionedPrefix := "/static/v" + assetVersion + "/"
	mux.Handle("GET "+versionedPrefix, cacheForever(versionedStatic(versionedPrefix)))
	if avatarsDir != "" {
		// Registered as a more specific pattern than "/static/" above;
		// net/http's ServeMux routes to the longest matching pattern
		// regardless of registration order, so this correctly takes
		// priority for anything under /static/avatars/.
		mux.Handle("GET /static/avatars/", http.StripPrefix("/static/avatars/", http.FileServer(http.Dir(avatarsDir))))
	}

	mux.Handle("GET /{$}", handler.requireAuth(http.HandlerFunc(handler.handleIndex)))
	mux.Handle("GET /api/dialogs", handler.requireAuthAPI(http.HandlerFunc(handler.handleDialogs)))
	mux.Handle("GET /api/dialogs/{id}", handler.requireAuthAPI(http.HandlerFunc(handler.handleDialogMessages)))
	mux.Handle("GET /api/memory", handler.requireAuthAPI(http.HandlerFunc(handler.handleGetMemory)))
	mux.Handle("PUT /api/memory", handler.requireAuthAPI(http.HandlerFunc(handler.handlePutMemory)))
	mux.Handle("GET /api/session", handler.requireAuthAPI(http.HandlerFunc(handler.handleSessionCheck)))
	mux.Handle("GET /api/turn-status", handler.requireAuthAPI(http.HandlerFunc(handler.handleTurnStatus)))
	if avatarsDir != "" {
		mux.Handle("POST /api/profile/avatar", handler.requireAuthAPI(http.HandlerFunc(handler.handlePostAvatar)))
	}

	// Registration/management require being logged in already (adding a
	// passkey from the profile screen); login is of course the one pair
	// that must be reachable while unauthenticated — it *is* a login
	// mechanism. The probe pair is the PRF-capture follow-up ceremony (see
	// internal/webauthn.Service.BeginKeyProbe). Every route is registered
	// always and gated per request by requirePasskeys (auth Info).
	passkeyAPI := func(next http.HandlerFunc) http.Handler {
		return handler.requirePasskeys(handler.requireAuthAPI(next))
	}
	mux.Handle("POST /api/webauthn/register/begin", passkeyAPI(handler.handleWebAuthnRegisterBegin))
	mux.Handle("POST /api/webauthn/register/finish", passkeyAPI(handler.handleWebAuthnRegisterFinish))
	mux.Handle("POST /api/webauthn/login/begin", handler.requirePasskeys(http.HandlerFunc(handler.handleWebAuthnLoginBegin)))
	mux.Handle("POST /api/webauthn/login/finish", handler.requirePasskeys(http.HandlerFunc(handler.handleWebAuthnLoginFinish)))
	mux.Handle("GET /api/webauthn/credentials", passkeyAPI(handler.handleWebAuthnListCredentials))
	mux.Handle("DELETE /api/webauthn/credentials/{id}", passkeyAPI(handler.handleWebAuthnDeleteCredential))
	mux.Handle("POST /api/webauthn/register/probe-begin", passkeyAPI(handler.handleWebAuthnRegisterProbeBegin))
	mux.Handle("POST /api/webauthn/register/probe-finish", passkeyAPI(handler.handleWebAuthnRegisterProbeFinish))

	if notifySvc != nil {
		mux.Handle("GET /api/notifications", handler.requireAuthAPI(http.HandlerFunc(handler.handleGetNotifications)))
		mux.Handle("POST /api/notifications/read", handler.requireAuthAPI(http.HandlerFunc(handler.handlePostNotificationsRead)))
		mux.Handle("GET /api/notifications/unread-count", handler.requireAuthAPI(http.HandlerFunc(handler.handleGetUnreadCount)))
		if notifySvc.WebPushEnabled() {
			mux.Handle("GET /api/push/vapid-key", handler.requireAuthAPI(http.HandlerFunc(handler.handleGetVAPIDKey)))
			mux.Handle("POST /api/push/subscribe", handler.requireAuthAPI(http.HandlerFunc(handler.handlePostPushSubscribe)))
			mux.Handle("DELETE /api/push/subscribe", handler.requireAuthAPI(http.HandlerFunc(handler.handleDeletePushSubscribe)))
		}
	}
	handler.mux = mux

	return handler, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

// versionedStatic rewrites a request under prefix (e.g. "/static/v<hash>/")
// back to the plain "/static/..." path staticFS actually holds, then serves
// it from the embedded FS. The version segment only exists to make the URL
// change when the build's assets change; it carries no other meaning, so
// there's nothing to validate.
func versionedStatic(prefix string) http.Handler {
	fileServer := http.FileServerFS(staticFS)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r2 := new(http.Request)
		*r2 = *r
		r2.URL = new(url.URL)
		*r2.URL = *r.URL
		r2.URL.Path = "/static/" + strings.TrimPrefix(r.URL.Path, prefix)
		fileServer.ServeHTTP(w, r2)
	})
}

// cacheForever marks a response as safe for browsers/proxies to cache
// indefinitely without revalidating — only correct for content served at a
// content-derived URL (see versionedStatic), since the only way to get a
// client to see new content is to change the URL.
func cacheForever(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		next.ServeHTTP(w, r)
	})
}

// handleServiceWorker serves static/js/sw.js at the root-scope /sw.js path
// with no-cache headers. The service worker file itself is minimal (fetch
// passthrough) — its purpose is solely to satisfy the browser's PWA
// installability check, not to provide offline support.
func (h *Handler) handleServiceWorker(w http.ResponseWriter, r *http.Request) {
	data, err := staticFS.ReadFile("static/js/sw.js")
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/javascript")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

// handleManifest renders the PWA manifest with the current build's
// AssetVersion baked into its icon URLs, so the icons get the same
// cache-forever treatment as every other static asset — unlike the
// manifest's own URL, which must stay fixed (see the route registration
// comment in New).
func (h *Handler) handleManifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json")
	_ = h.manifestTmpl.Execute(w, manifestData{AssetVersion: h.assetVersion})
}

func (h *Handler) handleIndex(w http.ResponseWriter, r *http.Request) {
	passkeys, err := h.passkeysEnabled(r.Context())
	if err != nil {
		h.logger.Warn("auth: info failed", "error", err)
		http.Error(w, errAuthUnavailableText, http.StatusBadGateway)
		return
	}
	user := currentUser(r)
	lang := h.resolveLanguage(r, user)
	strings := localizedStrings(lang)
	userView := h.currentUserView(user)

	data := indexPageData{
		Lang:            lang,
		Strings:         strings,
		StringsJSON:     stringsJSON(strings),
		User:            userView,
		UserJSON:        toJSON(userView),
		Languages:       languageOptions(lang),
		WebAuthnEnabled: passkeys,
		NotifyEnabled:   h.notify != nil,
		PushEnabled:     h.notify != nil && h.notify.WebPushEnabled(),
		AssetVersion:    h.assetVersion,
	}

	// no-store: this is the PWA's shell document, served at the fixed "/"
	// URL an installed home-screen icon always reopens — unlike the
	// versioned /static/vX/ assets it references, there's no URL change to
	// bust a cache with, so it must never be cached at all or an installed
	// app can get stuck on a stale build until the OS evicts it. Pairs with
	// the "Refresh" button on the profile screen (screens/profile.js), which
	// calls location.reload() to force this fetch on demand.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = h.indexTmpl.Execute(w, data)
}

// handleDialogs lists the logged-in user's own conversations, newest first.
// It deliberately ignores any user_id the client might send: history is only
// ever browsable for yourself, never for another account.
func (h *Handler) handleDialogs(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)

	limit := defaultDialogLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}

	conversations, err := h.history.RecentConversations(r.Context(), user.Username, limit)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, conversations)
}

// handleDialogMessages returns one conversation's messages, but only if it
// belongs to the logged-in user — otherwise a guessable conversation id
// would leak another account's dialog.
func (h *Handler) handleDialogMessages(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	id := r.PathValue("id")

	conv, err := h.history.GetConversation(r.Context(), id)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if conv == nil || conv.UserID != user.Username {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	messages, err := h.history.ConversationMessages(r.Context(), id)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, toMessageViews(messages))
}

// handleTurnStatus reports whether the logged-in user currently has an
// Orchestrator.Handle turn in flight, on any channel (HA, web, Telegram,
// scheduled) — chat.js polls this every ~5s (and checks it on mount/
// reconnect) as the fallback/confirmation for the live WS
// turn_in_progress/turn_started/turn_ended events, so a dropped WS
// connection during a long turn never leaves the client guessing. See
// TurnTracker.
func (h *Handler) handleTurnStatus(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	inProgress, startedAt := h.turns.TurnStatus(user.Username)
	resp := map[string]any{"in_progress": inProgress}
	if inProgress {
		resp["started_at"] = startedAt.Format(time.RFC3339)
	}
	writeJSON(w, resp)
}

// messageView adds the web renderer's Blocks alongside a stored
// history.Message — computed on read, not persisted, since it's 100%
// derivable from Content and persisting would mean backfilling on every
// future replyformat parser-rule tweak. Only assistant messages get
// Blocks: user messages are rendered client-side with the existing
// backtick-only inline-text.js path, matching chat.js's live WS rendering
// (see ChatEvent.Blocks in agent_loop/orchestrator.go, computed the same
// way in publishChatMessage).
type messageView struct {
	history.Message
	Blocks []replyformat.Block `json:"blocks,omitempty"`
}

func toMessageViews(messages []history.Message) []messageView {
	views := make([]messageView, len(messages))
	for i, msg := range messages {
		views[i] = messageView{Message: msg}
		if msg.Role == "assistant" {
			views[i].Blocks = replyformat.Parse(msg.Content)
		}
	}
	return views
}

// handleGetMemory returns the logged-in user's memory file content, so the
// dashboard can show/edit it. An empty content means they have no memory
// file yet — not an error.
func (h *Handler) handleGetMemory(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)

	content, err := h.memory.Read(user.Username)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, memoryView{Content: content})
}

// handlePutMemory overwrites the logged-in user's entire memory file with
// the submitted content — the dashboard editor's save action.
func (h *Handler) handlePutMemory(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)

	var body memoryView
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if err := h.memory.Write(user.Username, body.Content); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, memoryView{Content: body.Content})
}

// memoryView is the JSON shape for GET/PUT /api/memory.
type memoryView struct {
	Content string `json:"content"`
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
