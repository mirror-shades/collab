package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"collab/internal/update"
)

// Version is this build's version. build.go sets it from COLLAB_VERSION,
// which the release workflow sets to the tag; any other build is "dev" and
// never updates itself.
var Version = "dev"

// UpdateRepo is the GitHub repository whose releases the app updates from.
var UpdateRepo = "mirror-shades/colab"

// UpdateInfo is what the window shows about updates.
type UpdateInfo struct {
	Current   string `json:"current"`   // this build's version
	Available string `json:"available"` // a newer release's version, or ""
	URL       string `json:"url"`       // that release's page
}

// updates holds the newer release last found, for InstallUpdate.
var updates struct {
	sync.Mutex
	rel        *update.Release
	installing bool
}

func updater() update.Source { return update.Source{Repo: UpdateRepo} }

// cleanUpUpdate removes what the last update left behind (on Windows, the
// old program, which could not be deleted while it ran).
func cleanUpUpdate() {
	if exe, err := update.Executable(); err == nil {
		updater().Cleanup(exe)
	}
}

// CheckForUpdate looks for a published release newer than this build.
func (a *App) CheckForUpdate() (UpdateInfo, error) {
	info := UpdateInfo{Current: Version}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rel, err := updater().Latest(ctx, Version)
	if err != nil {
		return info, fmt.Errorf("could not check for updates: %v", err)
	}
	updates.Lock()
	updates.rel = rel
	updates.Unlock()
	if rel != nil {
		info.Available, info.URL = rel.Version, rel.URL
	}
	return info, nil
}

// InstallUpdate downloads the release CheckForUpdate found, puts it in
// place of this program, starts it and closes this one.
func (a *App) InstallUpdate() error {
	rel, err := installUpdate()
	if err != nil {
		return err
	}
	exe, err := update.Executable()
	if err != nil {
		return err
	}
	if err := updater().Restart(exe); err != nil {
		return fmt.Errorf("updated to %s, but could not start it: %v. Close collab and open it again", rel.Version, err)
	}
	wruntime.Quit(a.ctx)
	return nil
}

// installUpdate puts the release CheckForUpdate found in place of this
// program, without starting it, and returns it.
func installUpdate() (*update.Release, error) {
	updates.Lock()
	rel := updates.rel
	busy := updates.installing
	if rel != nil && !busy {
		updates.installing = true
	}
	updates.Unlock()
	if rel == nil {
		return nil, fmt.Errorf("there is no update to install")
	}
	if busy {
		return nil, fmt.Errorf("the update is already being installed")
	}
	defer func() {
		updates.Lock()
		updates.installing = false
		updates.Unlock()
	}()

	exe, err := update.Executable()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	if err := updater().Install(ctx, rel, exe); err != nil {
		return nil, err
	}
	return rel, nil
}

// OpenUpdatePage opens the newer release's page in the browser, to
// download it by hand when collab cannot update itself.
func (a *App) OpenUpdatePage() {
	updates.Lock()
	rel := updates.rel
	updates.Unlock()
	url := "https://github.com/" + UpdateRepo + "/releases/latest"
	if rel != nil && rel.URL != "" {
		url = rel.URL
	}
	wruntime.BrowserOpenURL(a.ctx, url)
}
