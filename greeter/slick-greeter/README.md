# Snow Moon Slick Greeter

Minted Rice customizes the login screen of Linux Mint's Slick Greeter 2.2.6.

## Layout

Edit [snow_moon_layout.vala](./snow_moon_layout.vala) to change the clock,
account layout or default avatar. The [integration patch](./integration.patch)
connects the module to Slick's existing widgets and Meson build.

The [LightDM setup guide](../../dotfiles/lightdm/README.md) covers styling,
installation and rollback.

## Upstream

The wizard builds against the [2.2.6 release](https://github.com/linuxmint/slick-greeter/tree/2.2.6)
in a temporary directory. Mint's installed package supplies the GTK settings
schema, translations, artwork and helpers. Upstream authors include Canonical
Ltd and Clement Lefebvre. Minted Rice modified the layout on December 10, 2026.
The layout and patch are distributed under the [GNU GPL version 3](./COPYING).
