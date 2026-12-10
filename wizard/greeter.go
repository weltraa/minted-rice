//
//  greeter.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	loginWallpaper    = "snow_moon_morgana.jpg"
	greeterConf       = "/etc/lightdm/slick-greeter.conf"
	greeterBackground = "/usr/share/backgrounds/minted-rice/login.jpg"
)

func SetLoginScreen(wiz *Wizard) error {
	dir := filepath.Join(wiz.Env.RepoDir, "dotfiles", "lightdm")
	art := loginWallpaperPath(wiz.Env.RepoDir)
	imageData, err := prepareLoginWallpaper(wiz.Env.RepoDir)
	if err != nil {
		return err
	}
	template, err := os.ReadFile(filepath.Join(dir, "slick-greeter.conf"))
	if err != nil {
		return err
	}
	conf, err := readFile(greeterConf)
	if err != nil {
		return err
	}
	settings := strings.Split(strings.TrimSpace(string(template)), "\n")
	if len(settings) < 2 || settings[0] != "[Greeter]" {
		return fmt.Errorf(
			"expected [Greeter] in %s",
			filepath.Join(dir, "slick-greeter.conf"),
		)
	}
	updated := withGreeterSettings(conf, settings[1:])
	build, cleanup, err := installerTempDir()
	if err != nil {
		return err
	}
	defer cleanup()
	binary, err := buildSlickGreeter(wiz, build)
	if err != nil {
		return err
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}

	// A readable home on the root mount can supply the data directly. A
	// separate mount (including a login-mounted encrypted home) cannot.
	mount, err := query("findmnt", "-n", "-o", "TARGET", "--target", art)
	if err != nil {
		return err
	}
	attrs, attrErr := query("lsattr", "-d", "--", art)
	flags, _, _ := strings.Cut(attrs, " ")
	if strings.TrimSpace(mount) == "/" && attrErr == nil &&
		!strings.Contains(flags, "E") &&
		exec.Command(
			"sudo", "-n", "-u", "lightdm", "test", "-r", art,
		).Run() == nil {
		if err := linkSystemAsset(art, greeterBackground); err != nil {
			return err
		}
	} else {
		if err := installDesktopAsset(
			greeterBackground, imageData,
		); err != nil {
			return err
		}
	}
	css, err := os.ReadFile(filepath.Join(dir, "gtk-3.0", "gtk.css"))
	if err != nil {
		return err
	}
	const gtk = "/usr/share/themes/Minted-Snow-Moon/gtk-3.0/gtk.css"
	if err := installDesktopAsset(gtk, css); err != nil {
		return err
	}
	const cacheDir = "/usr/local/share/minted-rice/lightdm"
	fontDir := filepath.Join(wiz.Env.RepoDir, "font", "Inter")
	for _, name := range []string{interRegularFile, "OFL.txt"} {
		data, err := os.ReadFile(filepath.Join(fontDir, name))
		if err != nil {
			return err
		}
		if err := installDesktopAsset(
			filepath.Join(cacheDir, "fonts", name), data,
		); err != nil {
			return err
		}
	}
	fontConfig, err := os.ReadFile(filepath.Join(dir, "fonts.conf"))
	if err != nil {
		return err
	}
	if err := installDesktopAsset(cacheDir+"/fonts.conf", fontConfig); err != nil {
		return err
	}
	// Root owns the copy so editing a home directory cannot change the
	// commands or theme paths the greeter uses before login.
	cache := cacheDir + "/slick-greeter.conf"
	if err := installDesktopAsset(cache, []byte(updated)); err != nil {
		return err
	}
	if err := linkSystemAsset(cache, greeterConf); err != nil {
		return err
	}
	return installGreeterSession(dir, binary)
}

func loginWallpaperPath(repo string) string {
	return filepath.Join(repo, "dotfiles", "lightdm", "rendered", "login.jpg")
}

func prepareLoginWallpaper(repo string) ([]byte, error) {
	source, err := os.Open(filepath.Join(repo, "wallpapers", loginWallpaper))
	if err != nil {
		return nil, err
	}
	defer source.Close()
	data, err := renderGreeterWallpaper(source)
	if err != nil {
		return nil, err
	}
	return data, writeRenderedAsset(repo, loginWallpaperPath(repo), data)
}

func writeRenderedAsset(repo, path string, data []byte) error {
	resolved, err := resolveParent(path, false)
	if err != nil {
		return err
	}
	if !within(repo, resolved) {
		return fmt.Errorf(
			"generated asset must remain inside %s: %s",
			repo, path,
		)
	}
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf(
			"expected a regular generated asset at %s",
			path,
		)
	}

	current, err := os.ReadFile(path)
	if err == nil && bytes.Equal(current, data) {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".render-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(0644); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func renderGreeterWallpaper(source io.Reader) ([]byte, error) {
	photo, err := jpeg.Decode(source)
	if err != nil {
		return nil, err
	}
	w, h := photo.Bounds().Dx(), photo.Bounds().Dy()
	frame := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(frame, frame.Bounds(), photo, photo.Bounds().Min, draw.Src)
	rotated := image.NewRGBA(image.Rect(0, 0, h, w))
	radius := max(1, min(w, h)/120)
	for range 2 {
		blurRows(frame, rotated, radius)
		blurRows(rotated, frame, radius)
	}
	// A cool, translucent shade keeps white login text legible over snow.
	tint := image.NewUniform(color.NRGBA{R: 12, G: 24, B: 42, A: 50})
	draw.Draw(frame, frame.Bounds(), tint, image.Point{}, draw.Over)
	var encoded bytes.Buffer
	err = jpeg.Encode(&encoded, frame, &jpeg.Options{Quality: 90})
	return encoded.Bytes(), err
}

// Transposing the output lets the next pass use the same filter vertically.
func blurRows(src, dst *image.RGBA, radius int) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	diameter := 2*radius + 1
	for y := range h {
		row := src.Pix[y*src.Stride:]
		var sum [3]int
		for offset := -radius; offset <= radius; offset++ {
			i := 4 * max(0, min(w-1, offset))
			for c := range sum {
				sum[c] += int(row[i+c])
			}
		}
		for x := range w {
			i := x*dst.Stride + y*4
			leave := 4 * max(0, x-radius)
			enter := 4 * min(w-1, x+radius+1)
			for c := range sum {
				dst.Pix[i+c] = byte(
					(sum[c] + radius) / diameter,
				)
				sum[c] += int(row[enter+c]) - int(row[leave+c])
			}
			dst.Pix[i+3] = 255
		}
	}
}

// Other LightDM groups can use the same keys with different values.
func withGreeterSettings(conf string, greeterSettings []string) string {
	desired := map[string]string{}
	for _, setting := range greeterSettings {
		key, _, _ := strings.Cut(setting, "=")
		desired[key] = setting
	}
	var out []string
	seen := map[string]bool{}
	appendMissing := func() {
		for _, setting := range greeterSettings {
			key, _, _ := strings.Cut(setting, "=")
			if !seen[key] {
				out = append(out, setting)
				seen[key] = true
			}
		}
	}
	inGroup, found := false, false
	for line := range strings.Lines(conf) {
		line = strings.TrimSuffix(line, "\n")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") &&
			strings.HasSuffix(trimmed, "]") {
			if inGroup {
				appendMissing()
			}
			inGroup = trimmed == "[Greeter]"
			found = found || inGroup
		}
		if inGroup {
			key, _, _ := strings.Cut(trimmed, "=")
			key = strings.TrimSpace(key)
			if setting, ok := desired[key]; ok {
				if seen[key] {
					continue
				}
				seen[key] = true
				line = setting
			}
		}
		out = append(out, line)
	}
	if !found {
		out = append(out, "[Greeter]")
	}
	appendMissing()
	return strings.Join(out, "\n") + "\n"
}
