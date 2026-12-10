<a id='readme-top'></a>

<div align='center'>
  <img
    src='../../icons/AeroAqua/128x128/places/file-manager.png'
    alt='AeroAqua file manager icon'
    width='128'
    height='128'
  >

  <h3>AeroAqua Theme</h3>

  <p>
    Glass and silver controls for GTK 3 and GTK 4 apps, with Windows 7
    checkboxes and the window buttons of the Aqua user interface.
    <br />
    <br />
    <a href='https://github.com/weltraa/minted-rice/issues/new?labels=bug'>
      Report Bug
    </a>
    &middot;
    <a href='https://github.com/weltraa/minted-rice/issues/new?labels=enhancement'>
      Request Feature
    </a>
  </p>
</div>

> [!NOTE]
> AeroAqua is an independent project. It is not affiliated with, sponsored by
> or endorsed by Microsoft Corporation or Apple Inc. See
> [Trademarks](#trademarks).

## About

AeroAqua is weltraa's own theme for Minted Rice. It blends the glass of
Windows Aero with the glossy gel of the Aqua user interface, combining
artwork by the [B00merang Project][b00merang-url] with stylesheets of its
own:

* **Artwork** by the B00merang Project, under the GPL-3.0: the Windows 7
  checkboxes, radio buttons and window buttons of its
  [Windows 7][windows-7-url] theme, in `gtk-3.0/assets`, and the Aqua window
  buttons of [OS X Leopard][os-x-leopard-url], in `gtk-3.0/assets/aqua`.
* **Stylesheets**: AeroAqua's own glass controls, `glass.css` and
  `glass-dark.css`, under the MIT License. They're drawn on top of a base
  stylesheet, recolored from [Mint-L-Dark-Aqua][mint-l-url] for GTK 3 and
  from [GTK's Default theme][gtk-url] for GTK 4, which keeps their GPL.

GTK 3 and GTK 4 start from `gtk.css`, or `gtk-dark.css` for apps that ask
for a dark look, which loads the base first and the glass controls on top.

GTK 2 uses the Murrine controls in `gtk-2.0`. Cinnamon loads the panel and
menu from `cinnamon`, and Muffin uses the window borders in `gtk-3.24`.
Mint 22.3's native libadwaita apps read the light and dark styles in
`libadwaita-1.5`.

The companion desktop icon theme includes Mozilla Corporation's 2004 Firefox
logo. Its SVG, source credit and license options are listed in
[AeroAqua Icons](../../icons/AeroAqua).

<p align='right'>(<a href='#readme-top'>back to top</a>)</p>

### Built On

<div align='center'>

[![Mint-L][mint-l-shield]][mint-l-url]
[![GTK][gtk-shield]][gtk-url]
[![Windows 7][windows-7-shield]][windows-7-url]
[![OS X Leopard][os-x-leopard-shield]][os-x-leopard-url]

</div>

<p align='right'>(<a href='#readme-top'>back to top</a>)</p>

## License

AeroAqua's own files are licensed under the MIT License. The files built on
other projects keep those projects' licenses:

| Files | License | Copyright |
| --- | --- | --- |
| `gtk.css`, `gtk-dark.css`, `glass.css`, `glass-dark.css` | MIT | weltraa |
| `gtk-3.0/base.css`, `gtk-3.0/base-dark.css` | GPL-3.0-or-later | Linux Mint, weltraa |
| `gtk-4.0/base.css`, `gtk-4.0/base-dark.css` | GPL-3.0-or-later | The GTK Team, weltraa |
| `gtk-3.0/assets/` | GPL-3.0 | B00merang Project |

GTK's Default theme is licensed under the GNU LGPL, version 2.1 or later;
its recolored copy is distributed under the GNU GPL, version 3 or later, as
section 3 of the LGPL allows. The license texts are in `LICENSES/`.

<p align='right'>(<a href='#readme-top'>back to top</a>)</p>

## Trademarks

Microsoft and Windows are trademarks of the Microsoft group of companies.

Apple, Aqua, Mac, macOS and OS X are trademarks of Apple Inc., registered in
the U.S. and other countries and regions.

All other trademarks are the property of their respective owners. They are
used here only to identify the designs AeroAqua takes after, which does not
imply any affiliation with or endorsement by their owners. The Windows 7 and
Aqua artwork recreates designs owned by Microsoft Corporation and Apple Inc.

<p align='right'>(<a href='#readme-top'>back to top</a>)</p>

[b00merang-url]: https://b00merang-project.github.io
[mint-l-shield]:
  https://img.shields.io/badge/Mint--L-Linux_Mint-86BE43?style=for-the-badge&logo=linuxmint&logoColor=white
[mint-l-url]: https://github.com/linuxmint/mint-l-theme
[gtk-shield]:
  https://img.shields.io/badge/GTK-Default_theme-4A86CF?style=for-the-badge&logo=gtk&logoColor=white
[gtk-url]: https://gitlab.gnome.org/GNOME/gtk
[windows-7-shield]:
  https://img.shields.io/badge/Windows_7-B00merang_Project-1C6FB5?style=for-the-badge&logo=github&logoColor=white
[windows-7-url]: https://github.com/B00merang-Project/Windows-7
[os-x-leopard-shield]:
  https://img.shields.io/badge/OS_X_Leopard-B00merang_Project-8E9BA8?style=for-the-badge&logo=github&logoColor=white
[os-x-leopard-url]: https://github.com/B00merang-Project/OS-X-Leopard
