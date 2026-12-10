# Inter

Inter is a proportional sans-serif typeface designed by Rasmus Andersson.
Minted Rice bundles the upright and italic variable TrueType fonts from
Google Fonts. Both provide weights from 100 to 900 and optical sizes from
14 to 32. [Google Fonts specimen](https://fonts.google.com/specimen/Inter)

These files are version 4.001, distributed in the
[Google Fonts source tree](https://github.com/google/fonts/tree/dbfdcd6cf817c18d0ea706577a40d9c490f2d821/ofl/inter).

Copyright 2020 The Inter Project Authors. The fonts are distributed under the
[SIL Open Font License 1.1](OFL.txt).

## Desktop setup

From the repository root, run `go run . apply font` in your Cinnamon session.
The wizard links both fonts and a Fontconfig rule into your user directories.
It changes the family for interface text, documents, window titles, Nemo
desktop labels and the lock screen while preserving their sizes and styles.
Apps requesting the generic sans-serif family also get Inter. Terminals and
code editors keep their monospace setting.

Run `fc-match sans-serif` to check the active default. Reopen applications
that still show the previous font. Use `go run . undo font` to restore the
settings recorded by the wizard. The [Slick Greeter component](../../dotfiles/lightdm/)
installs the font separately for the login screen.
