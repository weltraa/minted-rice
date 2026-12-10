// Minted Rice · MIT License.
package wizard

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type component struct {
	name, description string
	apply             func(*Wizard) error
}

func desktop(fn func(*Environment) error) func(*Wizard) error {
	return func(w *Wizard) error { return fn(&w.Env) }
}

var components = []component{
	{"nano", "GNU nano, editor defaults and file associations", SetUpNano},
	{"nemo", "Nemo desktop icon grid and alignment", desktop(SetUpNemo)},
	{
		"debloat",
		"Remove the selected Mint applications and their settings",
		Debloat,
	},
	{"kitty", "Kitty terminal and Cinnamon glass effect", SetUpKitty},
	{
		"firefox",
		"Firefox chrome and portable preferences",
		desktop(SetUpFirefox),
	},
	{"fastfetch", "Fastfetch system information tool", SetUpFastfetch},
	{"tmux", "tmux from Mint's package repositories", SetUpTmux},
	{"valac", "Vala compiler from Mint's package repositories", SetUpValac},
	{
		"vscode",
		"Visual Studio Code under /opt with APT updates",
		SetUpVSCode,
	},
	{"spotify", "Spotify under /opt with APT updates", SetUpSpotify},
	{"tmog", "Free TMOG with offline process-only access", SetUpTMOG},
	{"theme", "AeroAqua desktop theme and icons", desktop(SetTheme)},
	{"font", "Inter desktop font and sans-serif defaults", desktop(SetFont)},
	{"cursor", "Cinnamon, GTK and X11 cursor theme", desktop(SetCursor)},
	{"wallpaper", "Cinnamon desktop wallpaper", desktop(SetWallpaper)},
	{"greeter", "Slick Greeter login screen", SetLoginScreen},
	{
		"plymouth",
		"White-outline Rubik’s cube boot animation",
		SetUpPlymouth,
	},
	{"effects", "Cinnamon window effects", desktop(SetWindowEffect)},
}

const usage = `Minted Rice
Usage: minted-rice COMMAND [OPTIONS] [COMPONENT ...]

  list                          List available components
  status                        Show applied and interrupted components
  apply NAME ... | all          Apply components and record their previous state
  undo NAME ... | all | last    Restore the recorded state in reverse order
  help                          Show this guide

  --repo PATH                   Use this checkout as the asset source
  --yes                         Accept the debloat plan during apply
  --boot-cache                  Allow pre-login/boot copies for greeter and plymouth
  --save-edits                  Save conflicting files/settings before undo
  --help, -h                    Show this guide

Examples:
  minted-rice apply firefox kitty
  minted-rice status
  minted-rice undo firefox
  minted-rice undo all
`

func RunCLI(args []string) error {
	var repo string
	var bootCache bool
	var words []string
	w := NewWizard()
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "-h" || arg == "--help":
			fmt.Fprint(out, usage)
			return nil
		case arg == "--boot-cache":
			bootCache = true
		case arg == "--save-edits":
			w.SaveEdits = true
		case arg == "--yes":
			w.AssumeYes = true
		case arg == "--repo":
			i++
			if i >= len(args) || args[i] == "" {
				return errors.New("--repo requires a path")
			}
			repo = args[i]
		case strings.HasPrefix(arg, "--repo="):
			repo = strings.TrimPrefix(arg, "--repo=")
			if repo == "" {
				return errors.New("--repo requires a path")
			}
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown option %q; see help", arg)
		default:
			words = append(words, arg)
		}
	}
	if len(words) == 0 || words[0] == "help" {
		fmt.Fprint(out, usage)
		return nil
	}
	cmd, names := words[0], words[1:]
	if bootCache && cmd != "apply" {
		return errors.New("--boot-cache applies only to apply")
	}
	if w.SaveEdits && cmd != "undo" {
		return errors.New("--save-edits applies only to undo")
	}
	if w.AssumeYes && cmd != "apply" {
		return errors.New("--yes applies only to apply")
	}
	if (cmd == "list" || cmd == "status") && len(names) > 0 {
		return fmt.Errorf("%s takes no component names", cmd)
	}
	if cmd == "list" {
		for _, c := range components {
			fmt.Fprintf(out, "%-12s %s\n", c.name, c.description)
		}
		return nil
	}
	if cmd != "apply" && cmd != "undo" && cmd != "status" {
		return fmt.Errorf("unknown command %q; see help", cmd)
	}
	selected := map[string]bool{}
	if cmd != "status" {
		if len(names) == 0 {
			return fmt.Errorf(
				"%s requires a component or all; see list",
				cmd,
			)
		}
		for _, name := range names {
			if name == "all" || cmd == "undo" && name == "last" {
				if len(names) != 1 {
					return fmt.Errorf(
						"%s must be used alone",
						name,
					)
				}
			} else if !slices.ContainsFunc(components,
				func(c component) bool {
					return c.name == name
				},
			) {
				return fmt.Errorf(
					"unknown component %q; see list", name,
				)
			}
			selected[name] = true
		}
	}
	env, err := resolveEnvironment(repo)
	if err != nil {
		return err
	}
	w.Env = env
	j, err := openJournal(w, cmd != "status")
	if err != nil {
		return err
	}
	defer j.close()
	if cmd == "status" {
		for _, c := range components {
			phase := "available"
			if x := j.find(c.name); x != nil {
				phase = x.Phase
				if len(x.Kept) != 0 {
					phase += " (kept: " + strings.Join(x.Kept, ", ") + ")"
				}
			}
			fmt.Fprintf(out, "%-12s %s\n", c.name, phase)
		}
		return nil
	}
	active = j
	defer func() { active = nil }()
	start := time.Now()
	w.StartSpinner()
	defer w.StopSpinner()
	if selected["all"] {
		for _, c := range components {
			selected[c.name] = true
		}
	}
	if cmd == "apply" {
		if !bootCache {
			for _, name := range []string{"greeter", "plymouth"} {
				if selected[name] && j.find(name) == nil {
					return fmt.Errorf(
						"%s needs system copies before your home is accessible; include --boot-cache to allow them",
						name,
					)
				}
			}
		}
		if selected["debloat"] {
			selected["nano"] = true
		}
		if selected["greeter"] && j.find("greeter") == nil {
			if err := checkSlickGreeterVersion(); err != nil {
				return err
			}
			selected["valac"] = true
		}
		err = j.apply(selected)
	} else {
		if selected["last"] && len(j.Changes) > 0 {
			selected[j.Changes[len(j.Changes)-1].Component] = true
		}
		err = j.undoSelected(selected)
	}
	w.StopSpinner()
	if err != nil {
		return err
	}
	if cmd == "apply" && selected["debloat"] {
		if c := j.find("debloat"); c != nil && len(c.Kept) != 0 {
			fmt.Fprintln(out, " -> Debloat kept:", strings.Join(c.Kept, ", "))
		}
	}
	fmt.Fprintln(out, "✔ Success")
	fmt.Fprintf(out, "✨ Done in %.2fs.\n", time.Since(start).Seconds())
	return nil
}

func (j *journal) apply(selected map[string]bool) error {
	for _, c := range j.Changes {
		if c.Phase != "applied" {
			return fmt.Errorf(
				"interrupted %s operation; run undo %s to recover",
				c.Phase,
				c.Component,
			)
		}
	}
	var batch []*change
	for _, c := range components {
		if !selected[c.name] {
			continue
		}
		if j.find(c.name) != nil {
			logCmd([]string{c.name, "already applied"})
			continue
		}
		LogStep("Apply " + c.name)
		if err := j.begin(c.name); err != nil {
			return err
		}
		batch = append(batch, j.current)
		err := c.apply(j.wiz)
		if err == nil {
			err = j.commit()
		}
		if err != nil {
			for i := len(batch) - 1; i >= 0; i-- {
				LogStep("Roll back " + batch[i].Component)
				if undoErr := j.undo(batch[i]); undoErr != nil {
					return fmt.Errorf(
						"apply %s: %w; rollback needs attention: %v (retry undo %s)",
						c.name,
						err,
						undoErr,
						batch[i].Component,
					)
				}
			}
			return fmt.Errorf(
				"apply %s: %w; rolled back this invocation",
				c.name,
				err,
			)
		}
	}
	return nil
}

func (j *journal) undoSelected(selected map[string]bool) error {
	// Unwind the latest change to a shared resource first.
	for i, c := range j.Changes {
		if !selected[c.Component] {
			continue
		}
		if c.Component == "nano" && j.find("debloat") != nil &&
			!selected["debloat"] {
			return errors.New(
				"include debloat when undoing its nano dependency",
			)
		}
		for _, later := range j.Changes[i+1:] {
			if selected[later.Component] {
				continue
			}
			for _, a := range c.Actions {
				for _, b := range later.Actions {
					if overlap(a, b) {
						return fmt.Errorf(
							"%s and %s share %s; include %s in this undo",
							c.Component,
							later.Component,
							a.Key,
							later.Component,
						)
					}
				}
			}
		}
	}
	changed := false
	for i := len(j.Changes) - 1; i >= 0; i-- {
		c := j.Changes[i]
		if !selected[c.Component] {
			continue
		}
		LogStep("Undo " + c.Component)
		if err := j.undo(c); err != nil {
			return fmt.Errorf("undo %s: %w", c.Component, err)
		}
		changed = true
	}
	if !changed {
		logCmd([]string{"nothing to undo"})
	}
	return nil
}
