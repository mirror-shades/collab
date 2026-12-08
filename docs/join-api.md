# Join API

The only endpoint friends' machines talk to directly. It turns an invite code
into a forge account in the group's organization, and a token. The account
joins the organization's `members` team, which can work on every game
there and create new ones. The forge admin key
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
  "org": "games"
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
to git's credential helper. The app then lists the organization's
repositories (`GET /api/v1/orgs/{org}/repos`) and downloads a game when the
person clicks it. Older servers sent `repo_url` (one game) instead of `org`;
the app still accepts that and treats the repo's owner as the organization.

## `POST /api/refresh`

Swaps a member's token for one with the scopes the app needs now. Tokens
keep the scopes they were made with, so people who joined before the app
needed a scope get it this way instead of joining again. The app calls it
by itself when the forge refuses a token for a missing scope, then retries.

Request: `{"user": "sam", "token": "the-current-token"}`. Success `200` is
the same shape as `/api/join`. `403` means the token is dead or not that
user's; `404` means the server predates this endpoint.

The server proves the token is theirs before issuing a new one:

1. `GET /api/v1/user` with the token. `200` names the owner. `403` (no
   `read:user` scope) means it is valid but cannot say whose. `401` means
   it is dead.
2. As admin, set the user a fresh random password (members never use it),
   then list their tokens with it. One of them must end in the same eight
   characters as the presented token.
3. Mint `collab-launcher-<time>` with the current scopes and delete the
   old token.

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
    if err := s.forge.AddMember(r.Context(), username); err != nil { // the members team
        writeErr(w, http.StatusInternalServerError, "could not add you to the team")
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
        "org":       s.org,
    })
}
```

Notes:

- `TakeInvite` must be atomic (a DB update with `WHERE used = false`) so two
  people can't redeem the same code.
- `slug` must handle collisions (`sam`, `sam-2`) and reserved names.
- Rate-limit by IP; invites are the only credential.
- The member's token has repository, issue and organization scopes (to list
  and create games) and read:user; never admin.
- Everything here is stdlib + the forge's HTTP API; no extra services.
