//go:build !js

package mygo

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// PreparedUpdate holds the verified files of an update. It is single-use.
// Do not copy it or prepare multiple replacements for the same application.
type PreparedUpdate struct {
	mu     sync.Mutex
	work   string
	lock   *os.File
	commit func() error
}

// Commit installs the prepared files. On macOS it starts the helper that
// replaces the app bundle after exit. A failed commit consumes the update.
func (p *PreparedUpdate) Commit() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.commit == nil {
		return errors.New("mygo: update is no longer pending")
	}
	// Claim the marker before handing the directory to the macOS helper.
	// Windows requires closing the lock before removing the marker.
	if err := p.lock.Close(); err != nil {
		p.commit = nil
		return errors.Join(err, os.RemoveAll(p.work))
	}
	if err := os.Remove(filepath.Join(p.work, preparedLock)); err != nil {
		p.commit = nil
		return errors.Join(err, os.RemoveAll(p.work))
	}
	err := p.commit()
	p.commit = nil
	if p.work != "" {
		if cleanup := os.RemoveAll(p.work); cleanup != nil {
			if err != nil {
				return errors.Join(err, cleanup)
			}
			log.Printf("mygo: removing update files: %v", cleanup)
		}
	}
	return err
}

func (p *PreparedUpdate) commitUnlessCanceled(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return errors.Join(err, p.Discard())
	}
	return p.Commit()
}

// Discard removes the prepared files without changing the installed app.
// It has no effect once the update has been committed.
func (p *PreparedUpdate) Discard() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.commit == nil {
		return nil
	}
	p.commit = nil
	return errors.Join(p.lock.Close(), os.RemoveAll(p.work))
}

const preparedLock = ".mygo-prepared.lock"

// Lock the directory before downloading: quit may interrupt preparation
// before its deferred cleanup runs. Keep it next to the app for renames.
func newPreparation(target string) (*PreparedUpdate, error) {
	work, err := os.MkdirTemp(filepath.Dir(target), preparedPattern(target))
	if err != nil {
		return nil, fmt.Errorf("cannot write next to the app: %w", err)
	}
	f, err := openSingleInstanceLock(filepath.Join(work, preparedLock))
	if err != nil || f == nil {
		if err == nil {
			err = errors.New("mygo: update directory already in use")
		}
		return nil, errors.Join(err, os.RemoveAll(work))
	}
	return &PreparedUpdate{work: work, lock: f}, nil
}

// Use a separate prefix for AppImages. Older builds remove all update
// directories beside an image on launch, even when another instance is live.
func preparedPattern(target string) string {
	if appImage() != "" {
		return ".pending" + workPattern(target)
	}
	return workPattern(target)
}

func cleanPreparedUpdates(target string) {
	dir, prefix := filepath.Dir(target), preparedPattern(target)
	entries, _ := readDirBounded(dir)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		work := filepath.Join(dir, entry.Name())
		marker := filepath.Join(work, preparedLock)
		f, err := os.OpenFile(marker, os.O_RDWR, 0)
		if err != nil {
			continue
		}
		err = lockFile(f)
		f.Close()
		if err == nil && os.Remove(marker) == nil {
			if err := os.RemoveAll(work); err != nil {
				log.Printf("mygo: removing abandoned update files: %v", err)
			}
		}
	}
}
