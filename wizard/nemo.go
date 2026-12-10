// Minted Rice Wizard · MIT License.
package wizard

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func SetUpNemo(env *Environment) error {
	source := filepath.Join(env.RepoDir, "dotfiles", "nemo", "desktop-metadata")
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	group, settings, ok := strings.Cut(string(data), "\n")
	if !ok || group != "[desktop-monitor-0]" {
		return fmt.Errorf("expected [desktop-monitor-0] in %s", source)
	}

	dir := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(env.HomeDir, ".config")
	}
	path := filepath.Join(dir, "nemo", "desktop-metadata")
	current, err := readFile(path)
	if err != nil {
		return err
	}

	// Nemo rewrites this file with per-icon positions and timestamps.
	// Merge the repository settings into the selected monitor's group.
	start, end := -1, len(current)
	offset := 0
	for line := range strings.Lines(current) {
		header := strings.TrimSpace(line)
		if strings.HasPrefix(header, "[") && strings.HasSuffix(header, "]") {
			if start >= 0 {
				end = offset
				break
			}
			if header == group {
				start = offset
			}
		}
		offset += len(line)
	}

	if start < 0 {
		if current != "" && !strings.HasSuffix(current, "\n") {
			current += "\n"
		}
		start, end = len(current), len(current)
	}
	section := current[start:end]
	if section == "" {
		section = group + "\n"
	}
	for line := range strings.Lines(settings) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, _, ok := strings.Cut(line, "=")
		if !ok || key == "" {
			return fmt.Errorf("invalid Nemo setting %q in %s", line, source)
		}
		section = setLine(section, key+"=", line)
	}
	return writeFile(path, current[:start]+section+current[end:])
}
