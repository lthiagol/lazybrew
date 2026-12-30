# lazybrew

A terminal UI for Homebrew, on macOS and Linux.

![lazybrew](docs/screenshot-main.png)

## Features

- Browse installed formulae and casks; search, install, uninstall and upgrade
- See what's outdated and upgrade it, with live command output
- Manage taps and `brew trust`
- Start and stop services
- Run doctor, cleanup, autoremove and `brew vulns` from the Status panel

## Install

**Homebrew**, on macOS or Linux:

```bash
brew tap lthiagol/tap
brew trust lthiagol/tap   # Homebrew 7+
brew install lthiagol/tap/lazybrew
```

To update: `brew update && brew upgrade lthiagol/tap/lazybrew`.

**From source**, with Go 1.27+, git and make:

```bash
git clone https://github.com/lthiagol/lazybrew.git
cd lazybrew
make install   # into ~/bin, which must be in your PATH; BINDIR=/some/dir for another place
```

## Usage

```bash
lazybrew
```

Press `?` for every key.

## Config

Optional, at `~/.config/lazybrew/config.yml`. `lazybrew --config-create` writes a
commented sample there; `lazybrew --help` lists the flags.

## Requirements

- macOS or Linux
- Homebrew 6.0+ (for `brew trust`)

## Screenshots

![Taps & Trust](docs/screenshot-taps.png)
![Upgrade in progress](docs/screenshot-upgrade.png)

## Contributing

The architecture is in [DESIGN.md](DESIGN.md). `make ci` must pass; `make help` lists
the other targets.

## License

[MIT](LICENSE)
