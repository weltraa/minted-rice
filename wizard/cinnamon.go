//
//  cinnamon.go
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
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const jinnUUID = "jinn@weltraa"

func SetWindowEffect(env *Environment) error {
	if err := linkExtension(env, jinnUUID); err != nil {
		return err
	}
	return enableExtension(jinnUUID)
}

func linkExtension(env *Environment, uuid string) error {
	src := filepath.Join(env.RepoDir, "cinnamon", "extensions", uuid)
	dst := filepath.Join(env.DataDir, "cinnamon", "extensions", uuid)
	return symlink(src, dst)
}

func enableExtension(uuid string) error {
	list, err := gsettings("get", "org.cinnamon", "enabled-extensions")
	if err != nil {
		return err
	}

	uuids := parseStrv(list)
	if slices.Contains(uuids, uuid) {
		return claimResource(
			"dconf",
			"/org/cinnamon/enabled-extensions",
		)
	}

	_, err = gsettings(
		"set", "org.cinnamon", "enabled-extensions",
		formatStrv(append(uuids, uuid)),
	)
	return err
}

func parseStrv(s string) []string {
	var items []string

	s = strings.TrimPrefix(s, "@as ")
	s = strings.Trim(s, "[]")

	for _, item := range strings.Split(s, ",") {
		item = strings.Trim(strings.TrimSpace(item), "'")
		if item != "" {
			items = append(items, item)
		}
	}

	return items
}

func formatStrv(items []string) string {
	if len(items) == 0 {
		return "@as []" // [''] would be a list with one empty string
	}
	return "['" + strings.Join(items, "', '") + "']"
}

func gsettings(args ...string) (string, error) {
	cmd := exec.Command("gsettings", args...)
	if args[0] == "set" {
		if err := captureDconf(
			settingPath(args[1], args[2]),
		); err != nil {
			return "", err
		}
	}
	logCmd(cmd.Args)

	output, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			err = fmt.Errorf(
				"%w: %s",
				err,
				bytes.TrimSpace(exitErr.Stderr),
			)
		}
		return "", fmt.Errorf(
			"gsettings %s: %w",
			strings.Join(args, " "),
			err,
		)
	}
	return string(bytes.TrimSpace(output)), nil
}

// Pass the value as GVariant text, including quotes for strings.
func setSetting(schema, key, value string) error {
	current, err := gsettings("get", schema, key)
	if err != nil {
		return err
	}
	if current == value {
		return claimResource("dconf", settingPath(schema, key))
	}
	_, err = gsettings("set", schema, key, value)
	return err
}

func settingPath(schema, key string) string {
	// This Cinnamon schema predates its current default-applications name.
	path := strings.ReplaceAll(schema, ".", "/")
	path = strings.Replace(
		path,
		"cinnamon/desktop/default-applications/",
		"cinnamon/desktop/applications/",
		1,
	)
	return "/" + path + "/" + key
}

// quote writes s as a GVariant string, the way gsettings prints it.
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `\'`) + "'"
}
