<div align="center">
  <img src="./throbber-0007.png" width="192" height="192"
       alt="A white outline cube with one layer halfway through a turn">
  <h3>Minted Cube</h3>
  <p>A monochrome Plymouth boot splash for Linux Mint.</p>
</div>

## About

A 3×3 cube turns one layer at a time against a charcoal background. The
48 frames cover three quarter turns, one around each axis. Plymouth's
native `two-step` plugin plays the PNGs and handles passphrase prompts
and update progress. The [theme descriptor](./minted-cube.plymouth) sets
the background color, alignment and messages. The
[Go renderer](../../wizard/plymouth_cube.go) draws the cube frames.

## Install

From the repository root, run the wizard as your desktop user:

```sh
go run . apply plymouth --boot-cache
```

The wizard requests sudo, copies the theme into
`/usr/share/plymouth/themes/minted-cube/` and rebuilds the initramfs so the
animation is available before your home directory is mounted. The splash
appears on the next graphical boot.

To restore the previous theme and rebuild the initramfs:

```sh
go run . undo plymouth
```

## License

The original Minted Cube artwork and renderer are covered by the repository's
[MIT License](../../LICENSE).

Six images come from the `mint-logo` theme shipped in Linux Mint's
`ubuntu-system-adjustments` package: `bullet.png`, `capslock.png`,
`entry.png`, `keyboard.png`, `keymap-render.png` and `lock.png`. These retain
their [GPL-2.0-or-later license notice](./LICENSE-ubuntu-system-adjustments.txt).
