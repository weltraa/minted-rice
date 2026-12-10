# Midnight Portal

Midnight Portal gives Firefox dark, beveled toolbars inspired by early Japanese
web directories. The built-in home and new tab pages pair Kitty's smoked blue
glass tint with Mozilla Corporation's 2004 Firefox logo. See the
[AeroAqua icon credits](../icons/AeroAqua/README.md) for its source and license.

## Setup

Quit Firefox before running the wizard from the repository root. For a fresh
profile setup, run `go run . apply firefox`. To update an installation already
managed by the wizard, run:

```sh
go run . undo firefox && go run . apply firefox
```

The wizard links `user.js` into the profile and both stylesheets into its
`chrome/` directory. On apply, it generates `userContent.css` from
`userContent.css.in` and the SVG in AeroAqua. Firefox Home loads the embedded
logo from that stylesheet. Edit the template or original icon and repeat the
update command to regenerate it.
Firefox reads the configuration on startup. To restore the previous
configuration, quit Firefox and run `go run . undo firefox`.

## Glass effect

`userContent.css` sets the background color on `about:home` and `about:newtab`.
`userChrome.css` styles the browser controls and makes the selected start page
translucent, including its logo and search box. In split view, both panes keep
their native opacity. Firefox handles the transparency with the desktop
compositor using the GTK window preferences in `user.js`.
