# shipyard upgrade

Upgrade Shipyard CLI to the latest version from GitHub releases.

::: warning From v0.0.57 or older
In these versions, `shipyard upgrade` fails on Linux with "Text file busy". Run the installer instead, it does not touch your cluster:

```bash
curl -sSL https://github.com/DeltaCorporate/shipyard/releases/latest/download/install.sh | INSTALL_K3S=false bash
```

Then follow the steps of the [release notes](https://github.com/DeltaCorporate/shipyard/releases).
:::

## Usage

```bash
shipyard upgrade          # asks before it installs
shipyard upgrade --yes    # does not ask
```

If Shipyard is in a folder that only the administrator can change, such as `/usr/local/bin`:

```bash
sudo shipyard upgrade
```

## Flags

| Flag | Description |
|------|-------------|
| `--yes` | Skip the confirmation |
| `--force` | Install without confirmation, even if it is the current version |

## How it works

1. Find the latest version and the binary for your system
2. Download it, and check it against the `checksums.txt` of the release
3. Start it once, to be sure that it works on this machine
4. Replace the current binary in one step

If one of the first three steps fails, the current binary stays as it is.

## Install a given version

```bash
curl -fL https://github.com/DeltaCorporate/shipyard/releases/download/v0.1.0/shipyard-linux-amd64 -o shipyard
chmod +x shipyard
sudo mv shipyard /usr/local/bin/shipyard
```

Binaries exist for `linux`, `darwin` and `windows`, on `amd64` and `arm64`. Those for Windows end with `.exe`.
