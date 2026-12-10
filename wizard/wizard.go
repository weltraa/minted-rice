//
//  wizard.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package wizard

import (
	"fmt"
	"os"
	"strings"
)

type Wizard struct {
	Env          Environment
	AssumeYes    bool
	SaveEdits    bool
	spinnerVerbs []string
	spinner      *Spinner
}

func NewWizard() *Wizard {
	return &Wizard{
		spinnerVerbs: []string{
			"Accomplishing", "Actioning",
			"Baking", "Brewing",
			"Computing",
			"Enchanting",
			"Hashing",
			"Marinating",
			"Orchestrating",
		},
		spinner: NewSpinner(),
	}
}

func (w *Wizard) StartSpinner() {
	w.spinner.Start(w.spinnerVerbs)
}

func (w *Wizard) StopSpinner() {
	w.spinner.Stop()
}

func LogStep(title string) {
	if interactiveOutput() {
		fmt.Fprintf(
			out,
			"\033[1;34m==>\033[0m \033[1m%s\033[0m\n",
			title,
		)
	} else {
		fmt.Fprintf(out, "==> %s\n", title)
	}
}

func PrintlnErr(err error) {
	fmt.Fprintln(os.Stderr, "✘ failed:", err)
}

func logCmd(cmdArgs []string) {
	fmt.Fprintf(out, " -> %s\n", strings.Join(cmdArgs, " "))
}
