# RedBack in detail

**Minecraft Bedrock Server Software In Blood**

A small, fast Minecraft Bedrock server written in [Blood](https://github.com/anomalyco/blood).
It supports Minecraft **1.26.70** (protocol 2259) and only that version.

## What it does

**World**
- The overworld of the game: the terrain, biomes, caves, underground lakes and large ore veins follow
  its algorithms and data, so a seed gives about the same land as in Minecraft. Trees, plants and
  small ores follow its kinds and amounts, but stand in other places. Or a flat world
- The Nether with its five biomes, lava seas, fortresses, bastions, fossils and ruined portals. Build
  a frame of obsidian, light it with flint and steel or a fire charge and step in. Portals lead to the
  one next to the matching place within 128 blocks; if there is none, one is built. Lava flows faster
  and further there and water does not stay. No End yet
- Structures: villages, pillager outposts, ancient cities, trail ruins, trial chambers, desert
  pyramids, jungle temples, witch huts, igloos, shipwrecks, ocean ruins, ruined portals, buried
  treasure, ocean monuments, woodland mansions, mineshafts and the first three strongholds, with loot
  in their chests. They are placed by the rules known for Bedrock Edition; see "Structures" below for
  what differs. `/locate` finds them
- Chunks are made and read by worker threads, so exploring does not hold up the game
- A world file with checksums that survives crashes
- Flowing water and lava, falling sand and gravel, torches and doors that need support, day and night
- Rain, snow and thunderstorms with lightning; fire that spreads and burns blocks away
- Things grow by themselves: crops, saplings, sugar cane, cactus, kelp, berries, mushrooms and grass.
  Leaves decay, ice melts, snow settles, copper tarnishes. Hoes, bone meal and shears work
- TNT and other explosions
- 17 game rules and `randomTickSpeed`, see `/gamerule`

**Redstone and machines**
- Wires, torches, levers, buttons, pressure plates, repeaters with delay and lock, comparators that read
  containers and cakes, observers, lamps, daylight detectors, note blocks, TNT, doors, trapdoors and gates
- Pistons and sticky pistons, which push up to twelve blocks
- Rails join up by themselves and climb; powered, activator and detector rails. Minecarts roll, are pushed by
  their riders and leave the rails at the end
- Dispensers use what is in them: arrows, eggs, snowballs, potions, buckets, flint and steel, fire charges,
  bone meal, TNT and spawn eggs. Droppers and hoppers hand items on, also from and to furnaces and brewing stands

**Creatures**
- 66 kinds of animals, monsters and villagers, which appear by themselves in the biomes, light and numbers
  of the game, from spawners and from spawn eggs, and are saved with the world
- They find their way around obstacles, wander, flee, follow food, fight with teeth, arrows, potions, fireballs or
  explosions, burn by day, and drop what they should
- Feeding makes animals breed and calves grow; cows give milk, sheep wool, chickens eggs
- Villagers take the job of a block nearby, such as a lectern or a smoker, buy and sell, and get better offers
  through five levels. Wandering traders have their own. Name tags work

**Survival**
- Health, hunger, eating, healing, armour, falling, drowning, lava, fire, magma, death and respawning
- Mining times by block and tool, tools that wear out, item drops and picking them up
- Fights with players and creatures, with critical hits and knockback
- Experience from fights, ores, breeding and bottles, which is lost and dropped on death
- Bows, snowballs, eggs and ender pearls
- Enchanting tables with bookshelves, and 38 enchantments. Most of them have their effect
- Anvils repair, join, rename and use enchanted books, for levels that rise with each use; they wear out.
  Grindstones take enchantments off, stonecutters cut, smithing tables make netherite and trim armour
- Boats with two seats, in all kinds of wood
- Brewing stands, drinkable and splash potions, 30 status effects, milk and cakes
- Beds: sleep through the night, come back beside the bed after a death. They explode in the Nether
- Crafting in the inventory and at tables with the recipes of the game, chests, double chests, ender chests, barrels and furnaces
- Signs with text on both sides

**Players and administration**
- The whole creative inventory of the game, all four game modes, blocks placed the way the player faces
- Chat and private messages; everything a player has is saved
- Microsoft (Xbox) accounts are verified
- Operators, bans, a whitelist, and the commands below, in the game and in the console

| Commands | |
|---|---|
| Everybody | `/help` `/list` `/msg` `/spawn` `/tps` |
| Operators | `/tp` `/dimension` `/gamemode` `/gamerule` `/give` `/effect` `/enchant` `/clear` `/heal` `/kill` `/summon` `/setblock` `/fill` `/title` `/time` `/weather` `/xp` `/setworldspawn` `/seed` `/locate` `/say` `/kick` `/ban` `/pardon` `/op` `/deop` `/whitelist` `/save` `/stop` |

Not included: the End, boats and minecarts with chests and the like, lingering potions, blocks of slime that
stick to pistons, riding animals, taming, raids, the ender dragon and the wither, and plugins. Some
creative items can only be held or placed so far.

How creatures behave is written after what is known about the game, not measured against it. They do not push each
other, slimes appear in other chunks than in Minecraft, and villagers do not sleep, farm or gossip. Their prices
do not change with demand, and some of their offers differ from those in Minecraft.

## Running

    ./redback

Start it in the folder that contains `data/`. The first start writes `redback.conf`, which
explains every setting. Stop the server with `stop` in the console or Ctrl+C.

**Open the port (19132) for both TCP and UDP.** Current Bedrock versions connect over NetherNet:
an HTTP request on TCP, then WebRTC on UDP. RakNet, which older servers use, is not supported.
Behind a router, also set `public-address`.

If the game shows "An error has occurred" while joining, look for "could not read packet" in the log of
the server. It says what the game did not understand, which helps a lot in a bug report.

Files it creates:

| | |
|---|---|
| `redback.conf` | the settings |
| `world/world.rbk` | the world, players and containers. Changes are written after three minutes at most, and on stop |
| `operators.txt` `banned.txt` `whitelist.txt` | names, one per line |
| `server.key` | the server's identity. Keep it private and do not lose it: players may be asked again whether they trust the server when it changes |

Only chunks that somebody changed are saved; the others are generated again from the seed. The world
file grows while the server runs and is compacted when it starts, once more than half of it is
outdated. To back it up, stop the server or use `/save`, then copy the folder `world`.
A `world.redback` from an early version is neither read nor changed.

### Who can join

With `online-mode = on`, the default, players must be signed in to a Microsoft account. The server
checks that Microsoft issued the login, that the player signed it, and that the same player opened
the connection, so names and accounts can be trusted and logins cannot be passed on from other
servers. For that it fetches public keys from `authorization.franchise.minecraft-services.net` at the
start and every half an hour. It needs HTTPS to that host (through `https_proxy`, if set), the usual
certificates of the system (package `ca-certificates`) and a clock that is right. The log says when
players can join; until then, or with a wrong clock, everybody is refused.

With `online-mode = off`, **anybody can join under any name, including that of an operator**. Use that
only for tests and in networks you trust. Players may start with an empty inventory after the setting
is changed, because accounts are told apart in another way.

Operators, bans and the whitelist go by name, and players can change theirs at Microsoft. A banned
player who does so can return. Movement is hardly checked for cheating.

## Building

Linux on x86-64 (arm64 may work, but nobody has tried) with Clang 16 or newer, OpenSSL 3 with its headers (`libssl-dev`), and
[Blood](https://github.com/anomalyco/blood). `package.blood` names the version of Blood that is needed, which
`blood` fetches by itself. The network code uses Linux, so on Windows it takes WSL 2.

    blood build --release -o redback

`tests/run.sh` tests the parts by themselves, and servers with simulated players from
[gophertunnel](https://github.com/Sandertv/gophertunnel): every feature, restarts, damaged world
files, forged logins and broken packets. `build/bot load` simulates many players, `build/bot latency` measures how
fast the server answers meanwhile.

### Speed

Measured with simulated players on a cloud machine with 4 shared cores, on generated terrain at a
view distance of 8.

| | |
|---|---|
| Work per tick with 150 players at night, among about 150 creatures, server on two cores | 1.2 to 1.6 ms of the 50 available |
| Until 150 players who come at once are in the game, server on one core | 17 to 22 s, most of it for the simulated players |
| Processor time with 120 players who walk around | about 12 % of one core |
| Memory with 150 players | about 145 MB |
| Generating a chunk with everything in it | about 4.4 ms on one thread |
| Work per tick with 1024 hoppers and a net of 1600 wires that goes on and off, 4 players | about 0.5 ms |

## How it works

One thread runs the game: it waits for the network with epoll, answers what arrives and advances
the world 20 times a second. Other tasks make, load and save
chunks and only exchange messages with it, so the game needs no locks. What everybody should know is encoded and compressed once per tick and
then shared by all connections. Untouched chunks share a single encoded copy.
Like Dragonfly, it announces chunks first and sends their sections when the client asks for them.

| `src/` | |
|---|---|
| `main` `game` `config` `lists` `log` | start and main loop, the state of the game, settings |
| `joining` `playing` `sight` `commands` | what clients send, who sees what, commands |
| `player` `inventory` `items` `containers` `windows` | what a player is and has, items and recipes, chests and furnaces |
| `building` `survival` `tools` `rules` | placing and breaking, health and fights, items with a use of their own, game rules |
| `nature` `growth` `planting` `updates` `weather` `blast` | liquids and falling blocks, what grows, trees, delayed changes, rain and lightning, explosions |
| `life` `habits` `mob` `mobs` `minds` `path` `travel` `homes` `shots` `things` `litter` | creatures: what they are, do and leave behind, how they move and where they appear; what flies and lies around |
| `rides` `trades` | boats, minecarts and rails; villagers with a job |
| `gadgets` `signals` `machines` | the table of redstone blocks, how signals spread, pistons, dispensers, hoppers, brewing and notes |
| `effects` `charms` `table` `beds` `signs` | potions and effects, enchantments and their table, sleeping, texts |
| `stations` `tags` | anvils, grindstones, stonecutters and smithing tables; names, prices and trims of items |
| `realm` `portals` | the dimensions and which heights belong to them, portals |
| `world` `store` `workers` `chunk` `blocks` | chunks in memory, the world file, the tasks beside the game, the packed form, block properties |
| `terrain` `loot` `words` | the generator as a whole, what is in the chests of structures |
| `packets` `welcome` `buf` | outgoing packets, what everybody gets while joining, the wire format |
| `ids` `land/parts` | generated: versions and block numbers, numbers of the parts of structures |

| `src/land/` | |
|---|---|
| `noise` `ground` `aquifer` `surface` `carve` `land` | noise, the shape of the land and its biomes, water in the ground, the top layers, tunnels and canyons |
| `nether` `wilds` | the land of the Nether, what grows and flows on it |
| `plot` `veins` `caves` `trees` `plants` | what is added to the land: ores, the life in caves, trees, small plants and snow |
| `sites` `plan` `kit` `jigsaw` `ruins` | structures: where they stand and how they are put together from templates |
| `stamp` `pen` `beard` | putting their pieces into chunks, drawing them, shaping the ground around them |
| `temples` `mines` `stronghold` `monument` `mansion` `fortress` | those with rules of their own |
| `shelf` | land and plans that several tasks share |

| Other folders | |
|---|---|
| `src/net/` | HTTP signalling, ICE and DTLS peers, data channels, fetching keys |
| `src/crypto/` | OpenSSL, and what is made with it |
| `src/auth/` | checking logins |

### Structures

- Templates, pools and loot tables are those of Java Edition 1.21.4. Villages, outposts, ancient
  cities, trail ruins, trial chambers and mineshafts are put together as in Java Edition. A village,
  a trail ruin, five trial chambers and 30 mineshafts were compared with it and match piece by piece.
  Whether Bedrock Edition picks the same houses for a village is not known.
- In the Nether, 4 fortresses, 8 bastions, 318 fossils and 6 ruined portals were compared with Java
  Edition and match piece by piece. Where they stand follows the rules known for Bedrock Edition.
- Pyramids, temples, huts, strongholds, fortresses and monuments are drawn by code that follows the look of the
  game. The rooms inside monuments are simpler.
- Strongholds further out than the first three are missing.
- Decorated pots cannot be
  opened and suspicious blocks cannot be brushed yet. Nobody lives in the structures yet.

OpenSSL does the cryptography; the rest of the network stack is Blood.

### A new Minecraft version

Update Dragonfly and gophertunnel in `tools/go.mod` and run `go run ./datagen` in `tools/`. It
regenerates `data/` and `src/ids.blood`. Packets whose layout changed have to be adapted by hand.
Worlds hold block numbers of one version, so older ones are refused.

`data/terrain.bin` holds the numbers of the terrain. `go run ./worldgen` in `tools/` makes it from
the game's data files and the biome table of cubiomes; it explains its arguments.

`data/buildings.bin` and `src/land/parts.blood` hold the structures. `go run ./buildgen DATA MAPPING ..`
makes them from `data/minecraft` of Java Edition, as in the `data` branches of
[mcmeta](https://github.com/misode/mcmeta), and a list of what its block states are in Bedrock
Edition. Run it after `./datagen`.

`data/life.bin` and `data/available_actor_identifiers.bin` hold the creatures and how blocks behave.
`go run ./lifegen DATA ../data/life.bin` makes them from the same `data/minecraft` and the table in
`tools/lifegen/mobs.go`.

See [CONTRIBUTING.md](../CONTRIBUTING.md) for how to work on the code.

## Credits

The files in `data/` are generated with [Dragonfly](https://github.com/df-mc/dragonfly) and
gophertunnel (both MIT; for these and others see [THIRD_PARTY.md](../THIRD_PARTY.md)), whose code also served as the reference for the protocol. The biome table comes from
[cubiomes](https://github.com/Cubitect/cubiomes) (MIT), the settings of the noises, the templates of
structures and the loot tables from Minecraft's data files, which belong to Mojang. Not affiliated
with Mojang or Microsoft.
