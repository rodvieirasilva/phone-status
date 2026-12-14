package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/build"
	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/updates"
)

// The update check cache keeps the startup warning non-blocking: commands only
// read it, while serve/updates refresh it over the network.
type updateCache struct {
	CheckedAt time.Time `json:"checked_at"`
	Latest    string    `json:"latest"`
}

func updateCachePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, config.AppName, "update-check.json"), nil
}

// warnUpdate prints a one-line notice when the cache knows of a newer release.
func (a *App) warnUpdate(cfg config.Config, g globalOpts) {
	if !cfg.Update.Enabled || g.noUpdateCheck || g.quiet || build.Version == "dev" || a.Getenv("CI") != "" {
		return
	}
	path, err := updateCachePath()
	if err != nil {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var cache updateCache
	if json.Unmarshal(b, &cache) != nil || cache.Latest == "" {
		return
	}
	if updates.Newer(build.Version, cache.Latest) {
		fmt.Fprintf(a.Stderr, "phone-status %s: newer release %s available - run 'phone-status update'\n",
			build.Version, cache.Latest)
	}
}

// refreshUpdateCache performs a network check and stores the result.
func (a *App) refreshUpdateCache(cfg config.Config) {
	if !cfg.Update.Enabled || build.Version == "dev" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Update.Timeout.Value())
	defer cancel()
	u := a.newUpdater(cfg.Update.Source, cfg.Update.Repo, cfg.Update.Timeout.Value())
	res, err := u.Check(ctx, build.Version)
	if err != nil {
		return
	}
	path, err := updateCachePath()
	if err != nil {
		return
	}
	data, err := json.Marshal(updateCache{CheckedAt: a.Now(), Latest: res.Latest})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o644)
}
