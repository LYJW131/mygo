//go:build darwin

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// dmgFileAlias builds a Carbon Alias v2 record for bgName sitting at the root
// of the mounted DMG volume mnt.
func dmgFileAlias(mnt, volName, bgName string) ([]byte, error) {
	volFi, err := os.Stat(mnt)
	if err != nil {
		return nil, fmt.Errorf("stat mounted DMG volume %s: %w", mnt, err)
	}
	bgPath := filepath.Join(mnt, bgName)
	fileFi, err := os.Stat(bgPath)
	if err != nil {
		return nil, fmt.Errorf("stat DMG background %s: %w", bgPath, err)
	}
	volSt, ok1 := volFi.Sys().(*syscall.Stat_t)
	fileSt, ok2 := fileFi.Sys().(*syscall.Stat_t)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("unexpected stat type for DMG background alias")
	}
	return encodeMacAliasV2(macAliasInfo{
		volumeName:      volName,
		volumeMountPath: "/Volumes/" + volName,
		volumeCreated:   statBirthTime(volSt, volFi.ModTime()),
		folderName:      volName,
		folderCNID:      uint32(volSt.Ino),
		fileName:        bgName,
		fileCNID:        uint32(fileSt.Ino),
		fileCreated:     statBirthTime(fileSt, fileFi.ModTime()),
	}), nil
}

func statBirthTime(st *syscall.Stat_t, fallback time.Time) time.Time {
	if st.Birthtimespec.Sec > 0 {
		return time.Unix(st.Birthtimespec.Sec, st.Birthtimespec.Nsec)
	}
	return fallback
}
