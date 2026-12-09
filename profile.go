package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"collab/internal/art"
	"collab/internal/forge"
)

// The profile: what you have sent to the team (submissions, from the
// forge) and generated (from the studio server's spend ledger, with what
// each cost), for the menu's Profile screen.

// Profile is everything the Profile screen shows.
type Profile struct {
	Login  string `json:"login"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`

	// Since is where the record starts: a year and a week back, so the
	// contribution graph's first column is full.
	Since time.Time `json:"since"`

	Submissions      []ProfileSubmission `json:"submissions"`
	SubmissionsError string              `json:"submissionsError,omitempty"`

	// Generations is every generation on record, not just the last year:
	// the spending totals are all-time.
	Generations      []art.Charge `json:"generations"`
	GenerationsError string       `json:"generationsError,omitempty"`
}

// ProfileSubmission is one SUBMIT: a pull request you opened.
type ProfileSubmission struct {
	Time   time.Time `json:"time"`
	Title  string    `json:"title"`
	Game   string    `json:"game"`
	URL    string    `json:"url"`
	Merged bool      `json:"merged"`
}

// Profile gathers your activity. Each half is fetched on its own, and one
// that fails says why in its Error field instead of failing the whole.
func (a *App) Profile() (Profile, error) {
	cfg := a.snapshot()
	if cfg.ForgeURL == "" || cfg.Token == "" {
		return Profile{}, fmt.Errorf("join the studio first")
	}
	p := Profile{
		Login:       cfg.ForgeUser,
		Name:        personName(cfg),
		Since:       time.Now().AddDate(-1, 0, -7),
		Submissions: []ProfileSubmission{},
		Generations: []art.Charge{},
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		if u, err := forge.New(cfg.ForgeURL, cfg.Token).CurrentUser(); err == nil {
			p.Login, p.Avatar = u.Login, u.AvatarURL
			if u.FullName != "" {
				p.Name = u.FullName
			}
		}
	}()
	go func() {
		defer wg.Done()
		pulls, err := forge.New(cfg.ForgeURL, cfg.Token).MyPulls(cfg.Org, p.Since)
		if err != nil {
			p.SubmissionsError = "Could not load your submissions: " + err.Error()
			return
		}
		for _, pr := range pulls {
			p.Submissions = append(p.Submissions, ProfileSubmission{
				Time: pr.Created, Title: pr.Title, Game: pr.Repository.Name, URL: pr.URL,
				Merged: pr.PullRequest != nil && pr.PullRequest.Merged,
			})
		}
	}()
	go func() {
		defer wg.Done()
		c, err := a.artClient()
		if err != nil {
			p.GenerationsError = err.Error()
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		charges, err := c.Mine(ctx)
		switch {
		case errors.Is(err, art.ErrOff):
			p.GenerationsError = "The studio server doesn't share generation records yet: generation is off, or the server needs updating."
		case err != nil:
			p.GenerationsError = "Could not load your generations: " + err.Error()
		case charges != nil:
			p.Generations = charges
		}
	}()
	wg.Wait()
	return p, nil
}
