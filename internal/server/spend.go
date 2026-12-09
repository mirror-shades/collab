package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"collab/internal/pixellab"
)

// SpendEntry is one charge in the spend ledger: who generated what, and
// what Pixel Lab billed for it. The server admin reads all of them; each
// member reads their own on their profile (GET /api/assets/mine).
type SpendEntry struct {
	Time        time.Time `json:"time"`
	Member      string    `json:"member"`
	Kind        string    `json:"kind"`
	JobID       string    `json:"job_id,omitempty"`
	Game        string    `json:"game,omitempty"`
	Description string    `json:"description,omitempty"`
	// Status is completed, failed, or unsettled (the job never reported
	// back; the charge is what Pixel Lab quoted when it started).
	Status      string   `json:"status"`
	USD         *float64 `json:"usd,omitempty"`
	Generations *float64 `json:"generations,omitempty"`
}

// Ledger is an append-only JSON-lines file of SpendEntry. Plain text on
// purpose: it outlives bugs in the job store and opens in any editor.
type Ledger struct {
	mu   sync.Mutex
	path string
}

// OpenLedger uses the ledger at path, creating its folder if needed.
func OpenLedger(path string) (*Ledger, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return &Ledger{path: path}, nil
}

// Add appends one entry and syncs it to disk.
func (l *Ledger) Add(e SpendEntry) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ForMember returns one member's entries, oldest first: what their
// profile shows them of their own spending.
func (l *Ledger) ForMember(member string) ([]SpendEntry, error) {
	l.mu.Lock()
	all, _, err := ReadLedger(l.path)
	l.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var out []SpendEntry
	for _, e := range all {
		if e.Member == member {
			out = append(out, e)
		}
	}
	return out, nil
}

// Charge is one of a member's own ledger entries, as their profile shows it.
type Charge struct {
	Time        time.Time `json:"time"`
	Kind        string    `json:"kind"`
	Game        string    `json:"game,omitempty"`
	Description string    `json:"description,omitempty"`
	Status      string    `json:"status"`
	USD         *float64  `json:"usd,omitempty"`
	Generations *float64  `json:"generations,omitempty"`
}

// handleMine lists the caller's own generations and what each cost.
func (a *Assets) handleMine(w http.ResponseWriter, r *http.Request, member string) {
	entries, err := a.Ledger.ForMember(member)
	if err != nil {
		log.Printf("assets: reading the ledger for %q: %v", member, err)
		writeError(w, http.StatusInternalServerError, "could not read the spending record")
		return
	}
	out := make([]Charge, 0, len(entries))
	for _, e := range entries {
		out = append(out, Charge{
			Time: e.Time, Kind: e.Kind, Game: e.Game, Description: e.Description,
			Status: e.Status, USD: e.USD, Generations: e.Generations,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"charges": out})
}

// ReadLedger returns every entry in the file at path, oldest first. A
// missing file is an empty ledger; a damaged line is skipped and counted.
func ReadLedger(path string) (entries []SpendEntry, skipped int, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var e SpendEntry
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			skipped++
			continue
		}
		entries = append(entries, e)
	}
	return entries, skipped, sc.Err()
}

func usageEntry(e SpendEntry, u *pixellab.Usage) SpendEntry {
	if u != nil {
		e.USD = u.USD
		e.Generations = u.Generations
	}
	return e
}

// SpendTotal is one row of a spend report.
type SpendTotal struct {
	Key         string
	Count       int
	USD         float64
	Generations float64
}

// SumSpend groups entries by key (member, game, ...) and totals each
// unit separately: Pixel Lab bills some calls in USD and some in
// subscription generations, and there is no fixed rate between them.
func SumSpend(entries []SpendEntry, key func(SpendEntry) string) []SpendTotal {
	byKey := map[string]*SpendTotal{}
	for _, e := range entries {
		k := key(e)
		t := byKey[k]
		if t == nil {
			t = &SpendTotal{Key: k}
			byKey[k] = t
		}
		t.Count++
		if e.USD != nil {
			t.USD += *e.USD
		}
		if e.Generations != nil {
			t.Generations += *e.Generations
		}
	}
	out := make([]SpendTotal, 0, len(byKey))
	for _, t := range byKey {
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].USD != out[j].USD {
			return out[i].USD > out[j].USD
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// FormatUSD prints an amount the way the report shows it.
func FormatUSD(v float64) string { return fmt.Sprintf("$%.2f", v) }
