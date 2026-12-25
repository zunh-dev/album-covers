<div align="center">

<img src="site/favicon.svg" alt="" width="68">

# Kansi

**Every album by an artist, with links to the album and its full-size cover art.**

Paste a TIDAL or Spotify artist link and get a clean, chronological discography in your terminal.
Paste a TIDAL album link and get just its cover.

[![Latest release](https://img.shields.io/github/v/release/zunh-dev/kansi?sort=semver)](https://github.com/zunh-dev/kansi/releases/latest)
[![CI](https://github.com/zunh-dev/kansi/actions/workflows/ci.yml/badge.svg)](https://github.com/zunh-dev/kansi/actions/workflows/ci.yml)
[![Go](https://img.shields.io/github/go-mod/go-version/zunh-dev/kansi?logo=go&logoColor=white)](https://go.dev)
[![License](https://img.shields.io/badge/license-MIT%20OR%20Apache--2.0-blue)](#license)
<br>
[![TIDAL](https://img.shields.io/badge/TIDAL-supported-000000?logo=tidal&logoColor=white)](#get-tidal-credentials)
[![Spotify](https://img.shields.io/badge/Spotify-supported-1DB954?logo=spotify&logoColor=white)](#get-spotify-credentials)
[![Platforms](https://img.shields.io/badge/platform-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey)](#install)

<br>

<img src="docs/demo.svg" alt="Kansi listing the Tedeschi Trucks Band's albums, each with a link to the album and to its cover image">

[Install](#install) · [Set up](#set-up-once) · [Usage](#usage) · [Output](#output) · [Troubleshooting](#troubleshooting)

</div>

## Highlights

- **One link in, the whole discography out.** Copy an artist link from the TIDAL or Spotify app's
  *Share* menu, or from the browser's address bar.
- **The biggest cover there is:** 1280×1280 pixels on TIDAL, 640×640 on Spotify.
- **The best-sounding copy.** On TIDAL, each album is marked Lossless, Hi-Res or Atmos, and when
  TIDAL lists an album more than once, the link goes to the best-sounding copy that plays in your
  country.
- **A list worth reading.** Studio and live albums are listed separately, duplicate editions are
  dropped, and albums the artist only guests on are left out.
- **One album's cover, too.** Paste a TIDAL album link and `kansi` prints only the link to its
  full-size cover.
- **EPs, singles and compilations** on request.
- **Made for scripts too.** `--json` prints one clean document; pipe it into `jq`, `curl`, or
  anything else.
- **Ready to paste.** `--copy` puts the list on the clipboard instead of printing it, and tells
  you what it copied.
- **Fast and friendly.** A single small static binary with no runtime, clear error messages, and
  patient handling of rate limits.

## Quick start

1. [Install](#install) `kansi`: download it, or install it with Go.
2. Run `kansi setup` to save your TIDAL or Spotify credentials (see [Set up](#set-up-once)).
3. Run `kansi https://tidal.com/artist/3974492`.

## Install

**Upgrading from album-covers?** The command is now `kansi`. Update any scripts that call
`covers`. Kansi reads your existing `album-covers/config.toml` until you run `kansi setup`,
which saves your settings in `kansi/config.toml` and leaves the original alone. If both files
exist, Kansi uses only its own. Rename `COVERS_COUNTRY` to `KANSI_COUNTRY` when convenient.
The old variable still works when the new one is unset or empty.

### Download a prebuilt binary

The [release page](https://github.com/zunh-dev/kansi/releases/latest) lists ready-to-run binaries.
Releases through v0.6.0 used the name `album-covers`. If that’s still the latest release,
[install from source with Go](#install-with-go) to get the renamed command.

| System                           | File                            |
| -------------------------------- | ------------------------------- |
| macOS, Apple silicon             | `kansi-darwin-arm64.tar.gz`     |
| macOS, Intel                     | `kansi-darwin-amd64.tar.gz`     |
| Linux, x86-64 (any distribution) | `kansi-linux-amd64.tar.gz`      |
| Linux, ARM64 (any distribution)  | `kansi-linux-arm64.tar.gz`      |
| Windows, x64                     | `kansi-windows-amd64.zip`       |
| Windows, ARM64                   | `kansi-windows-arm64.zip`       |

On macOS and Linux, this installs or updates `kansi` in `~/.local/bin`:

```sh
case "$(uname -sm)" in
  "Darwin arm64")  target=darwin-arm64 ;;
  "Darwin x86_64") target=darwin-amd64 ;;
  "Linux x86_64")  target=linux-amd64 ;;
  "Linux aarch64") target=linux-arm64 ;;
  *)               target= ;;
esac
if [ -n "$target" ]; then
  mkdir -p ~/.local/bin
  curl -sSfL "https://github.com/zunh-dev/kansi/releases/latest/download/kansi-$target.tar.gz" |
    tar -xzf - -C ~/.local/bin kansi
else
  echo "There's no prebuilt kansi for $(uname -sm). Install it with Go instead (see below)." >&2
fi
```

If your shell doesn't find `kansi` afterwards, add `~/.local/bin` to your `PATH`. On Windows,
download the `.zip`, extract `kansi.exe` into a folder of your choice, and add that folder to
your `PATH`.

> [!TIP]
> On macOS, a binary downloaded with a **browser** is blocked at first ("cannot be verified").
> Allow it once with `xattr -d com.apple.quarantine kansi`, or use the `curl` command above,
> which doesn't trigger the check.

<details>
<summary><b>Verify a download</b></summary>

<br>

Each release lists SHA-256 checksums in `SHA256SUMS`, and every archive has a signed
[build provenance attestation](https://docs.github.com/actions/security-for-github-actions/using-artifact-attestations)
that proves it was built by this repository's release workflow from a version tag. With the
[GitHub CLI](https://cli.github.com):

```sh
gh attestation verify kansi-darwin-arm64.tar.gz --repo zunh-dev/kansi \
  --cert-identity-regex '^https://github\.com/zunh-dev/kansi/\.github/workflows/release\.yml@refs/tags/v'
```

`--cert-identity-regex` makes sure the attestation comes from the release workflow run for a
`v…` tag, and not from the same workflow run on another branch.

</details>

### Install with Go

With [Go](https://go.dev/dl/) 1.27 or newer, install the current source from `main`:

```sh
go install github.com/zunh-dev/kansi/cmd/kansi@main
```

This builds `kansi` and puts it in your Go bin directory (`go env GOPATH`/bin, or `GOBIN`).
Run the same command again to update. Once the first Kansi release is available,
replace `@main` with `@latest`.

## Set up (once)

`kansi` uses the services' official APIs, which need a free *developer app*. It takes a couple
of minutes to create one, and you only need it for the service you use.

### Get TIDAL credentials

1. Sign in at [developer.tidal.com/dashboard](https://developer.tidal.com/dashboard) with your
   TIDAL account.
2. Create an app. Any name will do.
3. Copy the app's **Client ID** and **Client Secret**.

### Get Spotify credentials

1. Sign in at [developer.spotify.com/dashboard](https://developer.spotify.com/dashboard).
2. Create an app. Any name and description will do. Spotify also asks for a redirect URI, which
   `kansi` doesn't use: enter `http://127.0.0.1:8888/callback`. Select **Web API**.
3. In the app's settings, copy the **Client ID** and **Client Secret**.

> [!NOTE]
> Since February 2026, Spotify only answers apps whose owner has a **Spotify Premium**
> subscription. Without it, `kansi` reports `Spotify answered HTTP 403`. TIDAL has no such
> requirement.

### Save them

The easiest way is the built-in interactive setup command:

```sh
kansi setup
```

It prompts for your catalog country and TIDAL/Spotify credentials (hiding secrets as you type),
preserves any values you already saved when you press Enter, and writes `config.toml` with
`0600` permissions (readable only by you):

| System          | File                                  |
| --------------- | ------------------------------------- |
| macOS and Linux | `~/.config/kansi/config.toml`  |
| Windows         | `%APPDATA%\kansi\config.toml`  |

You can also create or edit `config.toml` by hand:

```toml
country = "FI"

[tidal]
client_id = "paste-your-client-id-here"
client_secret = "paste-your-client-secret-here"

[spotify]
client_id = "paste-your-client-id-here"
client_secret = "paste-your-client-secret-here"
```

On macOS and Linux, restrict its permissions with `chmod 600 ~/.config/kansi/config.toml`.

> [!TIP]
> Environment variables (`TIDAL_CLIENT_ID`, `TIDAL_CLIENT_SECRET`, `SPOTIFY_CLIENT_ID`,
> `SPOTIFY_CLIENT_SECRET`, `KANSI_COUNTRY`) are also supported and take priority over
> `config.toml`.

### Choose your country

Each country has its own catalog, and the same album often has a different link in each one.
`kansi` uses the US catalog unless you tell it otherwise, so outside the US some album links may
open on TIDAL with "not available in your region". Set `country` during `kansi setup`, add
`country = "FI"` to `config.toml`, or set the `KANSI_COUNTRY` environment variable.

`--country` still picks another catalog for a single run.

A TIDAL catalog can also list copies of an album that don't play in that country, such as another
region's release. `kansi` leaves them out, so an album without a playable copy isn't listed.

## Usage

```sh
kansi [OPTIONS] <LINK>
kansi setup
```

| To…                            | Run                                                             |
| ------------------------------ | --------------------------------------------------------------- |
| configure credentials/country  | `kansi setup`                                                  |
| list the albums                | `kansi https://tidal.com/artist/3974492`                       |
| get one album's cover (TIDAL)  | `kansi https://tidal.com/album/6674220/u`                      |
| also list EPs and singles      | `kansi --include eps,singles https://tidal.com/artist/3974492` |
| list everything                | `kansi --include all https://tidal.com/artist/3974492`         |
| use another country's catalog  | `kansi --country DE https://tidal.com/artist/3974492`          |
| save the list to a file        | `kansi https://tidal.com/artist/3974492 > albums.txt`          |
| get JSON for a script          | `kansi --json https://tidal.com/artist/3974492`                |
| copy the JSON to the clipboard | `kansi --json --copy https://tidal.com/artist/3974492`         |

### Options

| Option                  | What it does                                                                                                                                                 |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `-i, --include <TYPES>` | Also list `eps`, `singles`, `compilations` (Spotify only), or `all`. Separate several with commas. Artist links only.                                        |
| `-c, --country <CODE>`  | Use another country's catalog, as a two-letter code like `FI` or `DE`. Default: `config.toml` / `KANSI_COUNTRY` (see [Choose your country](#choose-your-country)), or else `US`. |
| `-f, --format <FORMAT>` | `text` (default) or `json`.                                                                                                                               |
| `--json`                | Print JSON instead of text (same as `--format json`).                                                                                                     |
| `--copy`                | Copy the output to the clipboard instead of printing it, and say what was copied (see [Recipes](#recipes)).                                               |
| `-q, --quiet`           | Print only the albums or the cover: no progress or summary.                                                                                               |
| `--color <WHEN>`        | `auto` (default), `always` or `never`. `NO_COLOR` is honored too.                                                                                         |
| `-h, --help`            | Show help.                                                                                                                                                |
| `-V, --version`         | Show the version.                                                                                                                                         |

### Links

Any of these work. Anything after `?`, like Spotify's `?si=…`, is ignored.

```text
https://tidal.com/artist/3974492            https://open.spotify.com/artist/4Z8W4fKeB5YxbusRsdQVPb
https://tidal.com/artist/3974492/u          https://open.spotify.com/intl-de/artist/4Z8W4fKeB5YxbusRsdQVPb
https://tidal.com/browse/artist/3974492     spotify:artist:4Z8W4fKeB5YxbusRsdQVPb
https://listen.tidal.com/artist/3974492
```

An album link prints that album's cover link and nothing else. This works for TIDAL albums:

```text
https://tidal.com/album/6674220/u           https://tidal.com/browse/album/6674220
https://tidal.com/album/6674220             https://listen.tidal.com/album/6674220
```

### Recipes

**Copy the list** to paste it somewhere else. `--copy` puts the output on the clipboard instead
of printing it, and says what it copied:

```console
$ kansi --json --copy https://tidal.com/artist/3974492
Copied 11 studio albums and 3 live albums by Tedeschi Trucks Band to the clipboard.
```

It uses the system's clipboard tool: `pbcopy` on macOS, `clip` on Windows, and on Linux
`wl-copy` (Wayland), `xclip` or `xsel`. Without `--copy`, pipe the output into that tool
yourself. Only the list goes through the pipe; progress and messages stay in the terminal.

| System          | Run                                                                          |
| --------------- | ---------------------------------------------------------------------------- |
| macOS           | `kansi --json https://tidal.com/artist/3974492 \| pbcopy`                   |
| Windows         | `kansi --json https://tidal.com/artist/3974492 \| clip`                     |
| Linux (Wayland) | `kansi --json https://tidal.com/artist/3974492 \| wl-copy`                  |
| Linux (X11)     | `kansi --json https://tidal.com/artist/3974492 \| xclip -selection clipboard` |

**Download every cover** as `YEAR - Title.jpg`, with [jq](https://jqlang.org) and curl:

```sh
kansi --json https://tidal.com/artist/3974492 |
  jq -r '.albums[] | [.cover.url, "\(.release_date[:4]) - \(.title | gsub("/"; "-")).jpg"] | @tsv' |
  while IFS=$'\t' read -r url file; do curl -sSfL "$url" -o "$file"; done
```

**Download one album's cover** (TIDAL):

```sh
curl -sSfL "$(kansi https://tidal.com/album/6674220/u)" -o cover.jpg
```

**Just the cover links:**

```sh
kansi --json https://tidal.com/artist/3974492 | jq -r '.albums[].cover.url'
```

**Only the hi-res albums** (TIDAL):

```sh
kansi --json https://tidal.com/artist/3974492 | jq -r '.albums[] | select(.badges | index("hires")) | .title'
```

**Only the live albums:**

```sh
kansi --json https://tidal.com/artist/3974492 | jq -r '.albums[] | select(.category == "live_album") | .title'
```

## Output

In text mode, a one-line summary goes to stderr and the albums to stdout, so
`kansi … > albums.txt` saves just the list. For an album link, the only output is the cover link.
Albums are grouped (studio albums, live albums, EPs, singles, compilations) and sorted by release
date.

With `--copy`, what would be printed goes to the clipboard instead, without colors, and one line
on stderr says what was copied. When nothing is found, the clipboard keeps what it had.

On TIDAL, badges after the title show the album's audio: `[Lossless]` (CD quality, 16-bit/44.1 kHz),
`[Hi-Res]` (24-bit, up to 192 kHz) and `[Atmos]` (a Dolby Atmos mix). TIDAL often lists an album
once per format; the link goes to the best copy: hi-res, then lossless, then Atmos only. TIDAL
doesn't publish exact sample rates, and Spotify has no audio information, so Spotify albums have
no badges.

<details>
<summary><b>JSON format</b></summary>

<br>

`--json` prints one document. `category` is one of `studio_album`, `live_album`, `ep`, `single`
or `compilation`. `badges` holds `lossless` or `hires`, and `atmos`; it's empty for Spotify. A
cover's `width` and `height` are `null` when the service doesn't report them.

```json
{
  "provider": "tidal",
  "country": "US",
  "artist": { "id": "3974492", "name": "Tedeschi Trucks Band", "url": "https://tidal.com/artist/3974492/u" },
  "albums": [
    {
      "title": "Revelator",
      "release_date": "2011-06-07",
      "category": "studio_album",
      "badges": ["hires"],
      "url": "https://tidal.com/album/6674220/u",
      "cover": { "url": "https://resources.tidal.com/images/6100e529/5945/4123/9d00/29d02cd58a29/1280x1280.jpg", "width": 1280, "height": 1280 }
    }
  ]
}
```

For an album link, `album` holds one album in the same form, instead of `artist` and `albums`:

```json
{
  "provider": "tidal",
  "country": "US",
  "album": {
    "title": "Revelator",
    "release_date": "2011-06-07",
    "category": "studio_album",
    "badges": ["hires"],
    "url": "https://tidal.com/album/6674220/u",
    "cover": { "url": "https://resources.tidal.com/images/6100e529/5945/4123/9d00/29d02cd58a29/1280x1280.jpg", "width": 1280, "height": 1280 }
  }
}
```

</details>

<details>
<summary><b>Exit codes</b></summary>

<br>

| Code | Meaning                                                             |
| ---- | ------------------------------------------------------------------- |
| `0`  | Success, including "nothing found"                                  |
| `1`  | Something went wrong (credentials, network, service error, clipboard) |
| `2`  | The command line or the link is wrong                               |

</details>

## Troubleshooting

<details>
<summary><b><code>missing TIDAL credentials</code></b></summary>

<br>

`kansi` didn't find the client ID or secret. The message names the file it looked for; see
[Set up](#set-up-once).

</details>

<details>
<summary><b><code>… did not accept the client credentials</code></b></summary>

<br>

Check the values for typos, missing characters, or extra spaces.

</details>

<details>
<summary><b><code>Spotify answered HTTP 403</code></b></summary>

<br>

The Spotify app's owner needs Spotify Premium (see the note in [Set up](#get-spotify-credentials)).

</details>

<details>
<summary><b><code>rate limited, retrying in 4s</code></b></summary>

<br>

TIDAL limits how fast apps may ask. This happens with artists who have hundreds of releases, or
when you run `kansi` several times in a row. It waits and carries on by itself.

</details>

<details>
<summary><b>TIDAL says an album is "not available in your region"</b></summary>

<br>

The link came from another country's catalog: by default, the US one. Set `country` via
`kansi setup` or `config.toml` (see [Choose your country](#choose-your-country)), or run
`kansi` again with `--country` and your country code. For an album link, look the album up
through the artist's link instead: the album may have a different link in your country.

</details>

<details>
<summary><b>An album is missing</b></summary>

<br>

Catalogs differ by country; make sure `kansi` uses yours (see
[Choose your country](#choose-your-country)). Also, when the same album
is listed several times on the same day (say, "Night Drive" and "Night Drive (Deluxe)"), only the
first one is kept.

</details>

<details>
<summary><b>A studio album is listed as live, or the other way around</b></summary>

<br>

Live albums are recognized by their titles: words like *Live*, *Unplugged*, *In Concert* or
*Sessions*. A studio album called "Live Through This" will be listed as live.

</details>

<details>
<summary><b>On Spotify, a single shows up as an EP</b></summary>

<br>

Spotify labels EPs as singles, so `kansi` treats a "single" with four or more tracks as an EP, as
Spotify's own guidelines do.

</details>

<details>
<summary><b><code>--copy found no clipboard tool</code></b></summary>

<br>

On Linux, `--copy` needs a clipboard tool: `wl-copy` (from the wl-clipboard package) on Wayland,
or `xclip` or `xsel` on X11. Install one with your package manager. Without a desktop session,
such as over SSH, there's no clipboard to copy to: leave out `--copy` and save the output with
`> albums.json` instead.

</details>

<details>
<summary><b>It hangs the first time</b></summary>

<br>

A firewall such as Little Snitch may be waiting for you to allow `kansi` to connect. Allow
`auth.tidal.com` and `openapi.tidal.com` (TIDAL), or `accounts.spotify.com` and `api.spotify.com`
(Spotify).

</details>

## Contributing

Bug reports, ideas and pull requests are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) explains how
the code is organized and how to run the checks. Please report security issues privately, as
described in [SECURITY.md](SECURITY.md).

## License

Licensed under either of [Apache License, Version 2.0](LICENSE-APACHE) or [MIT license](LICENSE-MIT)
at your option.

Unless you explicitly state otherwise, any contribution intentionally submitted for inclusion in
this project by you, as defined in the Apache-2.0 license, shall be dual licensed as above, without
any additional terms or conditions.

---

<sub>Kansi is not affiliated with, endorsed or sponsored by TIDAL or Spotify. It uses their
public developer APIs and only links to cover art, which belongs to its respective rights holders.</sub>
