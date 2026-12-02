# Package managers: where SolidPing is published

Goal (2026-12-02): the install matrix of [age](https://github.com/filosottile/age#installation). Packaging logic, its tests and its CI live in **separate repositories**, not here: this repo only publishes release assets (binaries, `solidping-checksums.txt`, and the source tarball, see [source-tarball.md](source-tarball.md)). Each channel reads those assets by exact file name: renaming an asset breaks all of them.

| Channel | Install | Repository | Updates |
|---|---|---|---|
| Debian, Ubuntu | `apt install solidping` after adding the repo | [solidping-packages](https://github.com/fclairamb/solidping-packages), served at `pkg.solidping.io/deb` | Renovate bumps `versions.env`, CI builds, tests installs and publishes |
| Fedora, RHEL, Rocky, Alma | `dnf install solidping` | same, `pkg.solidping.io/rpm` | same |
| openSUSE | `zypper install solidping` | same, `pkg.solidping.io/rpm` | same |
| Alpine | `apk add solidping` | same, `pkg.solidping.io/apk` | same |
| Arch and derivatives | `pacman -S solidping-bin` | same, `pkg.solidping.io/arch` (moving from [solidping-arch](https://github.com/fclairamb/solidping-arch) / `arch.solidping.io`, which keeps working) | same |
| AUR | `yay -S solidping-bin` | [`deploy/aur/`](../../deploy/aur/), see [aur.md](aur.md) | not published: AUR registration closed |
| Homebrew | `brew install fclairamb/tap/solidping` | [homebrew-tap](https://github.com/fclairamb/homebrew-tap) | daily bump workflow |
| Scoop | `scoop install solidping` (bucket `fclairamb`) | [scoop-bucket](https://github.com/fclairamb/scoop-bucket) | bump workflow |
| winget | `winget install fclairamb.SolidPing` | microsoft/winget-pkgs | |
| Chocolatey | `choco install solidping` | [chocolatey-packages](https://github.com/fclairamb/chocolatey-packages) | daily bump, test install and push on `windows-latest`; each version goes through Chocolatey moderation (0.61.0 submitted 2026-12-02, pending) |
| Nix (NUR) | `nix run github:fclairamb/nur-packages#solidping` | [nur-packages](https://github.com/fclairamb/nur-packages) | |

Not there yet: homebrew-core (self-submitted formulae need far more stars), Scoop Extras (100 stars), nixpkgs, MacPorts, Void, FreeBSD, official Alpine/Debian/Fedora, Gentoo, Guix, OpenBSD. The source-built ones wait for the source tarball.
