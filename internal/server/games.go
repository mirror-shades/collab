package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
)

// Game settings: members can write to every game but not rename, describe
// or archive one (those need admin rights on the repository), so the
// server does it for them with its admin token.

// ErrGameExists means another game already has the name asked for.
var ErrGameExists = errors.New("there is already a game with that name")

// ErrNoGame means the organization has no game by that name.
var ErrNoGame = errors.New("no such game")

// GameEdit is what to change about a game; nil fields stay as they are.
type GameEdit struct {
	Name        *string `json:"name,omitempty"` // the repository's new name
	Description *string `json:"description,omitempty"`
	Archived    *bool   `json:"archived,omitempty"`
}

// GameRepo is a game's repository after a change.
type GameRepo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	CloneURL    string `json:"clone_url"`
	Archived    bool   `json:"archived"`
}

// GameForge changes a game's repository in the studio's organization.
type GameForge interface {
	MemberAuth
	EditGame(ctx context.Context, repo string, e GameEdit) (*GameRepo, error)
}

// Games serves the game settings routes.
type Games struct {
	Forge GameForge
	gate  *memberGate
}

// NewGames wires up game settings.
func NewGames(forge GameForge) *Games {
	return &Games{Forge: forge, gate: newMemberGate(forge)}
}

const maxGameDescription = 255

// repoName is what a game's repository may be called: what the app makes
// from a game's name ("space_race"), and what Forgejo accepts.
var repoName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,99}$`)

func validRepoName(s string) bool {
	return repoName.MatchString(s) && !strings.HasSuffix(strings.ToLower(s), ".git")
}

func (g *Games) routes(mux *http.ServeMux) {
	mux.HandleFunc("PATCH /api/games/{repo}", g.gate.wrap(g.handleEdit, 1<<16))
}

func (g *Games) handleEdit(w http.ResponseWriter, r *http.Request, member string) {
	repo := r.PathValue("repo")
	if !validRepoName(repo) {
		writeError(w, http.StatusBadRequest, "invalid game")
		return
	}
	var e GameEdit
	if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if e.Name == nil && e.Description == nil && e.Archived == nil {
		writeError(w, http.StatusBadRequest, "nothing to change")
		return
	}
	if e.Name != nil {
		*e.Name = strings.TrimSpace(*e.Name)
		if !validRepoName(*e.Name) {
			writeError(w, http.StatusBadRequest, "a game's name needs letters or numbers")
			return
		}
		if *e.Name == repo {
			e.Name = nil
		}
	}
	if e.Description != nil {
		*e.Description = strings.Join(strings.Fields(*e.Description), " ")
		if len([]rune(*e.Description)) > maxGameDescription {
			writeError(w, http.StatusBadRequest, "the description is too long")
			return
		}
	}

	out, err := g.Forge.EditGame(r.Context(), repo, e)
	switch {
	case errors.Is(err, ErrGameExists):
		writeError(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, ErrNoGame):
		writeError(w, http.StatusNotFound, err.Error())
		return
	case err != nil:
		log.Printf("games: %s changing %s: %v", member, repo, err)
		writeError(w, http.StatusBadGateway, "the forge refused the change")
		return
	}

	var did []string
	if e.Name != nil {
		did = append(did, "renamed it to "+out.Name)
	}
	if e.Description != nil {
		did = append(did, "changed its description")
	}
	if e.Archived != nil {
		if *e.Archived {
			did = append(did, "archived it")
		} else {
			did = append(did, "restored it")
		}
	}
	log.Printf("games: %s %s (%s)", member, strings.Join(did, ", "), repo)
	writeJSON(w, http.StatusOK, out)
}
