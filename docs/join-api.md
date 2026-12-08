# Join API

The only endpoint friends' machines talk to directly. It turns an invite code
into a forge account, a token, and the repo location. The forge admin key
never leaves the server.

## `POST /api/join`

Request:

```json
{
  "invite": "abc123",
  "name": "Sam"
}
```

Success `200`:

```json
{
  "user": "sam",
  "token": "forge-personal-access-token",
  "forge_url": "https://git.example.com",
  "repo_url": "https://git.example.com/studio/mygame.git"
}
```

Errors (JSON `{"error": "..."}`):

| Status | Meaning |
|---|---|
| 400 | missing invite or name |
| 403 | invalid or used invite |
| 409 | name already taken |
| 429 | too many attempts |
| 500 | server or forge failure |

Invites are single-use and expire. The client stores the token and hands it
to git's credential helper, then clones `repo_url`.

## Server sketch

```go
// POST /api/join
func (s *Server) handleJoin(w http.ResponseWriter, r *http.Request) {
    var req struct {
        Invite string `json:"invite"`
        Name   string `json:"name"`
    }
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Invite == "" || req.Name == "" {
        writeErr(w, http.StatusBadRequest, "invite and name are required")
        return
    }

    inv, err := s.db.TakeInvite(req.Invite) // atomic: marks used, checks expiry
    if err != nil {
        writeErr(w, http.StatusForbidden, "invalid invite")
        return
    }

    username := slug(req.Name) // e.g. "sam", "sam-2" if taken
    if err := s.forge.CreateUser(r.Context(), username, req.Name); err != nil {
        writeErr(w, http.StatusConflict, "name already taken")
        return
    }
    token, err := s.forge.CreateToken(r.Context(), username)
    if err != nil {
        writeErr(w, http.StatusInternalServerError, "could not create token")
        return
    }

    _ = inv
    json.NewEncoder(w).Encode(map[string]string{
        "user":      username,
        "token":     token,
        "forge_url": s.publicURL,
        "repo_url":  s.repoURL,
    })
}
```

Notes:

- `TakeInvite` must be atomic (a DB update with `WHERE used = false`) so two
  people can't redeem the same code.
- `slug` must handle collisions (`sam`, `sam-2`) and reserved names.
- Rate-limit by IP; invites are the only credential.
- The forge token should be scoped to the one repository, not admin.
- Everything here is stdlib + the forge's HTTP API; no extra services.
