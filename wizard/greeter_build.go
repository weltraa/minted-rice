// Minted Rice Wizard · MIT License.
package wizard

import (
	"fmt"
	"os/exec"
	"path/filepath"
)

const (
	slickPackageVersion = "2.2.6+zena"
	slickUpstream       = "2.2.6"
	slickSourceURL      = "https://codeload.github.com/linuxmint/" +
		"slick-greeter/tar.gz/refs/tags/" + slickUpstream
	slickSourceSHA256 = "f967bde54b174180330e3ddc92537731" +
		"7ae14fe1b53cadf9b4cf11fdcb953379"
)

func checkSlickGreeterVersion() error {
	const format = "${db:Status-Eflag} ${db:Status-Status}\t${Version}"
	state, err := query("dpkg-query", "-W", "-f="+format,
		"slick-greeter")
	if err != nil {
		return fmt.Errorf("check installed Slick Greeter: %w", err)
	}
	if state != "ok installed\t"+slickPackageVersion {
		return fmt.Errorf("this layout requires Slick Greeter %s; found %s",
			slickPackageVersion, state)
	}
	return nil
}

// Build only the executable. Mint's package supplies the helpers, schemas,
// translations and artwork under /usr for this exact version.
func buildSlickGreeter(wiz *Wizard, dir string) (string, error) {
	if err := checkSlickGreeterVersion(); err != nil {
		return "", err
	}
	archive := filepath.Join(dir, "slick-greeter.tar.gz")
	if err := downloadVendorFile(slickSourceURL, archive); err != nil {
		return "", err
	}
	if err := verifyFileSHA256(archive, slickSourceSHA256); err != nil {
		return "", err
	}
	if err := run(exec.Command("tar", "--no-same-owner", "-xzf", archive,
		"-C", dir)); err != nil {
		return "", err
	}
	if err := ensureSlickBuildTools(wiz); err != nil {
		return "", err
	}
	source := filepath.Join(dir, "slick-greeter-"+slickUpstream)
	layout := filepath.Join(wiz.Env.RepoDir, "greeter", "slick-greeter")
	patch := filepath.Join(layout, "integration.patch")
	if err := run(exec.Command("patch", "--batch", "--forward", "--fuzz=0",
		"-d", source, "-p1", "-i", patch)); err != nil {
		return "", err
	}
	const module = "snow_moon_layout.vala"
	if err := run(exec.Command("cp", "--", filepath.Join(layout, module),
		filepath.Join(source, "src", module))); err != nil {
		return "", err
	}
	build := filepath.Join(dir, "build")
	if err := run(exec.Command("meson", "setup", "--prefix=/usr",
		"--buildtype=release", "-Db_pie=true", "--wrap-mode=nodownload",
		build, source)); err != nil {
		return "", err
	}
	if err := run(exec.Command("ninja", "-C", build,
		"src/slick-greeter")); err != nil {
		return "", err
	}
	// Meson removes build-time library search paths when staging the binary.
	stage := filepath.Join(dir, "stage")
	if err := run(exec.Command("meson", "install", "-C", build,
		"--destdir", stage, "--no-rebuild", "--tags", "runtime")); err != nil {
		return "", err
	}
	return filepath.Join(stage, "usr", "sbin", "slick-greeter"), nil
}

func ensureSlickBuildTools(wiz *Wizard) error {
	var missing []string
	for _, pkg := range []string{
		"gcc", "libc6-dev", "pkg-config", "patch", "meson", "ninja-build",
		"libgtk-3-dev", "liblightdm-gobject-1-dev",
		"libcanberra-dev", "libpixman-1-dev", "libxext-dev",
	} {
		if !installed(pkg) {
			missing = append(missing, pkg)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if err := wiz.askSudo(); err != nil {
		return err
	}
	args := []string{"install", "--no-remove", "--no-install-recommends"}
	return aptGet(append(args, missing...)...)
}
