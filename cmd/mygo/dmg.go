package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// finderHasCustomIcon is the Finder flag of folders with a custom icon.
const finderHasCustomIcon = 0x0400

// dmgFileName is "<slug>-<version>-<arch>.dmg", as
// "my-app-1.2.0-arm64.dmg", or "<slug>-<version>.dmg" for darwin/universal,
// which is for every Mac: each architecture's disk image is named apart, so
// that the builds of two, uploaded to one release or bucket, keep both.
// The slug keeps the name whole where it is uploaded, as GitHub drops what
// is not ASCII from the names of a release's files.
func dmgFileName(c *Config, goarch string) string {
	if goarch == "universal" {
		return c.slug() + "-" + fsName(c.Version) + ".dmg"
	}
	return c.slug() + "-" + fsName(c.Version) + "-" + goarch + ".dmg"
}

// buildDMG packages app, built for goarch, into a compressed, read-only
// disk image in dir and returns its path. Opening the image shows the app
// next to a link to /Applications; the Finder layout comes from a generated
// .DS_Store (see dsstore.go). Only hdiutil, which ships with macOS, is
// needed.
func buildDMG(c *Config, app, dir, goarch string, opts buildOptions) (_ string, err error) {
	notary := c.MacOS.Notarize != nil && !opts.skipNotarize
	// The app is notarized and stapled before it is copied into the image,
	// so that the copy users drag to /Applications has its ticket, which
	// Gatekeeper reads when it cannot ask Apple. Updates install the same
	// stapled app.
	if notary {
		if err := notarizeApp(c.MacOS.Notarize, app); err != nil {
			return "", err
		}
	}
	file := dmgFileName(c, goarch)
	t := con.start("Creating " + file)
	defer func() { t.end(err, "Created "+file) }()
	work, err := os.MkdirTemp(dir, ".dmg-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)

	// The image starts as a copy of a folder holding all it shows, which
	// hdiutil sizes: on HFS+ and APFS every file takes whole blocks, more
	// than the sizes add up to. ditto keeps the bundle exactly as signed,
	// and copies it without cloning: hdiutil counts the blocks a file
	// takes, fewer than its size in a sparse file, which HFS+ cannot keep
	// sparse.
	src := filepath.Join(work, "src")
	appName := filepath.Base(app)
	if err := os.Mkdir(src, 0o755); err != nil {
		return "", err
	}
	if err := command("ditto", "--noclone", app, filepath.Join(src, appName)); err != nil {
		return "", err
	}
	if err := os.Symlink("/Applications", filepath.Join(src, "Applications")); err != nil {
		return "", err
	}
	var bgName string
	if c.MacOS.DMGBackground != "" {
		var stagedBG string
		bgName, stagedBG, err = prepareDMGBackground(c.path(c.MacOS.DMGBackground), work)
		if err != nil {
			return "", fmt.Errorf("macos.dmgBackground: %w", err)
		}
		if err := copyFile(stagedBG, filepath.Join(src, bgName), 0o644); err != nil {
			return "", err
		}
	}
	// Finder hides the .app extension of bundles by default; hiding it with
	// the Finder flag, like create-dmg does, would make the signature fail
	// strict verification. Without a custom background image, .DS_Store needs
	// no on-volume CNIDs and can be written before creating the image.
	if bgName == "" {
		if err := writeDSStore(filepath.Join(src, ".DS_Store"), appName); err != nil {
			return "", err
		}
	}
	icon := filepath.Join(app, "Contents", "Resources", bundleIcon)
	hasIcon := fileExists(icon)
	if hasIcon {
		if err := copyFile(icon, filepath.Join(src, ".VolumeIcon.icns"), 0o644); err != nil {
			return "", err
		}
	}
	rw := filepath.Join(work, "rw.dmg")
	if err := createDMG(c.MacOS.DMGTitle, src, rw); err != nil {
		return "", err
	}

	// The writable image is mounted under /tmp, as create-dmg does with
	// -mountrandom /tmp, not next to it: macOS writes a .fseventsd folder
	// into volumes mounted under /Users, as in a project's build folder,
	// a moment after they are mounted, after it would be removed, and the
	// image would keep it (#3070). Not under $TMPDIR, which can be set
	// to a folder in /Users.
	mnt, err := os.MkdirTemp("/tmp", "mygo-dmg-")
	if err != nil {
		return "", err
	}
	defer os.Remove(mnt)
	disk, err := hdiutilAttachRetrying("-readwrite", "-noverify", "-noautoopen", "-nobrowse", "-mountpoint", mnt, rw)
	if err != nil {
		return "", err
	}
	attached := true
	defer func() {
		if attached {
			_ = exec.Command("hdiutil", "detach", "-force", disk).Run()
		}
	}()
	if hasIcon {
		if err := setFinderFlags(mnt, finderHasCustomIcon); err != nil {
			return "", err
		}
	}
	if bgName != "" {
		alias, err := dmgFileAlias(mnt, c.MacOS.DMGTitle, bgName)
		if err != nil {
			return "", err
		}
		if err := writeDSStoreWithBackground(filepath.Join(mnt, ".DS_Store"), appName, alias); err != nil {
			return "", err
		}
	}
	// Created by macOS while the image is mounted.
	_ = os.RemoveAll(filepath.Join(mnt, ".fseventsd"))
	_ = os.RemoveAll(filepath.Join(mnt, ".Trashes"))
	if err := hdiutilRetrying("detach", disk); err != nil {
		return "", err
	}
	attached = false

	// LZMA gives the smallest images; it needs macOS 10.15, below the
	// minimum MyGo supports.
	dmg := filepath.Join(dir, file)
	if err := convertDMG(rw, dmg); err != nil {
		return "", err
	}
	if opts.sign != "-" {
		args := []string{"--force", "--timestamp", "--sign", opts.sign, dmg}
		if out, err := signCode(file, opts.sign, args...); err != nil {
			return "", fmt.Errorf("codesign %s: %v\n%s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
	}
	t.done("Created " + file)
	if notary {
		if err := notarize(c.MacOS.Notarize, dmg); err != nil {
			return "", err
		}
	}
	return dmg, nil
}

// convertDMG writes rw as a compressed read-only image. macOS 27 fails
// "hdiutil convert" with "Resource temporarily unavailable", and asks for
// "diskutil image create from" instead, which overwrites dmg as -ov does;
// older systems, whose diskutil has no image verb, use hdiutil.
func convertDMG(rw, dmg string) error {
	if exec.Command("diskutil", "image", "create", "from", "-h").Run() == nil {
		return command("diskutil", "image", "create", "from", "--format", "ULMO", rw, dmg)
	}
	return command("hdiutil", "convert", rw, "-format", "ULMO", "-ov", "-o", dmg)
}

// dmgFilesystems are the filesystems createDMG tries, in order. Tests
// leave out HFS+ to build an image on APFS.
var dmgFilesystems = []string{"HFS+", "APFS"}

// createDMG creates a writable image of src, on HFS+, or on APFS when
// HFS+ fails for another reason than a busy resource: on macOS 26.7.1,
// "hdiutil create -srcfolder" fails on HFS+ with "no mountable file
// systems" or "Device not configured", and works on APFS (#1352). APFS
// needs macOS 10.13, and the ULMO image buildDMG converts it to 10.15
// already. An error says how each filesystem failed.
func createDMG(volume, src, out string) error {
	var errs []error
	for _, fs := range dmgFilesystems {
		err := hdiutilRetrying(hdiutilCreateArgs(fs, volume, src, out)...)
		if err == nil {
			return nil
		}
		errs = append(errs, fmt.Errorf("on %s: %w", fs, err))
		// Still busy after hdiutilRetrying's retries, which wrap the last
		// attempt's error: another filesystem would wait for the same.
		last := err
		if u := errors.Unwrap(err); u != nil {
			last = u
		}
		if hdiutilBusy(last) {
			break
		}
	}
	return errors.Join(errs...)
}

// hdiutilCreateArgs creates a writable image of src on the filesystem fs,
// HFS+ or APFS, as large as its contents need. hdiutil runs without
// -quiet, which would leave out of the error why it failed.
func hdiutilCreateArgs(fs, volume, src, out string) []string {
	args := []string{"create", "-ov", "-volname", volume, "-srcfolder", src, "-fs", fs}
	if fs == "HFS+" {
		args = append(args, "-fsargs", "-c c=64,a=16,e=16")
	}
	return append(args, "-format", "UDRW", out)
}

// hdiutilAttach attaches a disk image and returns the device of its whole
// disk, as /dev/disk4, which hdiutil prints first. Detaching that device,
// as create-dmg does, works even after an earlier attempt unmounted the
// volume but could not eject the disk, when its mount point is gone.
func hdiutilAttach(args ...string) (string, error) {
	cmd := exec.Command("hdiutil", append([]string{"attach"}, args...)...)
	var errOut strings.Builder
	cmd.Stderr = &errOut
	out, err := cmd.Output()
	if err != nil {
		// A disk it attached with no volume mounted is detached, so that
		// none is left behind and a retry starts as the first did.
		if disk, derr := attachedDisk(string(out)); derr == nil {
			_ = exec.Command("hdiutil", "detach", "-force", disk).Run()
		}
		return "", fmt.Errorf("hdiutil attach %s: %v\n%s", strings.Join(args, " "), err, strings.TrimSpace(errOut.String()))
	}
	disk, err := attachedDisk(string(out))
	if err != nil {
		return "", fmt.Errorf("hdiutil attach %s: %v\n%s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return disk, nil
}

// hdiutilAttachRetrying attaches a disk image as hdiutilAttach does, again
// while it fails as hdiutilRetrying retries, or with "no mountable file
// systems", which hdiutil now and then says of the image it has just
// created on GitHub's macOS runners, and attaches on a second try.
func hdiutilAttachRetrying(args ...string) (string, error) {
	return attachRetryingWith(hdiutilAttach, time.Sleep, args...)
}

func attachRetryingWith(attach func(...string) (string, error), sleep func(time.Duration), args ...string) (string, error) {
	var first, err error
	for i := range 5 {
		var disk string
		if disk, err = attach(args...); err == nil {
			return disk, nil
		}
		if first == nil {
			first = err
		}
		if !hdiutilBusy(err) && !strings.Contains(err.Error(), "no mountable file systems") {
			break
		}
		if i < 4 {
			sleep(time.Duration(2<<i) * time.Second)
		}
	}
	if err != first {
		return "", fmt.Errorf("%w\nfirst attempt: %v", err, first)
	}
	return "", err
}

// attachedDisk returns the first device that "hdiutil attach" prints.
func attachedDisk(out string) (string, error) {
	for line := range strings.SplitSeq(out, "\n") {
		if f := strings.Fields(line); len(f) > 0 && strings.HasPrefix(f[0], "/dev/disk") {
			return f[0], nil
		}
	}
	return "", errors.New("no device attached")
}

// hdiutilRetrying runs hdiutil, again while it fails with "Resource busy",
// which hdiutil reports when a service such as Spotlight or an antivirus
// holds an image, a file it reads or a volume it detaches: it waits 2, 4, 8
// then 16 seconds before trying again, as create-dmg does. An error after
// retries also says how the first attempt failed.
func hdiutilRetrying(args ...string) error {
	var first, err error
	for i := range 5 {
		if err = command("hdiutil", args...); err == nil {
			return nil
		}
		if first == nil {
			first = err
		}
		if !hdiutilBusy(err) {
			break
		}
		if i < 4 {
			time.Sleep(time.Duration(2<<i) * time.Second)
		}
	}
	if err != first {
		return fmt.Errorf("%w\nfirst attempt: %v", err, first)
	}
	return err
}

// hdiutilBusy reports whether hdiutil failed because a resource was busy.
func hdiutilBusy(err error) bool {
	return strings.Contains(err.Error(), "Resource busy")
}

// Require the domain and code in the same error record, with a complete code.
// Matches transient NSURLErrorDomain network/DNS failures from Apple's CloudKit
// ticket endpoint: -1001 (timed out), -1003 (cannot find host), -1004 (cannot
// connect to host), -1005 (network connection lost), -1006 (DNS lookup failed),
// and -1009 (not connected to internet).
var stapleTransientError = regexp.MustCompile(`\bError Domain=NSURLErrorDomain[ \t]+Code=-100[134569](?:[^0-9A-Za-z_.+-]|$)`)

// stapleRetrying retries transient network and DNS errors while retrieving Apple's ticket.
func stapleRetrying(path string) error {
	return stapleRetryingWith(path, command, time.Sleep)
}

func stapleRetryingWith(path string, run func(string, ...string) error, sleep func(time.Duration)) error {
	var err error
	for i := range 5 {
		err = run("xcrun", "stapler", "staple", path)
		if err == nil {
			return nil
		}
		if i == 4 || !stapleTransientError.MatchString(err.Error()) {
			return err
		}
		sleep(time.Duration(2<<i) * time.Second)
	}
	return err
}

// setFinderFlags sets the Finder flags of a file or folder, which are
// stored at offset 8 of its com.apple.FinderInfo attribute.
func setFinderFlags(path string, flags uint16) error {
	var info [32]byte
	info[8], info[9] = byte(flags>>8), byte(flags)
	return command("/usr/bin/xattr", "-wx", "com.apple.FinderInfo", hex.EncodeToString(info[:]), path)
}

// notarize submits a disk image to Apple's notary service, waits for the
// verdict and staples the ticket to the image.
func notarize(n *Notarize, dmg string) error {
	if err := submitNotary(n, dmg, filepath.Base(dmg)); err != nil {
		return err
	}
	return stapleRetrying(dmg)
}

// notarizeApp notarizes an app bundle and staples the ticket to it. The
// notary service takes no bundles, so a zip of it is submitted, made with
// ditto, which keeps the bundle's signature and extended attributes.
func notarizeApp(n *Notarize, app string) error {
	work, err := os.MkdirTemp("", "mygo-notarize-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	zip := filepath.Join(work, strings.TrimSuffix(filepath.Base(app), ".app")+".zip")
	if err := command("ditto", "-c", "-k", "--keepParent", app, zip); err != nil {
		return err
	}
	if err := submitNotary(n, zip, filepath.Base(app)); err != nil {
		return err
	}
	return stapleRetrying(app)
}

// submitNotary submits file to Apple's notary service, as what it names,
// and waits for the verdict.
func submitNotary(n *Notarize, file, what string) (err error) {
	t := con.start("Notarizing " + what)
	t.set("usually takes a few minutes")
	defer func() { t.end(err, "Notarized "+what) }()
	args := []string{"notarytool", "submit", file, "--keychain-profile", n.KeychainProfile, "--wait", "--output-format", "json"}
	if n.Keychain != "" {
		args = append(args, "--keychain", n.Keychain)
	}
	cmd := exec.Command("xcrun", args...)
	errOut := con.output("notarytool", os.Stderr)
	cmd.Stderr = errOut
	out, err := cmd.Output()
	errOut.flush()
	var result struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if i := strings.LastIndexByte(string(out), '{'); i >= 0 {
		_ = json.Unmarshal(out[i:], &result)
	}
	if err != nil || result.Status != "Accepted" {
		msg := fmt.Sprintf("notarization failed (%s", strings.TrimSpace(result.Status+" "+result.Message))
		if err != nil {
			msg += fmt.Sprintf(": %v", err)
		}
		msg += ")"
		if result.ID != "" {
			msg += fmt.Sprintf("; see xcrun notarytool log %s --keychain-profile %q", result.ID, n.KeychainProfile)
		}
		return fmt.Errorf("%s\n%s", msg, strings.TrimSpace(string(out)))
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// prepareDMGBackground prepares srcPath for embedding at the root of the DMG
// volume. For TIFF inputs it keeps the file as ".background.tiff". For PNG
// inputs, if a sibling "<stem>@2x.png" exists or if srcPath itself is already
// a 2x Retina image (at least twice the 660×400 DMG window), it combines 1x
// and 2x PNGs into a multi-resolution ".background.tiff" via macOS's built-in
// tiffutil so Finder renders crisply on both Retina and 1x displays.
func prepareDMGBackground(srcPath, workDir string) (bgName, stagedPath string, err error) {
	if !fileExists(srcPath) {
		return "", "", fmt.Errorf("%s not found", srcPath)
	}
	ext := strings.ToLower(filepath.Ext(srcPath))
	switch ext {
	case ".tiff", ".tif":
		return ".background.tiff", srcPath, nil
	case ".png":
		stem := strings.TrimSuffix(srcPath, filepath.Ext(srcPath))
		hiDPI := stem + "@2x" + filepath.Ext(srcPath)
		if fileExists(hiDPI) {
			out := filepath.Join(workDir, "background.tiff")
			if err := command("/usr/bin/tiffutil", "-cathidpicheck", srcPath, hiDPI, "-out", out); err != nil {
				return "", "", err
			}
			return ".background.tiff", out, nil
		}
		f, err := os.Open(srcPath)
		if err != nil {
			return "", "", err
		}
		cfg, cfgErr := png.DecodeConfig(f)
		_ = f.Close()
		if cfgErr == nil && cfg.Width >= dmgWindowWidth*2 && cfg.Height >= dmgWindowHeight*2 {
			half := filepath.Join(workDir, "background-1x.png")
			if err := writeHalfScalePNG(srcPath, half); err != nil {
				return "", "", err
			}
			out := filepath.Join(workDir, "background.tiff")
			if err := command("/usr/bin/tiffutil", "-cathidpicheck", half, srcPath, "-out", out); err != nil {
				return "", "", err
			}
			return ".background.tiff", out, nil
		}
		return ".background.png", srcPath, nil
	default:
		return ".background" + ext, srcPath, nil
	}
}

// writeHalfScalePNG writes a 2×2 box-averaged half-resolution copy of srcPath
// to dstPath so a single @2x Retina DMG PNG can be packaged with tiffutil.
func writeHalfScalePNG(srcPath, dstPath string) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return err
	}
	b := img.Bounds()
	w, h := b.Dx()/2, b.Dy()/2
	if w <= 0 || h <= 0 {
		return fmt.Errorf("image %s too small to halve (%dx%d)", srcPath, b.Dx(), b.Dy())
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		sy := b.Min.Y + y*2
		for x := range w {
			sx := b.Min.X + x*2
			var r, g, bl, a uint32
			for dy := range 2 {
				for dx := range 2 {
					c := color.NRGBAModel.Convert(img.At(sx+dx, sy+dy)).(color.NRGBA)
					r += uint32(c.R)
					g += uint32(c.G)
					bl += uint32(c.B)
					a += uint32(c.A)
				}
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8((r + 2) / 4),
				G: uint8((g + 2) / 4),
				B: uint8((bl + 2) / 4),
				A: uint8((a + 2) / 4),
			})
		}
	}
	out, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	if err := png.Encode(out, dst); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
