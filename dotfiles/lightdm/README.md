# Snow Moon login screen

Minted Rice adds the [Snow Moon layout](../../greeter/slick-greeter/)
to Linux Mint's Slick Greeter.
The date and clock sit above the account picture and password field on the
active monitor. The background is a blurred copy of Snow Moon Morgana.
LightDM handles authentication and starts the selected desktop session.

The clock and login controls use [Inter](../../font/Inter/). The greeter
component caches the upright variable font and its license alongside the
login configuration for access before login. Its launcher adds this private
font directory to the system Fontconfig configuration for the greeter process.

## Apply and undo

From the repository root, run:

```sh
go run . apply greeter --boot-cache
```

If `go run . status` already lists `greeter` as applied, run
`go run . undo greeter` before applying the updated component.
The new layout takes effect the next time LightDM starts with the new
configuration, for example at the next boot. Cinnamon manages the lock
screen inside an existing session separately.

```sh
go run . undo greeter
```

## Vala compiler

`valac` is a separate installer component. To install the compiler on its own:

```sh
go run . apply valac
valac --version
```

Both `apply all` and a fresh `apply greeter --boot-cache` include `valac`.
After installation, `undo greeter` leaves the compiler available for other
projects. To restore the compiler's previous package state separately, run
`go run . undo valac`.

## Build and updates

The wizard checks the installed Mint package version, downloads the matching
upstream source and verifies its SHA-256. It adds the local Vala module,
applies the integration patch and builds as the desktop user. The temporary
source and build files are removed when the operation finishes.

The wizard installs a separate, root-owned greeter under
`/usr/local/libexec/minted-rice/`. It selects this session for the local
seat (`seat0`) after installing its assets. If the installed Slick Greeter
package version changes, the launcher uses Mint's packaged greeter until
the custom layout is updated for that version.

[Source and license](../../greeter/slick-greeter/README.md#upstream)
