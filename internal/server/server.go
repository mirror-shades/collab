// Package server implements the join endpoint: invite in, forge account
// and token out. Every member joins one team in one organization, so they
// can see and work on every game in it.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"collab/internal/avatar"
)

// ErrInvalidInvite means the code is unknown, used, or expired.
var ErrInvalidInvite = errors.New("invalid invite")

// ErrNameTaken means the forge already has a user with that username; the
// join then tries the next one (sam-2).
var ErrNameTaken = errors.New("name already taken")

// ErrBadToken means a token is not valid, or does not belong to the user.
var ErrBadToken = errors.New("token not recognized")

// Forge is the part of the forge the join endpoint needs.
type Forge interface {
	CreateUser(ctx context.Context, username, displayName string) error
	CreateToken(ctx context.Context, username string) (string, error)
	// AddMember puts the user in the team that can work on every game.
	AddMember(ctx context.Context, username string) error
	// SetAvatar sets the account's picture (a PNG); call it before
	// CreateToken, while the server can still sign in as them.
	SetAvatar(ctx context.Context, username string, png []byte) error
	// RefreshToken checks that token belongs to username and swaps it for
	// one with the scopes the app needs now.
	RefreshToken(ctx context.Context, username, token string) (string, error)
}

// Config holds what is handed back to the launcher.
type Config struct {
	PublicURL string
	ForgeURL  string
	Org       string // the forge organization that holds every game
}

// Server handles join requests.
type Server struct {
	Invites *InviteStore
	Forge   Forge
	Config  Config
	Limiter *Limiter
	// Assets is art (Pixel Lab) and sound (fal.ai) generation; nil when
	// the server has neither key.
	Assets *Assets
	// Games renames, describes and archives games; nil leaves that off.
	Games *Games
	// Library is the studio's shared asset library; nil leaves it off.
	Library *Library
	// Packs is the curated catalog of third-party asset packs; nil leaves
	// it off.
	Packs *Packs
}

// New builds a join server.
func New(invites *InviteStore, forge Forge, cfg Config, limiter *Limiter) *Server {
	if cfg.ForgeURL == "" {
		cfg.ForgeURL = cfg.PublicURL
	}
	return &Server{Invites: invites, Forge: forge, Config: cfg, Limiter: limiter}
}

// Handler returns the HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/check", s.handleCheck)
	mux.HandleFunc("POST /api/join", s.handleJoin)
	mux.HandleFunc("POST /api/refresh", s.handleRefresh)
	mux.HandleFunc("GET /api/assets/status", s.handleAssetStatus)
	if s.Assets != nil {
		s.Assets.routes(mux)
	}
	if s.Games != nil {
		s.Games.routes(mux)
	}
	if s.Library != nil {
		s.Library.routes(mux)
	}
	if s.Packs != nil {
		s.Packs.routes(mux)
	}
	return mux
}

// handleAssetStatus tells the app whether art generation is set up.
func (s *Server) handleAssetStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{
		"enabled": s.Assets != nil && s.Assets.PL != nil, // art
		"sound":   s.Assets != nil && s.Assets.Fal != nil,
	})
}

// handleCheck says whether an invite would be accepted, without using it:
// the app checks the code on its first screen and only redeems it, with
// the person's name, a screen later. Rate limited like joining, so it is
// no faster a way to guess codes.
func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	if s.Limiter != nil && !s.Limiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many attempts")
		return
	}
	var req struct {
		Invite string `json:"invite"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	req.Invite = strings.TrimSpace(req.Invite)
	if req.Invite == "" {
		writeError(w, http.StatusBadRequest, "invite is required")
		return
	}
	if !s.Invites.Valid(req.Invite) {
		writeError(w, http.StatusForbidden, "invalid invite")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleJoin(w http.ResponseWriter, r *http.Request) {
	if s.Limiter != nil && !s.Limiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many attempts")
		return
	}

	var req struct {
		Invite string `json:"invite"`
		Name   string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	req.Invite = strings.TrimSpace(req.Invite)
	req.Name = strings.TrimSpace(req.Name)
	if req.Invite == "" || req.Name == "" {
		writeError(w, http.StatusBadRequest, "invite and name are required")
		return
	}
	if len([]rune(req.Name)) > 40 {
		writeError(w, http.StatusBadRequest, "name is too long")
		return
	}

	if _, err := s.Invites.Take(req.Invite); err != nil {
		writeError(w, http.StatusForbidden, "invalid invite")
		return
	}

	ctx := r.Context()

	// Every join is a new account. Names don't have to be unique: someone
	// who lost their account joins again as "Logan" and becomes logan-2,
	// still shown as Logan.
	username, err := s.createUser(ctx, req.Name)
	if err != nil {
		s.Invites.Release(req.Invite)
		log.Printf("join: create user for %q: %v", req.Name, err)
		writeError(w, http.StatusInternalServerError, "could not create the account")
		return
	}

	if err := s.Forge.AddMember(ctx, username); err != nil {
		s.Invites.Release(req.Invite)
		log.Printf("join: add %q to the team: %v", username, err)
		writeError(w, http.StatusInternalServerError, "could not add you to the team")
		return
	}

	// a picture of their own, like a fresh GitHub account; not worth failing
	// the join over
	if png, err := avatar.New(); err != nil {
		log.Printf("join: avatar for %q: %v", username, err)
	} else if err := s.Forge.SetAvatar(ctx, username, png); err != nil {
		log.Printf("join: set avatar of %q: %v", username, err)
	}

	token, err := s.Forge.CreateToken(ctx, username)
	if err != nil {
		s.Invites.Release(req.Invite)
		log.Printf("join: create token for %q: %v", username, err)
		writeError(w, http.StatusInternalServerError, "could not create a token")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"user":      username,
		"token":     token,
		"forge_url": s.Config.ForgeURL,
		"org":       s.Config.Org,
	})
}

// maxSameName is how many accounts may share one name (logan ... logan-50).
const maxSameName = 50

// createUser makes an account shown as name, under the first free
// username: logan, then logan-2, logan-3 and so on.
func (s *Server) createUser(ctx context.Context, name string) (string, error) {
	base := slug(name)
	if len(base) > 26 {
		base = strings.Trim(base[:26], "-") // room for "-50"
	}
	for i := 1; i <= maxSameName; i++ {
		username := base
		if i > 1 {
			username = fmt.Sprintf("%s-%d", base, i)
		}
		err := s.Forge.CreateUser(ctx, username, name)
		if err == nil {
			return username, nil
		}
		if !errors.Is(err, ErrNameTaken) {
			return "", err
		}
	}
	return "", fmt.Errorf("%d accounts already use the name %q", maxSameName, name)
}

// handleRefresh gives a member who joined earlier a new token: the app
// asks for more scopes as it grows, and old tokens keep the old ones.
func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if s.Limiter != nil && !s.Limiter.Allow(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "too many attempts")
		return
	}

	var req struct {
		User  string `json:"user"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	req.User = strings.TrimSpace(req.User)
	req.Token = strings.TrimSpace(req.Token)
	if req.User == "" || req.Token == "" || req.User != slug(req.User) {
		writeError(w, http.StatusBadRequest, "user and token are required")
		return
	}

	token, err := s.Forge.RefreshToken(r.Context(), req.User, req.Token)
	if err != nil {
		log.Printf("refresh: %q: %v", req.User, err)
		if errors.Is(err, ErrBadToken) {
			writeError(w, http.StatusForbidden, "token not recognized")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not create a token")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"user":      req.User,
		"token":     token,
		"forge_url": s.Config.ForgeURL,
		"org":       s.Config.Org,
	})
}

// slug turns a display name into a forge-safe username.
func slug(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "friend"
	}
	if len(s) > 30 {
		s = strings.Trim(s[:30], "-")
	}
	return s
}

// clientIP is the key the rate limiter counts by.
//
// X-Forwarded-For is trusted only because collab-server listens on
// 127.0.0.1 behind Caddy, whose reverse_proxy overwrites that header with
// the real client address. Exposed directly, any client could set it and
// dodge the limiter.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// Limiter is a small sliding-window rate limiter.
type Limiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	Max    int
	Window time.Duration

	lastSweep time.Time
}

// NewLimiter allows max attempts per window per key.
func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{hits: map[string][]time.Time{}, Max: max, Window: window}
}

// Allow records one attempt and reports whether it is within the limit.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-l.Window)
	l.sweepLocked(now, cutoff)
	kept := l.hits[key][:0]
	for _, h := range l.hits[key] {
		if h.After(cutoff) {
			kept = append(kept, h)
		}
	}
	if len(kept) >= l.Max {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

// sweepLocked drops keys whose attempts have all left the window, at most
// once per window, so the map does not grow with every address ever seen.
func (l *Limiter) sweepLocked(now, cutoff time.Time) {
	if now.Sub(l.lastSweep) < l.Window {
		return
	}
	l.lastSweep = now
	for k, hs := range l.hits {
		if len(hs) == 0 || !hs[len(hs)-1].After(cutoff) {
			delete(l.hits, k)
		}
	}
}
