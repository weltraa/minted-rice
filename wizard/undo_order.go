// Minted Rice · MIT License.
package wizard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// An independent rollback order protects backups if the journal is truncated.
func orderPath(c *change) string {
	if c.RootFiles {
		return filepath.Join(rootArtifactDir(), "remaining")
	}
	return filepath.Join(active.dir, c.ID, "remaining")
}
func actionIDs(actions []undoAction) []string {
	ids := make([]string, len(actions))
	for i, a := range actions {
		// After is set at commit. Exclude it so action IDs stay stable.
		a.After = ""
		b, _ := json.Marshal(a)
		h := sha256.Sum256(b)
		ids[i] = hex.EncodeToString(h[:])
	}
	return ids
}
func saveOrder(c *change, actions []undoAction) error {
	path := orderPath(c)
	dir := filepath.Dir(path)
	if err := checkedCmd(commandFor(
		c.RootFiles, "install", "-d", "-m", "0700", "--", dir,
	)); err != nil {
		return err
	}
	data := strings.Join(actionIDs(actions), "\n")
	stage := path + ".new"
	cmd := commandFor(c.RootFiles, "tee", "--", stage)
	cmd.Stdin = strings.NewReader(data)
	cmd.Stdout = nil
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("write rollback order: %w", err)
	}
	if err := checkedCmd(
		commandFor(c.RootFiles, "sync", "-d", stage),
	); err != nil {
		return err
	}
	if err := checkedCmd(
		commandFor(c.RootFiles, "mv", "-fT", "--", stage, path),
	); err != nil {
		return err
	}
	return checkedCmd(commandFor(c.RootFiles, "sync", "--", dir))
}
func verifyOrder(c *change) error {
	path := orderPath(c)
	var data []byte
	var err error
	if c.RootFiles {
		if err := active.wiz.askSudo(); err != nil {
			return err
		}
		data, err = sudo("cat", "--", path).Output()
		if err != nil {
			var ex *exec.ExitError
			if !errors.As(err, &ex) {
				return err
			}
			if exists, check := pathExists(
				path, true,
			); check != nil || exists {
				return fmt.Errorf(
					"cannot read privileged rollback order for %s",
					c.Component,
				)
			}
			err = os.ErrNotExist
		}
	} else {
		data, err = os.ReadFile(path)
	}
	if errors.Is(err, os.ErrNotExist) && c.Phase == "applying" {
		return saveOrder(c, c.Actions)
	}
	if err != nil {
		return fmt.Errorf(
			"missing rollback order for %s: %w",
			c.Component,
			err,
		)
	}
	expected := strings.Fields(string(data))
	ids := actionIDs(c.Actions)
	if slices.Equal(expected, ids) {
		return nil
	}
	// Apply writes the journal, then the order, then makes the change.
	// Undo restores the resource, then shortens the order and the journal.
	// At either boundary the extra journal entry needs no rollback.
	if (c.Phase == "undoing" || c.Phase == "applying") && len(ids) > 0 &&
		slices.Equal(expected, ids[:len(ids)-1]) {
		c.Actions = c.Actions[:len(ids)-1]
		return active.save()
	}
	return fmt.Errorf(
		"rollback order for %s does not match its journal; backups have been retained",
		c.Component,
	)
}
