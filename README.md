<a id='readme-top'></a>

<div align='center'>
  <h3>Minted Rice</h3>
</div>

## Install on a fresh Mint desktop

The bundled wizard targets Linux Mint 22.3 Cinnamon on x86-64. Run it
as your normal desktop user in a graphical session with internet access.
The custom greeter requires Mint's `slick-greeter` package version
`2.2.6+zena`. Check your installation with `dpkg-query -W slick-greeter`.

Download `install.sh` from the revision you intend to use. For the published
`master` branch, run:

```sh
wget -O install.sh https://raw.githubusercontent.com/weltraa/minted-rice/master/install.sh
less install.sh
bash install.sh
```

The script installs Git with APT if needed and clones the repository under
`Projects/minted-rice` on the desktop configured by XDG. It prints the exact
`cd` command. An existing checkout is reused at its current revision. Run the
following commands from that checkout. Go is only needed to rebuild the CLI.

```sh
./bin/minted-rice-linux-amd64 list
./bin/minted-rice-linux-amd64 status
```

Close Firefox before applying its component. On stock Mint, first run
`./bin/minted-rice-linux-amd64 apply kitty`, then open Kitty and change back
to the checkout. The debloat component can remove GNOME Terminal and prompts
you to review the proposed package and configuration removals.

```sh
./bin/minted-rice-linux-amd64 apply all --boot-cache
./bin/minted-rice-linux-amd64 status
```

To undo all recorded components, close Firefox and run
`./bin/minted-rice-linux-amd64 undo all`. Keep the checkout and rollback
journal in place. If undo reports a file edited after setup, review the path
and use `undo all --save-edits` to preserve the changed version during undo.
Git and the checkout belong to the bootstrap step and survive wizard undo.

### Where files live

| Destination | Contents |
| --- | --- |
| Desktop checkout | CLI, Go and Vala sources, wallpapers, icons, themes, fonts and templates. The wizard also renders desktop assets here. |
| User home and XDG data/config directories | GTK/Cinnamon themes and icons, cursor and X resources, Inter fonts and Fontconfig, Cinnamon extensions, Kitty and Firefox links, Nano editor/launcher and MIME defaults, Nemo settings, TMOG launcher and preferences. Desktop settings also use dconf. |
| `/opt/code`, `/opt/spotify` | VS Code and Spotify application payloads. Their package-managed paths under `/usr/share` link here. APT sources and signing keys live in system locations. Each application manages its own user profile after launch. |
| `/opt/tmog` | The pinned free TMOG executable and the wizard's restricted launcher. The package and extracted file have separate SHA-256 pins, and the launcher verifies the executable again at startup. Updating those pins requires reviewing the new release. |
| System package directories | Nano, Kitty, tmux, Fastfetch, Vala and dependencies, including greeter build tools and TMOG's isolated X display. The package manager installs each package's executables and supporting files. Nano can also change `/etc/environment` and the editor alternative. |
| Login and boot directories | LightDM configuration under `/etc/lightdm`, the greeter under `/usr/local/libexec/minted-rice`, pre-login assets under `/usr/local/share/minted-rice` and `/usr/share`, and the Plymouth theme under `/usr/share/plymouth/themes/minted-cube`. Plymouth rebuilds the initramfs under `/boot`. |
| Rollback state | `$XDG_STATE_HOME/minted-rice` (default `~/.local/state/minted-rice`) and privileged recovery material in `/var/lib/minted-rice`. Each Mint installation needs its own journal. |

### Rebuild the bundled CLI

From the repository root, build and commit the executable together with
source changes. The distributed build uses Go 1.25.1 with the baseline
x86-64 instruction set and no dynamic C library dependency.

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 go build \
  -trimpath -buildvcs=false -ldflags='-s -w' -o bin/minted-rice-linux-amd64 .
```

<p align='right'>(<a href='#readme-top'>back to top</a>)</p>

## Acknowledgments

The visual assets bundled in this repository were created by their respective
authors and are credited below. All rights remain with the original owners.

**Inter** was designed by Rasmus Andersson and is maintained by the Inter
Project Authors. Minted Rice includes the variable upright and italic fonts
from Google Fonts under the SIL Open Font License 1.1.
[Google Fonts specimen](https://fonts.google.com/specimen/Inter) ·
[Bundled files and license](./font/Inter/)

Run `go run . apply font` to use Inter for the Cinnamon desktop and GTK
applications. Run `go run . undo font` to restore your previous settings.
The [login screen](./dotfiles/lightdm/README.md) has its own setup because
LightDM starts before your home directory is available.

<p align='right'>(<a href='#readme-top'>back to top</a>)</p>

## Cursors

### Isla Coleman NEET

Cursor theme based on **Isla Coleman** ([@isla_hime](https://x.com/isla_hime)),
created by **NOiiRE** ([@noiireism](https://x.com/noiireism)).

<div align='center'>
  <img
    src='./cursors/Isla-Coleman-NEET/preview.gif'
    width='528'
    alt='Isla Coleman NEET cursor preview'
  >
</div>

* Artist: NOiiRE
  * X/Twitter: <https://x.com/noiireism>
  * Ko-fi: <https://ko-fi.com/noiire/>
* Source: <https://ko-fi.com/s/244702432f>

<p align='right'>(<a href='#readme-top'>back to top</a>)</p>

## Icons

### AeroAqua

AeroAqua is Minted Rice's own theme, by weltraa. Its desktop icons include
Windows 7 folders from the B00merang Project and Mozilla Corporation's 2004
Firefox logo. Its GTK theme pairs Windows 7 controls with the Aqua window
buttons of Mac OS X Leopard.

<div align='center'>
  <img
    src='./icons/AeroAqua/128x128/places/folder.png'
    width='128'
    alt='Windows 7 folder icon'
  >
  <img
    src='./icons/AeroAqua/scalable/apps/firefox.svg'
    width='128'
    alt='Firefox 1.0 logo from 2004'
  >
  <img
    src='./themes/AeroAqua/gtk-3.0/assets/aqua/close-normal.png'
    width='40'
    alt='Aqua close button'
  >
</div>

* B00merang Project
  * GitHub: <https://github.com/B00merang-Project>
  * Website: <https://b00merang-project.github.io>
* Sources:
  * Windows 7 icons: <https://github.com/B00merang-Artwork/Windows-7>
  * Windows 7 theme: <https://github.com/B00merang-Project/Windows-7>
  * OS X Leopard theme: <https://github.com/B00merang-Project/OS-X-Leopard>
  * 2004 Firefox logo by Mozilla Corporation, via [Wikimedia Commons](https://commons.wikimedia.org/wiki/File:Mozilla_Firefox_logo_2004.svg)

**License / usage terms**

> The Windows 7 and OS X Leopard themes are licensed under the GNU GPL,
> version 3. The B00merang Windows 7 icon repository doesn't publish a
> license. The Firefox logo is available under MPL 1.1, GPL 2.0 or later,
> or LGPL 2.1 or later. AeroAqua's own
> stylesheets are licensed under the MIT License, while those built on other
> themes keep the GNU GPL. See the READMEs in `icons/AeroAqua` and
> `themes/AeroAqua` for details.

**Trademarks**

> Microsoft and Windows are trademarks of the Microsoft group of companies.
> Apple, Aqua, Mac, macOS and OS X are trademarks of Apple Inc., registered in
> the U.S. and other countries and regions. All other trademarks are the
> property of their respective owners.
>
> AeroAqua is an independent project. It is not affiliated with, sponsored by
> or endorsed by Microsoft Corporation or Apple Inc. Its Windows 7 and Aqua
> artwork recreates designs owned by those companies.

<p align='right'>(<a href='#readme-top'>back to top</a>)</p>

## Themes

### AeroAqua

The GTK stylesheets of AeroAqua build on two upstream themes, recolored and
kept under their licenses. Its glass controls on top of them are its own.

* **Mint-L-Dark-Aqua**, for GTK 3, by **Linux Mint**
  * Source: <https://github.com/linuxmint/mint-l-theme>
  * License: GPL-3.0-or-later
* **GTK's Default theme**, for GTK 4, by **The GTK Team**
  * Source: <https://gitlab.gnome.org/GNOME/gtk>
  * License: LGPL-2.1-or-later

<p align='right'>(<a href='#readme-top'>back to top</a>)</p>

## Wallpapers

### Snow Moon Morgana

Splash art for *League of Legends*, created by **Marie Magny**
([@MariMagny](https://x.com/MariMagny)) with **West Studio**.

<div align='center'>
  <img
    src='./wallpapers/snow_moon_morgana.jpg'
    width='528'
    alt='Snow Moon Morgana splash art'
  >
</div>

* Artist: Marie Magny
  * X/Twitter: <https://x.com/MariMagny>
  * ArtStation: <https://www.artstation.com/mariemagny>
  * Portfolio: <https://mariemagny.wordpress.com/>

**License / usage terms**

> Splash arts done with West Studio for the game « League of Legends ».
> 2020 – Present
>
> In Collaboration with West Studio
> Client: Riot Games
> Riot Games AD: Rudy Siswanto & Jessica Oyhenart
> West Studio AD: Mingchen Shen & David Villegas
> Final Polish: League Splash Team

> This asset is copyrighted to Riot Games Inc.
> However: You are allowed to use it when meeting the conditions outlined in
> their Legal Jibber-Jabber policy. Riot Games Inc. provides their intellectual
> property on a limited license. For further inquiries, visit the Riot Games
> Terms of Service.
>
> © Riot Games, Inc. All rights reserved. 'Riot Games', 'League of Legends',
> 'Teamfight Tactics', 'Legends of Runeterra', 'Riftbound',
> 'League of Legends: Wild Rift', 'Wild Rift', and '2XKO' are trademarks or
> registered trademarks of Riot Games, Inc.

### Glare.

A portrait study of light by **Zary-CZ**, published in 2018.

<div align='center'>
  <img
    src='./wallpapers/glare.jpg'
    width='528'
    alt='Close-up of blue-green eyes with a band of sunlight across the face'
  >
</div>

* Artist: Zary-CZ
  * DeviantArt: <https://www.deviantart.com/zary-cz>
  * Instagram: <https://www.instagram.com/zarydoesart/>
  * Original artwork: <https://www.deviantart.com/zary-cz/art/Glare.-734993991>

<p align='right'>(<a href='#readme-top'>back to top</a>)</p>
