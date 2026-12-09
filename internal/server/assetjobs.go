package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"collab/internal/pixellab"
)

// AssetJob is a Pixel Lab background job started for a member. Pixel Lab
// sees one studio account, so this record is what ties a job to the
// member who may read it, and to the ledger once it ends.
type AssetJob struct {
	ID          string          `json:"id"`
	Member      string          `json:"member"`
	Kind        string          `json:"kind"`
	Game        string          `json:"game,omitempty"`
	Description string          `json:"description,omitempty"`
	Started     time.Time       `json:"started"`
	CharacterID string          `json:"character_id,omitempty"`
	TilesetID   string          `json:"tileset_id,omitempty"`
	Usage       *pixellab.Usage `json:"usage,omitempty"` // as quoted when it started
	Model       string          `json:"model,omitempty"` // a fal.ai job: its model
	Settled     bool            `json:"settled,omitempty"`
}

// keepSettledJobs is how long a finished job stays readable.
const keepSettledJobs = 30 * 24 * time.Hour

// AssetJobStore keeps jobs in memory and persists them as JSON.
type AssetJobStore struct {
	mu   sync.Mutex
	path string
	jobs map[string]*AssetJob
}

// OpenAssetJobs loads (or starts) the job file.
func OpenAssetJobs(path string) (*AssetJobStore, error) {
	s := &AssetJobStore{path: path, jobs: map[string]*AssetJob{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var data struct {
		Jobs map[string]*AssetJob `json:"jobs"`
	}
	if err := json.Unmarshal(b, &data); err != nil {
		return nil, err
	}
	if data.Jobs != nil {
		s.jobs = data.Jobs
	}
	return s, nil
}

// Add records a newly started job.
func (s *AssetJobStore) Add(j AssetJob) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs[j.ID] = &j
	return s.saveLocked()
}

// Get returns a copy of the job, or false.
func (s *AssetJobStore) Get(id string) (AssetJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	if !ok {
		return AssetJob{}, false
	}
	return *j, true
}

// Settle marks the job's charge as recorded and reports whether this call
// did it, so a charge goes in the ledger once however many polls race.
func (s *AssetJobStore) Settle(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	if !ok || j.Settled {
		return false, nil
	}
	j.Settled = true
	return true, s.saveLocked()
}

// Unsettled returns the jobs whose charge is not in the ledger yet.
func (s *AssetJobStore) Unsettled() []AssetJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []AssetJob
	for _, j := range s.jobs {
		if !j.Settled {
			out = append(out, *j)
		}
	}
	return out
}

func (s *AssetJobStore) saveLocked() error {
	cutoff := time.Now().Add(-keepSettledJobs)
	for id, j := range s.jobs {
		if j.Settled && j.Started.Before(cutoff) {
			delete(s.jobs, id)
		}
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(struct {
		Jobs map[string]*AssetJob `json:"jobs"`
	}{s.jobs}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
