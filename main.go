//
//  main.go
//  Minted Rice Wizard
//
//  Copyright © 2026 weltraa. All rights reserved.
//  Licensed under the MIT License. See LICENSE.
//

package main

import (
	"os"
	"path/filepath"

	"minted-rice/wizard"
)

func main() {
	var err error
	if filepath.Base(os.Args[0]) == "minted-rice-monitor" {
		err = wizard.RunTMOG()
	} else {
		err = wizard.RunCLI(os.Args[1:])
	}
	if err != nil {
		wizard.PrintlnErr(err)
		os.Exit(1)
	}
}
