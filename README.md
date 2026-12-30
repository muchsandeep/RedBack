<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.png">
    <img alt="RedBack - Minecraft Bedrock Server Software In Blood" src="assets/banner-light.png" width="100%">
  </picture>
</p>

RedBack is a fast, lightweight server for Minecraft: Bedrock Edition **1.26.70**, written from the ground up in [Blood](https://github.com/anomalyco/blood). Players join it with the normal game and their Xbox account.

[Quick start](#quick-start) · [Configuration](#configuration) · [Performance](#performance) · [Details](docs/DETAILS.md) · [Contributing](CONTRIBUTING.md)

## Features

- **Worlds:** vanilla-style terrain, biomes, caves and structures in the Overworld and the Nether.
- **Survival:** combat, farming, crafting, enchanting, brewing, anvils, smithing and trading.
- **Creatures:** 66 kinds that spawn, fight, breed and drop loot, and villagers with jobs.
- **Redstone:** repeaters, comparators, pistons, observers, hoppers, dispensers and rails.
- **Transport:** boats and minecarts.
- **Administration:** Xbox login, operators, bans, a whitelist, game rules and 34 commands.

## Quick start

You need Linux on x86-64, or Windows with [WSL 2](https://learn.microsoft.com/windows/wsl/install). These commands are for Ubuntu 24.04.

**1. Install the tools**

```sh
sudo apt install git curl clang libssl-dev ca-certificates
curl -fsSL https://blood-lang.org/install.sh | sh
export PATH="$HOME/.blood/bin:$PATH"
```

**2. Build and start**

```sh
git clone https://github.com/muchsandeep/RedBack
cd RedBack
blood build --release -o redback
./redback
```

**3. Join**

In Minecraft, open *Play → Servers → Add Server* and enter `127.0.0.1` with port `19132`. If the server runs in WSL, use the address that `hostname -I` prints there.

Type `stop` in the console to shut the server down.

## Configuration

The first start writes `redback.conf`, which explains every setting.

| Setting | Meaning |
| --- | --- |
| `port` | `19132` by default. Open it for both **TCP and UDP** |
| `gamemode` | `survival`, `creative`, `adventure` or `spectator` |
| `generator` | `normal` or `flat` |
| `operators` | Players who may use every command |
| `online-mode` | Keep it `on`, so that only real Xbox accounts can join |

## Performance

| Measurement | Result |
| --- | ---: |
| Work per 50 ms tick with 150 players | about 1.4 ms |
| Memory with 150 players | about 145 MB |
| Processor use with 120 players | about 12% of one core |
| Generating a chunk | about 4.4 ms |

Measured with simulated players on a cloud machine with 4 shared cores. [More numbers](docs/DETAILS.md#speed)

## Limits

- The End, bosses, raids, taming and plugins are not there yet.
- It supports exactly one version of Minecraft at a time.
- Movement is hardly checked for cheating.

## License

The code is open source under the [MIT License](LICENSE). The game data in `data/` belongs to its owners; see the [third-party notices](THIRD_PARTY.md).

Not an official Minecraft product. Not approved by or associated with Mojang or Microsoft.

---

This project is completely vibecoded.
