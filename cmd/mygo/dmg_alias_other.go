//go:build !darwin

package main

import "time"

func dmgFileAlias(mnt, volName, bgName string) ([]byte, error) {
	now := time.Now().UTC()
	return encodeMacAliasV2(macAliasInfo{
		volumeName:      volName,
		volumeMountPath: "/Volumes/" + volName,
		volumeCreated:   now,
		folderName:      volName,
		folderCNID:      2,
		fileName:        bgName,
		fileCNID:        3,
		fileCreated:     now,
	}), nil
}
