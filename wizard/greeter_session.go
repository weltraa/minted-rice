// Minted Rice Wizard · MIT License.
package wizard

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func installGreeterSession(dir, binary string) error {
	const libexec = "/usr/local/libexec/minted-rice/"
	const sessions = "/usr/share/xgreeters/"
	const seats = "/etc/lightdm/lightdm.conf.d/"
	const name = "minted-slick-greeter"

	executable, err := os.ReadFile(binary)
	if err != nil {
		return err
	}
	launcher, err := os.ReadFile(filepath.Join(dir, "launch-slick.in"))
	if err != nil {
		return err
	}
	launcher = bytes.ReplaceAll(launcher,
		[]byte("@SLICK_PACKAGE_VERSION@"), []byte(slickPackageVersion))
	session, err := os.ReadFile(filepath.Join(dir, name+".desktop"))
	if err != nil {
		return err
	}
	if err := installDesktopFile(libexec+name, executable, 0755); err != nil {
		return err
	}
	if err := installDesktopFile(
		libexec+"launch-slick", launcher, 0755,
	); err != nil {
		return err
	}
	if err := installDesktopAsset(sessions+name+".desktop", session); err != nil {
		return err
	}
	// Activate last so undo restores the original session first.
	const selection = "[Seat:seat0]\ngreeter-session=" + name + "\n"
	if err := installDesktopAsset(seats+"99-minted-rice-greeter.conf",
		[]byte(selection)); err != nil {
		return err
	}
	config, err := sudo("/usr/sbin/lightdm", "--show-config").CombinedOutput()
	if err != nil {
		return fmt.Errorf("read effective LightDM configuration: %w", err)
	}
	if localGreeterSession(string(config)) != name {
		return fmt.Errorf("another LightDM setting overrides %s for seat0", name)
	}
	return nil
}

// LightDM merges Seat:* first, then matching seat groups in file order.
func localGreeterSession(config string) string {
	var group, fallback, selected string
	for line := range strings.Lines(config) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			group = strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
			continue
		}
		// --show-config prefixes each key with a source letter.
		fields := strings.Fields(line)
		if len(fields) != 2 || !strings.HasPrefix(group, "Seat:") {
			continue
		}
		value, ok := strings.CutPrefix(fields[1], "greeter-session=")
		if !ok {
			continue
		}
		if group == "Seat:*" {
			fallback = value
		} else if match, _ := filepath.Match(group[len("Seat:"):], "seat0"); match {
			selected = value
		}
	}
	if selected != "" {
		return selected
	}
	return fallback
}
