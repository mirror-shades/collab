package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

type memberHandler func(w http.ResponseWriter, r *http.Request, member string)

// memberGate lets only studio members through: the app sends the forge
// token it already has, and the forge says whose it is. Answers are kept
// for a few minutes so every request doesn't ask the forge again.
type memberGate struct {
	Auth MemberAuth

	mu    sync.Mutex
	seen  map[string]authHit // sha256(token) -> member
	clock func() time.Time
}

type authHit struct {
	member  string
	expires time.Time
}

func newMemberGate(auth MemberAuth) *memberGate {
	return &memberGate{Auth: auth, seen: map[string]authHit{}, clock: time.Now}
}

// wrap checks the forge token in "Authorization: token <t>" and limits the
// request body to maxBody.
func (g *memberGate) wrap(h memberHandler, maxBody int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "token ")
		token = strings.TrimSpace(token)
		if !ok || token == "" {
			writeError(w, http.StatusUnauthorized, "sign in first")
			return
		}
		sum := sha256.Sum256([]byte(token))
		key := hex.EncodeToString(sum[:])

		g.mu.Lock()
		hit, cached := g.seen[key]
		g.mu.Unlock()
		if !cached || g.clock().After(hit.expires) {
			m, err := g.Auth.Member(r.Context(), token)
			if err != nil {
				if errors.Is(err, ErrBadToken) {
					writeError(w, http.StatusUnauthorized, "token not recognized")
					return
				}
				log.Printf("checking a member's token: %v", err)
				writeError(w, http.StatusBadGateway, "could not reach the forge")
				return
			}
			hit = authHit{member: m, expires: g.clock().Add(authCacheFor)}
			g.mu.Lock()
			for k, v := range g.seen {
				if g.clock().After(v.expires) {
					delete(g.seen, k)
				}
			}
			g.seen[key] = hit
			g.mu.Unlock()
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		h(w, r, hit.member)
	}
}
