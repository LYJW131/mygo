//go:build !js

package mygo

import (
	"context"
	"errors"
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
	// Stop treating this as disposable work before the helper can take
	// ownership of it on macOS.
	if err := os.Remove(filepath.Join(p.work, preparedLock)); err != nil && !errors.Is(err, os.ErrNotExist) {
		// Windows cannot remove the marker while its lock is open.
		p.lock.Close()
		if err := os.Remove(filepath.Join(p.work, preparedLock)); err != nil {
			p.commit = nil
			return errors.Join(err, os.RemoveAll(p.work))
		}
	} else {
		p.lock.Close()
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

// Prepared files can live until quit. Hold a lock for their lifetime so a
// second launch can distinguish abandoned preparations from live ones.
func (p *PreparedUpdate) hold() (*PreparedUpdate, error) {
	f, err := openSingleInstanceLock(filepath.Join(p.work, preparedLock))
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, errors.New("mygo: update directory already in use")
	}
	p.lock = f
	return p, nil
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
		if err == nil {
			if err := os.RemoveAll(work); err != nil {
				log.Printf("mygo: removing abandoned update files: %v", err)
			}
		}
	}
}
