// Minted Rice · MIT License.
package wizard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Environment struct {
	HomeDir string
	RepoDir string
	DataDir string
}

func resolveEnvironment(repo string) (Environment, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Environment{}, err
	}
	if !filepath.IsAbs(home) {
		return Environment{}, errors.New(
			"HOME must be an absolute path",
		)
	}
	var candidates []string
	if repo != "" {
		path, err := filepath.Abs(repo)
		if err != nil {
			return Environment{}, err
		}
		candidates = []string{path}
	} else {
		cwd, err := os.Getwd()
		if err != nil {
			return Environment{}, err
		}
		if self, err := os.Executable(); err == nil {
			dir := filepath.Dir(self)
			if filepath.Base(dir) == "bin" {
				candidates = append(candidates, filepath.Dir(dir))
			}
			candidates = append(candidates, dir)
		}
		for dir := cwd; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			candidates = append(candidates, dir)
		}
		desktop, err := query("xdg-user-dir", "DESKTOP")
		desktop = strings.TrimSpace(desktop)
		if err != nil || !filepath.IsAbs(desktop) || desktop == home {
			desktop = filepath.Join(home, "Desktop")
		}
		candidates = append(candidates,
			filepath.Join(desktop, "Projects", "minted-rice"))
	}
	for _, dir := range candidates {
		mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err != nil || !stringsHasModule(string(mod)) {
			continue
		}
		dir, err = filepath.EvalSymlinks(dir)
		if err != nil {
			return Environment{}, err
		}
		env := Environment{HomeDir: home, RepoDir: dir}
		err = fetchDataDir(&env)
		return env, err
	}
	return Environment{}, fmt.Errorf(
		"cannot locate minted-rice; pass --repo PATH",
	)
}

func stringsHasModule(mod string) bool {
	for line := range strings.Lines(mod) {
		if strings.TrimSpace(line) == "module minted-rice" {
			return true
		}
	}
	return false
}

func fetchDataDir(env *Environment) error {
	env.DataDir = os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(env.DataDir) {
		env.DataDir = filepath.Join(env.HomeDir, ".local", "share")
	}
	return nil
}
