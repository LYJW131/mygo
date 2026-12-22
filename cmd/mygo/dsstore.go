package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// This file writes the .DS_Store file that lays out the Finder window of a
// disk image (window bounds, icon size, icon positions). Finder reads it when
// the image is opened, so building the image needs no AppleScript and no
// Finder automation permission, and works headless. The layout matches the
// ds_store Python package used by dmgbuild (MIT licensed): the output is
// byte for byte what `DSStore.open(path, "w+")` writes for the same records.

// dsRecord is one .DS_Store record: a property (code) of a file in the
// folder, or of the folder itself when name is ".".
type dsRecord struct {
	name  string
	code  string // four characters
	kind  string // "long", "blob" or "type"
	value []byte // big-endian number, blob bytes or four-character type
}

func dsLong(name, code string, v uint32) dsRecord {
	return dsRecord{name, code, "long", binary.BigEndian.AppendUint32(nil, v)}
}

func dsBlob(name, code string, b []byte) dsRecord { return dsRecord{name, code, "blob", b} }

// dsIconLocation places the center of a file's icon, in points from the
// top-left corner of the window content.
func dsIconLocation(name string, x, y int) dsRecord {
	b := binary.BigEndian.AppendUint32(nil, uint32(x))
	b = binary.BigEndian.AppendUint32(b, uint32(y))
	b = append(b, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0, 0)
	return dsBlob(name, "Iloc", b)
}

func (r dsRecord) encode(b []byte) []byte {
	name := utf16.Encode([]rune(r.name))
	b = binary.BigEndian.AppendUint32(b, uint32(len(name)))
	for _, u := range name {
		b = binary.BigEndian.AppendUint16(b, u)
	}
	b = append(b, r.code...)
	b = append(b, r.kind...)
	if r.kind == "blob" {
		b = binary.BigEndian.AppendUint32(b, uint32(len(r.value)))
	}
	return append(b, r.value...)
}

// dsStore encodes a .DS_Store file holding records.
//
// The file is a buddy-allocated address space (after a 4-byte prefix) with a
// header at 0, the B-tree header ("DSDB") at 0x20, the allocator's root block
// at 0x800 and a single B-tree leaf at 0x2000. The records must fit in that
// leaf, which is plenty for the few records of a disk image window.
func dsStore(records []dsRecord) ([]byte, error) {
	records = slices.Clone(records)
	slices.SortStableFunc(records, func(a, b dsRecord) int {
		if c := strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)); c != 0 {
			return c
		}
		return strings.Compare(a.code, b.code)
	})
	node := binary.BigEndian.AppendUint32(nil, 0) // a leaf: no child pointer
	node = binary.BigEndian.AppendUint32(node, uint32(len(records)))
	for _, r := range records {
		node = r.encode(node)
	}
	const pageSize = 0x1000
	if len(node) > pageSize {
		return nil, fmt.Errorf(".DS_Store records need %d bytes, more than one page", len(node))
	}

	const (
		dsdbAddr = 0x20   // block 1, 2^5 bytes
		rootAddr = 0x800  // block 0, 2^11 bytes
		nodeAddr = 0x2000 // block 2, 2^13 bytes
	)
	file := make([]byte, 4+0x4000)
	file[3] = 1
	mem := file[4:] // allocator addresses are relative to this
	be := binary.BigEndian

	copy(mem, "Bud1")
	be.PutUint32(mem[4:], rootAddr)
	be.PutUint32(mem[8:], 0x800) // root block size
	be.PutUint32(mem[12:], rootAddr)
	copy(mem[16:], []byte{0, 0, 0x10, 0x0c, 0, 0, 0, 0x87, 0, 0, 0x20, 0x0b, 0, 0, 0, 0})

	be.PutUint32(mem[dsdbAddr:], 2) // root node: block 2
	be.PutUint32(mem[dsdbAddr+4:], 0)
	be.PutUint32(mem[dsdbAddr+8:], uint32(len(records)))
	be.PutUint32(mem[dsdbAddr+12:], 1) // nodes
	be.PutUint32(mem[dsdbAddr+16:], pageSize)

	root := mem[rootAddr:]
	be.PutUint32(root, 3) // blocks
	for i, addr := range []uint32{rootAddr | 11, dsdbAddr | 5, nodeAddr | 13} {
		be.PutUint32(root[8+4*i:], addr) // an offset with its log2 size
	}
	p := 8 + 256*4 // the block list is padded to 256 entries
	be.PutUint32(root[p:], 1)
	root[p+4] = 4
	copy(root[p+5:], "DSDB")
	be.PutUint32(root[p+9:], 1) // the B-tree header is block 1
	p += 13
	// Free lists by log2 size. Carving the blocks above out of the initial
	// 2 GiB leaves one free block of each other size at an offset equal to
	// its size.
	for width := range 32 {
		if width < 6 || width == 11 || width == 13 || width == 31 {
			p += 4
			continue
		}
		be.PutUint32(root[p:], 1)
		be.PutUint32(root[p+4:], 1<<width)
		p += 8
	}

	copy(mem[nodeAddr:], node)
	return file, nil
}

// binaryPlist encodes a flat dictionary of bools, ints, float64s and strings
// as a binary property list, laid out like Python's plistlib does it.
func binaryPlist(dict map[string]any) []byte {
	keys := make([]string, 0, len(dict))
	for k := range dict {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	// Objects: the dictionary, then its keys and values with equal scalars
	// shared.
	type scalar struct {
		kind  string
		value any
	}
	objs := []any{dict}
	refs := map[scalar]int{}
	ref := func(v any) int {
		keyVal := v
		if bs, ok := v.([]byte); ok {
			keyVal = string(bs)
		}
		k := scalar{fmt.Sprintf("%T", v), keyVal}
		if i, ok := refs[k]; ok {
			return i
		}
		refs[k] = len(objs)
		objs = append(objs, v)
		return len(objs) - 1
	}
	keyRefs := make([]int, len(keys))
	for i, k := range keys {
		keyRefs[i] = ref(k)
	}
	valRefs := make([]int, len(keys))
	for i, k := range keys {
		valRefs[i] = ref(dict[k])
	}

	sizeOf := func(n int) int {
		switch v := uint64(n); {
		case v < 1<<8:
			return 1
		case v < 1<<16:
			return 2
		case v < 1<<32:
			return 4
		}
		return 8
	}
	putUint := func(b []byte, v uint64, size int) []byte {
		for i := size - 1; i >= 0; i-- {
			b = append(b, byte(v>>(8*i)))
		}
		return b
	}
	refSize := sizeOf(len(objs))
	appendInt := func(b []byte, v int) []byte {
		switch {
		case v < 0:
			return putUint(append(b, 0x13), uint64(v), 8)
		case v < 1<<8:
			return append(b, 0x10, byte(v))
		case v < 1<<16:
			return putUint(append(b, 0x11), uint64(v), 2)
		case int64(v) < 1<<32:
			return putUint(append(b, 0x12), uint64(v), 4)
		}
		return putUint(append(b, 0x13), uint64(v), 8)
	}
	appendSize := func(b []byte, marker byte, n int) []byte {
		if n < 15 {
			return append(b, marker|byte(n))
		}
		return appendInt(append(b, marker|0xf), n)
	}

	var buf bytes.Buffer
	buf.WriteString("bplist00")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = buf.Len()
		var b []byte
		switch v := o.(type) {
		case map[string]any:
			b = appendSize(b, 0xd0, len(keys))
			for _, r := range keyRefs {
				b = putUint(b, uint64(r), refSize)
			}
			for _, r := range valRefs {
				b = putUint(b, uint64(r), refSize)
			}
		case bool:
			b = []byte{0x08}
			if v {
				b[0] = 0x09
			}
		case int:
			b = appendInt(b, v)
		case float64:
			b = putUint([]byte{0x23}, math.Float64bits(v), 8)
		case []byte:
			b = append(appendSize(b, 0x40, len(v)), v...)
		case string:
			if isASCII(v) {
				b = append(appendSize(b, 0x50, len(v)), v...)
			} else {
				u := utf16.Encode([]rune(v))
				b = appendSize(b, 0x60, len(u))
				for _, c := range u {
					b = binary.BigEndian.AppendUint16(b, c)
				}
			}
		default:
			panic(fmt.Sprintf("binaryPlist: unsupported %T", o))
		}
		buf.Write(b)
	}
	tableOffset := buf.Len()
	offsetSize := sizeOf(tableOffset)
	var t []byte
	for _, off := range offsets {
		t = putUint(t, uint64(off), offsetSize)
	}
	t = append(t, 0, 0, 0, 0, 0, 0, byte(offsetSize), byte(refSize))
	t = putUint(t, uint64(len(objs)), 8)
	t = putUint(t, 0, 8) // the top object
	t = putUint(t, uint64(tableOffset), 8)
	buf.Write(t)
	return buf.Bytes()
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// Finder window of disk images: the app on the left, a link to
// /Applications on the right (the layout create-dmg makes for quickgui).
const (
	dmgWindowX, dmgWindowY          = 200, 400 // bottom-left corner, from the bottom of the screen
	dmgWindowWidth, dmgWindowHeight = 660, 400
	dmgIconSize                     = 128
	dmgAppX, dmgAppY                = 180, 190
	dmgApplicationsX                = 480
	dmgApplicationsY                = 185
)

// dmgRecords lays out the window of a disk image holding app (the bundle's
// file name) and an Applications link.
func dmgRecords(app string) []dsRecord {
	return dmgRecordsWithBackground(app, nil)
}

// dmgRecordsWithBackground lays out a disk image window with an optional
// Carbon Alias v2 record pointing at the hidden background image on the
// mounted volume. When bgAlias is nil, the layout matches dmgRecords byte for
// byte. Note: omits the legacy pBBk bookmark record, which causes Finder on
// macOS Sequoia/Tahoe to ignore custom DMG backgrounds (dmgbuild#273).
func dmgRecordsWithBackground(app string, bgAlias []byte) []dsRecord {
	bwsp := map[string]any{
		"ShowStatusBar":         false,
		"WindowBounds":          fmt.Sprintf("{{%d, %d}, {%d, %d}}", dmgWindowX, dmgWindowY, dmgWindowWidth, dmgWindowHeight),
		"ContainerShowSidebar":  false,
		"PreviewPaneVisibility": false,
		"SidebarWidth":          180,
		"ShowTabView":           false,
		"ShowToolbar":           false,
		"ShowPathbar":           false,
		"ShowSidebar":           false,
	}
	icvp := map[string]any{
		"viewOptionsVersion":   1,
		"backgroundType":       0,
		"backgroundColorRed":   1.0,
		"backgroundColorGreen": 1.0,
		"backgroundColorBlue":  1.0,
		"gridOffsetX":          0.0,
		"gridOffsetY":          0.0,
		"gridSpacing":          100.0,
		"arrangeBy":            "none",
		"showIconPreview":      false,
		"showItemInfo":         false,
		"labelOnBottom":        true,
		"textSize":             16.0,
		"iconSize":             float64(dmgIconSize),
		"scrollPositionX":      0.0,
		"scrollPositionY":      0.0,
	}
	if len(bgAlias) > 0 {
		icvp["backgroundType"] = 2
		icvp["backgroundImageAlias"] = bgAlias
	}
	return []dsRecord{
		dsLong(".", "vSrn", 1),
		dsBlob(".", "bwsp", binaryPlist(bwsp)),
		dsBlob(".", "icvp", binaryPlist(icvp)),
		{".", "icvl", "type", []byte("icnv")}, // icon view
		dsIconLocation(app, dmgAppX, dmgAppY),
		dsIconLocation("Applications", dmgApplicationsX, dmgApplicationsY),
	}
}

// writeDSStore writes the layout of a disk image window to path.
func writeDSStore(path, app string) error {
	return writeDSStoreWithBackground(path, app, nil)
}

// writeDSStoreWithBackground writes the layout of a disk image window with an
// optional Carbon Alias v2 background image reference to path.
func writeDSStoreWithBackground(path, app string, bgAlias []byte) error {
	data, err := dsStore(dmgRecordsWithBackground(app, bgAlias))
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// macAliasInfo describes a file on a mounted macOS volume for encoding into a
// Carbon Alias v2 record (matching mac_alias.Alias.to_bytes).
type macAliasInfo struct {
	volumeName      string
	volumeMountPath string
	volumeCreated   time.Time
	folderName      string
	folderCNID      uint32
	fileName        string
	fileCNID        uint32
	fileCreated     time.Time
}

var macEpoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)

// encodeMacAliasV2 encodes info as a Carbon Alias version 2 binary record
// accepted by Finder's icvp.backgroundImageAlias across macOS 13 through 26.
func encodeMacAliasV2(info macAliasInfo) []byte {
	const (
		tagCarbonFolderName   = 0
		tagCNIDPath           = 1
		tagCarbonPath         = 2
		tagUnicodeFilename    = 14
		tagUnicodeVolumeName  = 15
		tagHighResVolCreated  = 16
		tagHighResFileCreated = 17
		tagPOSIXPath          = 18
		tagPOSIXMountPoint    = 19
	)

	carbonSanitize := func(s string) string { return strings.ReplaceAll(s, ":", "/") }
	appendPascal := func(b []byte, s string, width int) []byte {
		raw := []byte(carbonSanitize(s))
		if len(raw) > width-1 {
			raw = raw[:width-1]
		}
		out := make([]byte, width)
		out[0] = byte(len(raw))
		copy(out[1:], raw)
		return append(b, out...)
	}
	macSeconds := func(t time.Time) uint32 {
		if t.IsZero() {
			return 0
		}
		sec := t.UTC().Sub(macEpoch).Seconds()
		if sec < 0 {
			return 0
		}
		return uint32(sec)
	}
	macHighRes := func(t time.Time) uint64 {
		if t.IsZero() {
			return 0
		}
		sec := t.UTC().Sub(macEpoch).Seconds()
		if sec < 0 {
			return 0
		}
		return uint64(sec * 65536)
	}
	appendTag := func(b []byte, tag int16, val []byte) []byte {
		b = binary.BigEndian.AppendUint16(b, uint16(tag))
		b = binary.BigEndian.AppendUint16(b, uint16(len(val)))
		b = append(b, val...)
		if len(val)&1 == 1 {
			b = append(b, 0)
		}
		return b
	}
	appendUTF16Tag := func(b []byte, tag int16, s string) []byte {
		units := utf16.Encode([]rune(carbonSanitize(s)))
		val := make([]byte, 0, 2+2*len(units))
		val = binary.BigEndian.AppendUint16(val, uint16(len(units)))
		for _, u := range units {
			val = binary.BigEndian.AppendUint16(val, u)
		}
		return appendTag(b, tag, val)
	}

	b := make([]byte, 0, 320)
	// Header: 4 zero appinfo bytes, 2-byte length (backfilled), 2-byte version (2).
	b = append(b, 0, 0, 0, 0, 0, 0, 0, 2)
	// Fixed v2 body (142 bytes -> 150 bytes total with header).
	b = binary.BigEndian.AppendUint16(b, 0) // kind = file
	b = appendPascal(b, info.volumeName, 28)
	b = binary.BigEndian.AppendUint32(b, macSeconds(info.volumeCreated))
	b = append(b, 'H', '+')
	b = binary.BigEndian.AppendUint16(b, 0) // fixed disk
	b = binary.BigEndian.AppendUint32(b, info.folderCNID)
	b = appendPascal(b, info.fileName, 64)
	b = binary.BigEndian.AppendUint32(b, info.fileCNID)
	b = binary.BigEndian.AppendUint32(b, macSeconds(info.fileCreated))
	b = append(b, 0, 0, 0, 0)          // creator
	b = append(b, 0, 0, 0, 0)          // type
	b = append(b, 0xff, 0xff)          // levels_from = -1
	b = append(b, 0xff, 0xff)          // levels_to = -1
	b = append(b, 0, 0, 0, 0)          // volume attribute flags
	b = append(b, 0, 0)                // fs_id
	b = append(b, make([]byte, 10)...) // reserved

	// Tagged extensions (matching Finder & mac_alias order).
	folderName := info.folderName
	if folderName == "" {
		folderName = info.volumeName
	}
	if folderName != "" {
		b = appendTag(b, tagCarbonFolderName, []byte(carbonSanitize(folderName)))
	}
	var hr [8]byte
	binary.BigEndian.PutUint64(hr[:], macHighRes(info.volumeCreated))
	b = appendTag(b, tagHighResVolCreated, hr[:])
	binary.BigEndian.PutUint64(hr[:], macHighRes(info.fileCreated))
	b = appendTag(b, tagHighResFileCreated, hr[:])
	if info.folderCNID != 0 {
		var cnid [4]byte
		binary.BigEndian.PutUint32(cnid[:], info.folderCNID)
		b = appendTag(b, tagCNIDPath, cnid[:])
	}
	carbonPath := carbonSanitize(info.volumeName) + ":" + carbonSanitize(info.fileName)
	b = appendTag(b, tagCarbonPath, []byte(carbonPath))
	b = appendUTF16Tag(b, tagUnicodeFilename, info.fileName)
	b = appendUTF16Tag(b, tagUnicodeVolumeName, info.volumeName)
	b = appendTag(b, tagPOSIXPath, []byte("/"+info.fileName))
	if info.volumeMountPath != "" {
		b = appendTag(b, tagPOSIXMountPoint, []byte(info.volumeMountPath))
	}
	// End marker (-1, 0).
	b = append(b, 0xff, 0xff, 0, 0)
	binary.BigEndian.PutUint16(b[4:6], uint16(len(b)))
	return b
}
