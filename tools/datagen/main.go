// Command datagen produces the version-specific data files in data/ and src/ids.blood.
//
// Large registry packets (items, creative inventory, biomes, ...) are identical for every
// player, so RedBack ships them pre-encoded. They are captured from a throwaway Dragonfly
// server, which guarantees that they match the protocol version of the linked gophertunnel.
//
// Run it from tools/ after bumping gophertunnel and dragonfly: go run ./datagen
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/df-mc/dragonfly/server"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const addr = "127.0.0.1:19199"

// captured lists the packets that are stored verbatim, body only.
var captured = map[uint32]string{
	packet.IDResourcePackStack:   "resource_pack_stack",
	packet.IDJigsawStructureData: "jigsaw_structure_data",
	packet.IDVoxelShapes:         "voxel_shapes",
	packet.IDItemRegistry:        "item_registry",
	packet.IDBiomeDefinitionList: "biome_definition_list",
	packet.IDCreativeContent:     "creative_content",
	packet.IDCraftingData:        "crafting_data",
	packet.IDTrimData:            "trim_data",
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	root := ".."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	data := filepath.Join(root, "data")
	check(os.MkdirAll(data, 0o755))

	bodies := capture()
	for id, name := range captured {
		body, ok := bodies[id]
		if !ok {
			panic("packet was never sent: " + name)
		}
		check(os.WriteFile(filepath.Join(data, name+".bin"), body, 0o644))
		fmt.Printf("%-32s %7d bytes\n", name, len(body))
	}
	check(os.WriteFile(filepath.Join(data, "available_commands.bin"), commands(), 0o644))
	check(os.WriteFile(filepath.Join(data, "block_definitions.bin"), definitions(), 0o644))
	items := newItemTable()
	// The first round numbers what blocks, recipes and furnaces add. What Dragonfly does not have
	// comes after that, and then the tables are made with all of it.
	blocks(items)
	recipes(items)
	itemRecords(items)
	check(os.WriteFile(filepath.Join(data, "creative_content.bin"), complete(items, bodies[packet.IDCreativeContent]), 0o644))
	states, crafting := blocks(items), recipes(items)
	check(os.WriteFile(filepath.Join(data, "blocks.bin"), states, 0o644))
	check(os.WriteFile(filepath.Join(data, "recipes.bin"), crafting, 0o644))
	check(os.WriteFile(filepath.Join(data, "items.bin"), itemRecords(items), 0o644))
	check(os.WriteFile(filepath.Join(data, "placement.bin"), placement(items), 0o644))
	check(os.WriteFile(filepath.Join(data, "gadgets.bin"), gadgets(), 0o644))
	check(os.WriteFile(filepath.Join(data, "brewing.bin"), brewing(items), 0o644))
	check(os.WriteFile(filepath.Join(root, "src", "ids.blood"), []byte(ids()), 0o644))
}

// capture joins a Dragonfly server and returns the largest body seen for every wanted packet.
func capture() map[uint32][]byte {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	dir, err := os.MkdirTemp("", "redback-datagen")
	check(err)
	defer os.RemoveAll(dir)
	uc := server.DefaultConfig()
	uc.Network.Address = addr
	uc.Server.AuthEnabled = false
	uc.Network.NetherNet.KeyFile = ""
	uc.Network.NetherNet.UDPPorts = ""
	uc.World.Folder = filepath.Join(dir, "world")
	uc.Players.Folder = filepath.Join(dir, "players")
	uc.Resources.Folder = filepath.Join(dir, "resources")
	conf, err := uc.Config(log)
	check(err)
	srv := conf.New()
	lostRecipes() // Needs the blocks that the server has set up by now.
	srv.Listen()
	go func() {
		for range srv.Accept() {
		}
	}()

	var mu sync.Mutex
	out := map[uint32][]byte{}
	dialer := minecraft.Dialer{
		IdentityData: login.IdentityData{DisplayName: "datagen", Identity: uuid.NewString()},
		PacketFunc: func(h packet.Header, payload []byte, _, _ net.Addr) {
			mu.Lock()
			defer mu.Unlock()
			if _, ok := captured[h.PacketID]; ok && len(payload) >= len(out[h.PacketID]) {
				out[h.PacketID] = bytes.Clone(payload)
			}
		},
	}
	var conn *minecraft.Conn
	for range 20 { // The server starts listening asynchronously.
		if conn, err = dialer.DialContextNetwork(context.Background(), minecraft.NetherNet{Log: log}, "http://"+addr); err == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	check(err)
	check(conn.DoSpawn())
	time.Sleep(2 * time.Second)
	_ = conn.Close()
	_ = srv.Close()
	mu.Lock()
	defer mu.Unlock()
	return out
}

// commands encodes the AvailableCommands packet. Keep it in step with src/commands.blood.
func commands() []byte {
	const (
		intArg    = protocol.CommandArgValid | protocol.CommandArgTypeInt
		target    = protocol.CommandArgValid | protocol.CommandArgTypeTarget
		rawText   = protocol.CommandArgValid | protocol.CommandArgTypeString
		message   = protocol.CommandArgValid | protocol.CommandArgTypeRawText
		noAliases = 0xffffffff
	)
	position := protocol.CommandArgValid | uint32(protocol.CommandArgTypePosition)
	param := func(name string, t uint32, optional bool) protocol.CommandParameter {
		return protocol.CommandParameter{Name: name, Type: t, Optional: optional}
	}
	list := func(p ...protocol.CommandParameter) []protocol.CommandParameter { return p }
	cmd := func(name, description string, overloads ...[]protocol.CommandParameter) protocol.Command {
		c := protocol.Command{Name: name, Description: description, AliasesOffset: noAliases}
		if len(overloads) == 0 {
			overloads = append(overloads, nil)
		}
		for _, o := range overloads {
			c.Overloads = append(c.Overloads, protocol.CommandOverload{Parameters: o})
		}
		return c
	}
	pk := &packet.AvailableCommands{Commands: []protocol.Command{
		cmd("help", "Shows the available commands."),
		cmd("list", "Lists the players that are online."),
		cmd("msg", "Writes to one player.", list(param("player", target, false), param("message", message, false))),
		cmd("spawn", "Brings you back to the start."),
		cmd("tps", "Shows how the server is performing."),
		cmd("tp", "Teleports a player.",
			list(param("destination", position, false)), list(param("destination", target, false)),
			list(param("player", target, false), param("destination", position, false)),
			list(param("player", target, false), param("destination", target, false))),
		cmd("gamemode", "Changes a game mode.",
			list(param("mode", rawText, false), param("player", target, true)), list(param("mode", intArg, false), param("player", target, true))),
		cmd("give", "Gives items to a player.", list(param("player", target, false), param("item", rawText, false), param("count", intArg, true))),
		cmd("clear", "Removes all items of a player.", list(param("player", target, true))),
		cmd("heal", "Heals a player.", list(param("player", target, true))),
		cmd("kill", "Kills a player.", list(param("player", target, true))),
		cmd("time", "Changes the time of day.",
			list(param("action", rawText, false), param("time", rawText, false)), list(param("action", rawText, false), param("ticks", intArg, false))),
		cmd("weather", "Changes the weather.", list(param("weather", rawText, false), param("seconds", intArg, true))),
		cmd("gamerule", "Shows or changes a game rule.", list(param("rule", rawText, true), param("value", rawText, true)), list(param("rule", rawText, false), param("value", intArg, false))),
		cmd("xp", "Gives experience to a player.", list(param("points", intArg, false), param("player", target, true)), list(param("levels", rawText, false), param("player", target, true))),
		cmd("summon", "Puts a creature into the world.", list(param("creature", rawText, false), param("position", position, true))),
		cmd("setblock", "Changes a block.", list(param("position", position, false), param("block", rawText, false))),
		cmd("fill", "Fills a box with a block.", list(param("from", position, false), param("to", position, false), param("block", rawText, false))),
		cmd("title", "Shows a player a line in large letters.", list(param("player", target, false), param("text", message, false))),
		cmd("effect", "Puts an effect on a player.", list(param("player", target, false), param("effect", rawText, false), param("seconds", intArg, true), param("strength", intArg, true))),
		cmd("enchant", "Enchants what a player holds.", list(param("player", target, false), param("enchantment", rawText, false), param("level", intArg, true))),
		cmd("setworldspawn", "Makes this the place where players start."),
		cmd("dimension", "Brings a player to another dimension.", list(param("dimension", rawText, false), param("player", target, true))),
		cmd("seed", "Shows what the world is made from."),
		cmd("locate", "Finds a building.", list(param("structure", rawText, false))),
		cmd("say", "Says something to everyone.", list(param("message", message, false))),
		cmd("kick", "Sends a player away.", list(param("player", target, false), param("reason", message, true))),
		cmd("ban", "Keeps a player out.", list(param("player", target, false))),
		cmd("pardon", "Lets a banned player join again.", list(param("player", rawText, false))),
		cmd("op", "Makes a player an operator.", list(param("player", target, false))),
		cmd("deop", "Takes the rights of an operator.", list(param("player", target, false))),
		cmd("whitelist", "Decides who may join.", list(param("action", rawText, false), param("player", rawText, true))),
		cmd("save", "Writes the world to the disk."),
		cmd("stop", "Stops the server."),
	}}
	return encode(pk)
}

// definitions encodes the vanilla blocks that a client only knows after the server has described them,
// as they appear in the StartGame packet. The client numbers its block states over these and its own
// blocks together, so without them nearly every number means another block to it.
func definitions() []byte {
	var buf bytes.Buffer
	var blocks []protocol.BlockEntry
	for _, b := range world.DataDrivenBlocks() {
		blocks = append(blocks, protocol.BlockEntry{Name: b.Name, Properties: b.Components})
	}
	protocol.Slice(protocol.NewWriter(&buf, 0), &blocks)
	return buf.Bytes()
}

func encode(pk packet.Packet) []byte {
	var buf bytes.Buffer
	pk.Marshal(protocol.NewWriter(&buf, 0))
	return buf.Bytes()
}

// Placement kinds. Keep them in step with src/items.blood.
const (
	kindPillar    = 1 // variants: x, y, z axis
	kindCardinal  = 2 // variants: south, west, north, east
	kindStairs    = 3 // variants: weirdo_direction 0-3, then the same upside down
	kindSlab      = 4 // variants: bottom, top, double
	kindFace      = 5 // variants: by the clicked face; impossible ones are 0xFFFFFFFF
	kindDoorway   = 6 // variants: south, west, north, east
	kindTurn      = 7 // variants: south, west, north, east
	kindTrapdoor  = 8 // variants: by turn, then the same upside down
	variantFields = 8
)

// placement lists, for each block an item places that depends on how it is placed, the block state
// to use per orientation: u32 count, then count * (u32 block, u32 kind, 8 * u32 variant).
func placement(items *itemTable) []byte {
	br := world.DefaultBlockRegistry

	find := func(rid uint32, set map[string]any) (uint32, bool) {
		name, props, _ := br.RuntimeIDToState(rid)
		m := map[string]any{}
		for k, v := range props {
			m[k] = v
		}
		for k, v := range set {
			old, ok := m[k]
			if !ok {
				return 0, false
			}
			switch old.(type) { // Registry properties are typed, so convert to the type in use.
			case uint8:
				m[k] = uint8(v.(int))
			case int32:
				m[k] = int32(v.(int))
			case bool:
				m[k] = v.(int) != 0
			default:
				m[k] = v
			}
		}
		return br.StateToRuntimeID(name, m)
	}
	kinds := []struct {
		kind uint32
		sets []map[string]any
	}{
		{kindStairs, []map[string]any{
			{"weirdo_direction": 0, "upside_down_bit": 0}, {"weirdo_direction": 1, "upside_down_bit": 0},
			{"weirdo_direction": 2, "upside_down_bit": 0}, {"weirdo_direction": 3, "upside_down_bit": 0},
			{"weirdo_direction": 0, "upside_down_bit": 1}, {"weirdo_direction": 1, "upside_down_bit": 1},
			{"weirdo_direction": 2, "upside_down_bit": 1}, {"weirdo_direction": 3, "upside_down_bit": 1},
		}},
		{kindSlab, []map[string]any{{"minecraft:vertical_half": "bottom"}, {"minecraft:vertical_half": "top"}}},
		{kindPillar, []map[string]any{{"pillar_axis": "x"}, {"pillar_axis": "y"}, {"pillar_axis": "z"}}},
		{kindCardinal, []map[string]any{
			{"minecraft:cardinal_direction": "south"}, {"minecraft:cardinal_direction": "west"},
			{"minecraft:cardinal_direction": "north"}, {"minecraft:cardinal_direction": "east"},
		}},
		{kindTrapdoor, []map[string]any{
			{"direction": 3, "upside_down_bit": 0}, {"direction": 0, "upside_down_bit": 0},
			{"direction": 2, "upside_down_bit": 0}, {"direction": 1, "upside_down_bit": 0},
			{"direction": 3, "upside_down_bit": 1}, {"direction": 0, "upside_down_bit": 1},
			{"direction": 2, "upside_down_bit": 1}, {"direction": 1, "upside_down_bit": 1},
		}},
		{kindTurn, []map[string]any{ // Beds
			{"direction": 0, "head_piece_bit": 0}, {"direction": 1, "head_piece_bit": 0},
			{"direction": 2, "head_piece_bit": 0}, {"direction": 3, "head_piece_bit": 0},
		}},
		{kindFace, []map[string]any{nil,
			{"torch_facing_direction": "top"}, {"torch_facing_direction": "south"}, {"torch_facing_direction": "north"},
			{"torch_facing_direction": "east"}, {"torch_facing_direction": "west"},
		}},
		{kindFace, []map[string]any{
			{"lever_direction": "down_east_west"}, {"lever_direction": "up_east_west"}, {"lever_direction": "north"},
			{"lever_direction": "south"}, {"lever_direction": "west"}, {"lever_direction": "east"},
		}},
		{kindFace, []map[string]any{
			{"facing_direction": 0}, {"facing_direction": 1}, {"facing_direction": 2},
			{"facing_direction": 3}, {"facing_direction": 4}, {"facing_direction": 5},
		}},
	}

	var out bytes.Buffer
	count, seen, perKind := uint32(0), map[uint32]bool{}, map[uint32]int{}
	for _, s := range items.stacks {
		rid := blockOf(s.Item())
		if rid == 0 || seen[rid] {
			continue
		}
		seen[rid] = true
	next:
		for _, k := range kinds {
			variants := [variantFields]uint32{}
			kind := k.kind
			name, props, _ := br.RuntimeIDToState(rid)
			if _, door := props["door_hinge_bit"]; door && kind == kindCardinal {
				kind = kindDoorway
			} else if strings.HasSuffix(name, "fence_gate") && kind == kindCardinal {
				kind = kindTurn
			} else if name == "minecraft:ladder" && kind == kindFace {
				k.sets = slices.Clone(k.sets)
				k.sets[0], k.sets[1] = nil, nil
			} else if kind == kindSlab {
				if v, ok := br.StateToRuntimeID(strings.Replace(name, "_slab", "_double_slab", 1), props); ok {
					variants[2] = v
				}
			}
			for i, set := range k.sets {
				if set == nil {
					variants[i] = 0xffffffff
					continue
				}
				v, ok := find(rid, set)
				if !ok {
					continue next
				}
				variants[i] = v
			}
			check(binary.Write(&out, binary.LittleEndian, []uint32{rid, kind}))
			check(binary.Write(&out, binary.LittleEndian, variants))
			count++
			perKind[kind]++
			break
		}
	}
	fmt.Println("creative blocks:", len(seen), "with orientation:", count, perKind)
	return append(binary.LittleEndian.AppendUint32(nil, count), out.Bytes()...)
}

// named lists the blocks that the code mentions; the first state of each is the usual one.
var named = strings.Fields(`air bedrock dirt grass_block stone deepslate water flowing_water lava flowing_lava sand
	red_sand sandstone red_sandstone gravel clay snow_layer snow ice packed_ice powder_snow podzol coarse_dirt mycelium
	granite diorite andesite tuff calcite obsidian cobblestone mossy_cobblestone hardened_clay orange_terracotta
	yellow_terracotta coal_ore iron_ore copper_ore gold_ore redstone_ore lapis_ore diamond_ore emerald_ore
	deepslate_coal_ore deepslate_iron_ore deepslate_copper_ore deepslate_gold_ore deepslate_redstone_ore
	deepslate_lapis_ore deepslate_diamond_ore deepslate_emerald_ore oak_log birch_log spruce_log jungle_log acacia_log
	dark_oak_log cherry_log oak_leaves birch_leaves spruce_leaves jungle_leaves acacia_leaves dark_oak_leaves
	cherry_leaves short_grass fern dandelion poppy azure_bluet oxeye_daisy cornflower allium blue_orchid red_tulip
	lily_of_the_valley pink_petals deadbush cactus reeds waterlily brown_mushroom red_mushroom pumpkin melon_block
	seagrass tall_grass large_fern glow_lichen farmland wooden_door wheat
	white_terracotta brown_terracotta red_terracotta light_gray_terracotta mud raw_iron_block raw_copper_block
	moss_block moss_carpet azalea flowering_azalea azalea_leaves azalea_leaves_flowered hanging_roots dirt_with_roots
	spore_blossom cave_vines cave_vines_body_with_berries dripstone_block pointed_dripstone big_dripleaf
	small_dripleaf_block sculk sculk_vein sculk_sensor sculk_shrieker sculk_catalyst amethyst_block budding_amethyst
	amethyst_cluster smooth_basalt kelp vine bamboo cocoa sweet_berry_bush mangrove_log mangrove_leaves mangrove_roots
	muddy_mangrove_roots pale_oak_log pale_oak_leaves pale_moss_block pale_hanging_moss pale_moss_carpet
	closed_eyeblossom brown_mushroom_block red_mushroom_block mushroom_stem white_tulip orange_tulip pink_tulip
	sunflower lilac rose_bush peony tube_coral_block brain_coral_block bubble_coral_block fire_coral_block
	horn_coral_block tube_coral brain_coral bubble_coral fire_coral horn_coral sea_pickle magma blue_ice infested_stone
	infested_deepslate leaf_litter wildflowers bush firefly_bush short_dry_grass tall_dry_grass web mob_spawner chest
	oak_planks oak_fence rail cactus_flower
	netherrack basalt blackstone soul_sand soul_soil crimson_nylium warped_nylium nether_wart_block
	warped_wart_block glowstone shroomlight crimson_stem warped_stem crimson_fungus warped_fungus crimson_roots
	warped_roots nether_sprouts weeping_vines twisting_vines fire soul_fire quartz_ore nether_gold_ore
	ancient_debris portal nether_brick nether_brick_fence nether_brick_stairs nether_wart bone_block`)

type state struct {
	name  string
	props map[string]any
}

// states names further states that the terrain uses.
var states = func() []struct {
	name, block string
	props       map[string]any
} {
	type p = map[string]any
	type s = struct {
		name, block string
		props       map[string]any
	}
	list := []s{
		{"LEAF_HEAD", "big_dripleaf", p{"big_dripleaf_head": 1, "big_dripleaf_tilt": "none"}},
		{"LEAF_STEM", "big_dripleaf", p{"big_dripleaf_head": 0, "big_dripleaf_tilt": "none"}},
		{"BAMBOO", "bamboo", p{"bamboo_leaf_size": "no_leaves", "bamboo_stalk_thickness": "thick", "age_bit": 0}},
		{"BAMBOO_SMALL", "bamboo", p{"bamboo_leaf_size": "small_leaves", "bamboo_stalk_thickness": "thick", "age_bit": 0}},
		{"BAMBOO_LARGE", "bamboo", p{"bamboo_leaf_size": "large_leaves", "bamboo_stalk_thickness": "thick", "age_bit": 0}},
		{"BROWN_CAP", "brown_mushroom_block", p{"huge_mushroom_bits": 14}},
		{"RED_CAP", "red_mushroom_block", p{"huge_mushroom_bits": 14}},
		{"STEM", "mushroom_stem", p{"huge_mushroom_bits": 15}},
		{"BERRIES", "sweet_berry_bush", p{"growth": 3}},
		{"LAVA_NEXT", "flowing_lava", p{"liquid_depth": 2}},
		{"LAVA_FALL", "flowing_lava", p{"liquid_depth": 8}},
		{"PORTAL_X", "portal", p{"portal_axis": "x"}},
		{"PORTAL_Z", "portal", p{"portal_axis": "z"}},
		{"AMETHYST_UP", "amethyst_cluster", p{"minecraft:block_face": "up"}},
	}
	for i, t := range []string{"tip", "frustum", "middle", "base"} {
		list = append(list, s{fmt.Sprintf("STALACTITE_%d", i), "pointed_dripstone", p{"dripstone_thickness": t, "hanging": 1}},
			s{fmt.Sprintf("STALAGMITE_%d", i), "pointed_dripstone", p{"dripstone_thickness": t, "hanging": 0}})
	}
	// The sides a flat plant grows on, in the order down, up, north, south, west, east.
	for i, bit := range []int{1, 2, 16, 4, 8, 32} {
		list = append(list, s{fmt.Sprintf("LICHEN_%d", i), "glow_lichen", p{"multi_face_direction_bits": bit}},
			s{fmt.Sprintf("SCULK_VEIN_%d", i), "sculk_vein", p{"multi_face_direction_bits": bit}})
	}
	for i, bit := range []int{4, 1, 2, 8} {
		list = append(list, s{fmt.Sprintf("VINE_%d", i+2), "vine", p{"vine_direction_bits": bit}})
	}
	return list
}()

// ids renders src/ids.blood.
func ids() string {
	br := world.DefaultBlockRegistry
	names := map[string]uint32{} // The state with the lowest number, except for logs, which stand.
	var all []state
	total := uint32(0)
	for ; ; total++ {
		name, props, ok := br.RuntimeIDToState(total)
		if !ok {
			break
		}
		all = append(all, state{name, props})
		if _, dup := names[name]; !dup || props["pillar_axis"] == "y" {
			names[name] = total
		}
	}
	var b strings.Builder
	b.WriteString("/// Generated by tools/datagen. Do not edit.\nnamespace redback\n\n")
	fmt.Fprintf(&b, "pub const PROTOCOL_VERSION: u32 = %d\n", protocol.CurrentProtocol)
	fmt.Fprintf(&b, "pub const GAME_VERSION: str = %q\n\n", protocol.CurrentVersion)
	fmt.Fprintf(&b, "/// The number of block states; valid block runtime IDs are below it.\npub const BLOCK_STATES: u32 = %d\n\n", total)
	sort.Strings(named)
	for _, n := range named {
		rid, ok := names["minecraft:"+n]
		if !ok {
			panic("unknown block " + n)
		}
		fmt.Fprintf(&b, "pub const BLOCK_%s: u16 = %d\n", strings.ToUpper(n), rid)
	}
	for _, v := range states {
		rid := slices.IndexFunc(all, func(x state) bool {
			if x.name != "minecraft:"+v.block {
				return false
			}
			for k, want := range v.props {
				if fmt.Sprint(x.props[k]) != fmt.Sprint(want) {
					return false
				}
			}
			return true
		})
		if rid < 0 {
			panic("unknown state " + v.name)
		}
		fmt.Fprintf(&b, "pub const STATE_%s: u16 = %d\n", v.name, rid)
	}
	b.WriteString("\n/// The names of block entities, in the order of their numbers in data/blocks.bin from 1 on.\npub const ENTITY_NAMES: [str; " + strconv.Itoa(len(entityNames)) + "] = [\n")
	for _, n := range entityNames {
		fmt.Fprintf(&b, "    %q,\n", n)
	}
	b.WriteString("]\n")
	return b.String()
}
