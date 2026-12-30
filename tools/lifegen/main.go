// Command lifegen produces data/life.bin: how blocks grow, burn and shine, what lives in which biome
// and what every creature is like.
//
// Run it from tools/ after bumping dragonfly: go run ./lifegen <data/minecraft of the Java edition> ../data/life.bin
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	_ "github.com/df-mc/dragonfly/server/world/biome"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func short(s string) string { return strings.TrimPrefix(s, "minecraft:") }

// The kinds of blocks that something happens to. Keep them in step with src/life.blood.
const (
	crop = iota + 1
	stem
	sapling
	cane
	cactus
	grass
	leaves
	farmland
	ice
	snow
	fire
	wart
	kelp
	berry
	cocoa
	copper
	mushroom
	log
	spawner
	tnt
	soil

	ticks = 128 // Added when the kind acts at random moments.
)

// lights are the emitters that Dragonfly does not have.
var lights = map[string]byte{
	"crying_obsidian": 10, "sculk_catalyst": 6, "end_rod": 14, "redstone_torch": 7, "lit_redstone_ore": 9, "respawn_anchor": 0,
	"lit_deepslate_redstone_ore": 9, "magma": 3, "conduit": 15, "ender_chest": 7, "enchanting_table": 7, "cave_vines_body_with_berries": 14,
	"cave_vines_head_with_berries": 14, "ochre_froglight": 15, "verdant_froglight": 15, "pearlescent_froglight": 15, "firefly_bush": 2,
	"glow_lichen": 7, "amethyst_cluster": 5, "large_amethyst_bud": 4, "medium_amethyst_bud": 2, "small_amethyst_bud": 1, "brown_mushroom": 1,
	"portal": 11, "end_portal": 15, "lit_redstone_lamp": 15, "beacon": 15, "sea_lantern": 15, "glowstone": 15, "shroomlight": 15, "lit_pumpkin": 15,
}

// saplings are the trees that grow from saplings, in the order of src/planting.blood.
var saplings = []string{"oak", "spruce", "birch", "jungle", "acacia", "dark_oak", "cherry", "pale_oak"}

// experience is what mining an ore gives.
var experience = map[string][2]byte{
	"coal_ore": {0, 2}, "diamond_ore": {3, 7}, "emerald_ore": {3, 7}, "lapis_ore": {2, 5}, "redstone_ore": {1, 5}, "lit_redstone_ore": {1, 5},
	"quartz_ore": {2, 5}, "nether_gold_ore": {0, 1}, "mob_spawner": {15, 43}, "sculk": {1, 1}, "sculk_catalyst": {5, 5}, "sculk_shrieker": {5, 5}, "sculk_sensor": {5, 5},
}

func integer(v any) int {
	switch v := v.(type) {
	case int32:
		return int(v)
	case uint8:
		return int(v)
	case bool:
		if v {
			return 1
		}
	}
	return 0
}

// top returns the height of what a creature stands on in sixteenths, or 0 when it can walk through.
func top(name string, b world.Block, props map[string]any) (h byte) {
	switch b.(type) {
	case block.Water, block.Lava, block.Air:
		return 0
	}
	if strings.HasSuffix(name, "carpet") {
		return 1
	}
	if name == "snow_layer" {
		return byte(2 * integer(props["height"]))
	}
	if open, ok := props["open_bit"]; ok {
		if integer(open) != 0 {
			return 0
		}
		if strings.HasSuffix(name, "fence_gate") {
			return 24
		}
		if strings.HasSuffix(name, "trapdoor") {
			if integer(props["upside_down_bit"]) != 0 {
				return 16
			}
			return 3
		}
		return 16
	}
	defer func() {
		if recover() != nil {
			h = 16
			if strings.HasSuffix(name, "fence") || strings.HasSuffix(name, "wall") {
				h = 24
			}
		}
	}()
	for _, box := range b.Model().BBox(cube.Pos{}, nil) {
		if box.Min()[0] < 0.7 && box.Max()[0] > 0.3 && box.Min()[2] < 0.7 && box.Max()[2] > 0.3 {
			h = max(h, byte(math.Round(box.Max()[1]*16)))
		}
	}
	return h
}

type words struct {
	out bytes.Buffer
	at  map[string]uint32
}

func (w *words) of(s string) uint32 {
	if s == "" {
		return 0
	}
	if at, ok := w.at[s]; ok {
		return at
	}
	at := uint32(w.out.Len())
	w.at[s] = at
	w.out.WriteByte(byte(len(s)))
	w.out.WriteString(s)
	return at
}

func blocks() []byte {
	br := world.DefaultBlockRegistry
	var out bytes.Buffer
	for rid := range uint32(br.BlockCount()) {
		b, _ := br.BlockByRuntimeID(rid)
		full, props, _ := br.RuntimeIDToState(rid)
		name := short(full)
		var kind, param, encourage, burn, light, low, high byte
		var next uint16
		state := func(name string, props map[string]any) uint16 {
			v, ok := br.StateToRuntimeID("minecraft:"+name, props)
			if !ok {
				panic(fmt.Sprint("no state ", name, props))
			}
			return uint16(v)
		}
		with := func(key string, v any) uint16 {
			m := map[string]any{}
			for k, p := range props {
				m[k] = p
			}
			switch old := props[key].(type) { // Give it the type that the property has.
			case bool:
				v = integer(v) != 0
			case uint8:
				v = uint8(integer(v))
			case nil:
				panic(fmt.Sprint(name, " has no ", key, old))
			}
			m[key] = v
			return state(name, m)
		}
		// aged fills in what ages up to an age in steps of one.
		aged := func(k byte, key string, last int) {
			age := integer(props[key])
			kind, param = k, byte(age)
			if age < last {
				kind |= ticks
				next = with(key, int32(age+1))
			}
		}
		switch {
		case name == "wheat" || name == "carrots" || name == "potatoes" || name == "beetroot":
			aged(crop, "growth", 7)
		case name == "melon_stem" || name == "pumpkin_stem":
			aged(stem, "growth", 7)
			if param == 7 {
				kind |= ticks
				next = state("melon_block", nil)
				if name == "pumpkin_stem" {
					next = state("pumpkin", map[string]any{"minecraft:cardinal_direction": "south"})
				}
			}
		case strings.HasSuffix(name, "_sapling") && props["age_bit"] != nil && name != "bamboo_sapling":
			// The age, and above it the kind of tree.
			kind, next = sapling|ticks, with("age_bit", uint8(1))
			param = byte(integer(props["age_bit"])) | byte(slices.Index(saplings, strings.TrimSuffix(name, "_sapling"))+1)<<1
		case name == "reeds":
			kind, param, next = cane|ticks, byte(integer(props["age"])), with("age", int32((integer(props["age"])+1)%16))
		case name == "cactus":
			kind, param, next = cactus|ticks, byte(integer(props["age"])), with("age", int32((integer(props["age"])+1)%16))
		case name == "grass_block" || name == "mycelium":
			kind, next = grass|ticks, state("dirt", nil)
		case name == "crimson_nylium" || name == "warped_nylium":
			kind, param, next = grass|ticks, 1, state("netherrack", nil)
		case strings.Contains(name, "leaves") && props["persistent_bit"] != nil:
			if integer(props["persistent_bit"]) == 0 {
				kind, param = leaves, byte(integer(props["update_bit"]))
				if param != 0 {
					kind |= ticks
				}
				next = with("update_bit", uint8(1-integer(props["update_bit"])))
			}
		case name == "farmland":
			kind, param = farmland|ticks, byte(integer(props["moisturized_amount"]))
			next = state("dirt", nil)
			if param > 0 {
				next = with("moisturized_amount", int32(param-1))
			}
		case name == "ice":
			kind = ice | ticks
		case name == "snow_layer":
			kind, param = snow|ticks, byte(integer(props["height"]))
			if param < 7 {
				next = with("height", int32(param+1))
			}
		case name == "fire":
			kind, param = fire, byte(integer(props["age"]))
			next = with("age", int32(min(param+1, 15)))
			if param > 0 { // Whoever restarts the server must not make it burn forever.
				kind |= ticks
			}
		case name == "nether_wart":
			aged(wart, "age", 3)
		case name == "kelp":
			aged(kelp, "kelp_age", 25)
		case name == "sweet_berry_bush":
			aged(berry, "growth", 3)
		case name == "cocoa":
			aged(cocoa, "age", 2)
		case name == "brown_mushroom" || name == "red_mushroom":
			kind = mushroom | ticks
		case strings.HasSuffix(name, "_log") || strings.HasSuffix(name, "_wood") || strings.HasSuffix(name, "_stem") || strings.HasSuffix(name, "_hyphae"):
			kind = log
		case name == "mob_spawner":
			kind = spawner
		case name == "tnt":
			kind = tnt
		case name == "dirt" || name == "grass_path":
			kind, next = soil, state("farmland", map[string]any{"moisturized_amount": int32(0)})
		case name == "coarse_dirt" || name == "dirt_with_roots":
			kind, next = soil, state("dirt", nil)
		case strings.Contains(name, "copper") && !strings.HasPrefix(name, "waxed") && !strings.HasPrefix(name, "oxidized") && !strings.Contains(name, "ore") && !strings.Contains(name, "raw"):
			older := "exposed_" + name
			if name == "copper_block" {
				older = "exposed_copper"
			}
			if rest, ok := strings.CutPrefix(name, "exposed_"); ok {
				older, param = "weathered_"+rest, 1
			} else if rest, ok := strings.CutPrefix(name, "weathered_"); ok {
				older, param = "oxidized_"+rest, 2
			}
			if v, ok := br.StateToRuntimeID("minecraft:"+older, props); ok && !strings.Contains(name, "chest") && !strings.Contains(name, "statue") {
				kind, next = copper|ticks, uint16(v)
			}
		}
		if f, ok := b.(block.Flammable); ok {
			i := f.FlammabilityInfo()
			encourage, burn = byte(min(i.Encouragement, 255)), byte(min(i.Flammability, 255))
		}
		if l, ok := b.(block.LightEmitter); ok {
			light = l.LightEmissionLevel()
		} else {
			light = lights[name]
		}
		if xp, ok := experience[strings.TrimPrefix(name, "deepslate_")]; ok {
			low, high = xp[0], xp[1]
		}
		resist := 30.0
		if i, ok := b.(block.Breakable); ok {
			resist = i.BreakInfo().BlastResistance * 10
		}
		switch b.(type) {
		case block.Bedrock, block.Barrier, block.InvisibleBedrock, block.EndPortal, block.EndPortalFrame, block.Portal:
			resist = 65535
		case block.Water, block.Lava:
			resist = 5000
		case block.Air:
			resist = 0
		}
		out.Write([]byte{kind, param, byte(next), byte(next >> 8), encourage, burn, light, low, high, top(name, b, props)})
		check(binary.Write(&out, binary.LittleEndian, uint16(min(resist, 65535))))
	}
	return out.Bytes()
}

// biomes maps those biomes of Java whose names are different in Bedrock.
var biomes = map[string]string{
	"windswept_hills": "extreme_hills", "swamp": "swampland", "nether_wastes": "hell", "snowy_plains": "ice_plains", "mushroom_fields": "mushroom_island",
	"sparse_jungle": "jungle_edge", "stony_shore": "stone_beach", "snowy_beach": "cold_beach", "dark_forest": "roofed_forest", "snowy_taiga": "cold_taiga",
	"old_growth_pine_taiga": "mega_taiga", "windswept_forest": "extreme_hills_plus_trees", "badlands": "mesa", "wooded_badlands": "mesa_plateau_stone",
	"windswept_gravelly_hills": "extreme_hills_mutated", "ice_spikes": "ice_plains_spikes", "old_growth_birch_forest": "birch_forest_mutated",
	"old_growth_spruce_taiga": "redwood_taiga_mutated", "windswept_savanna": "savanna_mutated", "eroded_badlands": "mesa_bryce",
	"soul_sand_valley": "soulsand_valley",
}

func main() {
	java := os.Args[1]
	br := world.DefaultBlockRegistry
	br.Finalize()
	names := &words{at: map[string]uint32{}}
	names.out.WriteByte(0)
	put := func(out *bytes.Buffer, v ...any) {
		for _, v := range v {
			check(binary.Write(out, binary.LittleEndian, v))
		}
	}

	var creatures, drops bytes.Buffer
	count := 0
	for _, m := range mobs {
		first := count
		for _, d := range lootOf(java, m) {
			put(&drops, names.of(d.item), d.min, d.max, d.chance, d.flags, names.of(d.cooked))
			count++
		}
		put(&creatures, names.of(m.name), m.width, m.height, m.health, m.speed, m.damage, m.category, m.mind, m.flags, m.xpMin, m.xpMax, uint16(0))
		for i := range 3 {
			f := ""
			if i < len(m.food) {
				f = m.food[i]
			}
			put(&creatures, names.of(f))
		}
		put(&creatures, uint16(first), uint16(count-first), names.of(m.holds), names.of(m.java), uint32(0), uint32(0))
	}
	if creatures.Len() != len(mobs)*64 {
		panic(fmt.Sprint("a creature takes ", creatures.Len()/len(mobs), " bytes"))
	}

	var table, spawns bytes.Buffer
	records := make([][]byte, 256)
	total := 0
	files, err := filepath.Glob(filepath.Join(java, "worldgen/biome/*.json"))
	check(err)
	slices.Sort(files)
	byName := map[string]world.Biome{}
	for _, b := range world.Biomes() {
		byName[b.String()] = b
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		if n, ok := biomes[name]; ok {
			name = n
		}
		b, ok := byName[name]
		if !ok || b.EncodeBiome() > 255 {
			fmt.Println("not in Bedrock:", name)
			continue
		}
		raw, err := os.ReadFile(f)
		check(err)
		var biome struct {
			Rain     bool    `json:"has_precipitation"`
			Warmth   float64 `json:"temperature"`
			Rainfall float64 `json:"downfall"`
			Chance   float64 `json:"creature_spawn_probability"`
			Spawners map[string][]struct {
				Type     string
				Weight   uint16
				Min, Max uint8
				MinCount uint8 `json:"minCount"`
				MaxCount uint8 `json:"maxCount"`
			}
		}
		biome.Chance = 0.1
		check(json.Unmarshal(raw, &biome))
		first := total
		for _, category := range []string{"monster", "creature", "ambient", "axolotls", "underground_water_creature", "water_creature", "water_ambient"} {
			for _, s := range biome.Spawners[category] {
				i := slices.IndexFunc(mobs, func(m mob) bool { return m.java == short(s.Type) })
				if i < 0 {
					fmt.Println("no creature", s.Type)
					continue
				}
				put(&spawns, mobs[i].category, uint8(i), s.Weight, s.MinCount, s.MaxCount, uint16(0))
				total++
			}
		}
		flags := uint8(0)
		if biome.Rain {
			flags |= 1
		}
		if biome.Rainfall > 0.85 {
			flags |= 2
		}
		var rec bytes.Buffer
		put(&rec, flags, uint8(total-first), uint16(first), int16(math.Round(biome.Warmth*100)), uint8(math.Round(biome.Chance*100)), uint8(0))
		records[b.EncodeBiome()] = rec.Bytes()
	}
	for _, r := range records {
		if r == nil {
			r = []byte{1, 0, 0, 0, 80, 0, 10, 0}
		}
		table.Write(r)
	}

	states := blocks()
	head := []uint32{uint32(br.BlockCount())}
	at := 64
	parts := [][]byte{states, table.Bytes(), spawns.Bytes(), creatures.Bytes(), drops.Bytes(), names.out.Bytes()}
	for i := range parts {
		for len(parts[i])%4 != 0 {
			parts[i] = append(parts[i], 0)
		}
		head = append(head, uint32(at))
		at += len(parts[i])
	}
	head = append(head, uint32(len(mobs)))
	// The stems of melons and pumpkins that hold a fruit to the north, south, west and east.
	for _, name := range []string{"melon_stem", "pumpkin_stem"} {
		var v [4]uint32
		for side := range v {
			rid, ok := br.StateToRuntimeID("minecraft:"+name, map[string]any{"growth": int32(7), "facing_direction": int32(side + 2)})
			if !ok {
				panic("no " + name)
			}
			v[side] = rid
		}
		head = append(head, v[0]|v[1]<<16, v[2]|v[3]<<16)
	}
	wet, ok := br.StateToRuntimeID("minecraft:farmland", map[string]any{"moisturized_amount": int32(7)})
	if !ok {
		panic("no wet farmland")
	}
	head = append(head, wet)
	var all bytes.Buffer
	put(&all, head)
	all.Write(make([]byte, 64-all.Len()))
	for _, p := range parts {
		all.Write(p)
	}
	check(os.WriteFile(os.Args[2], all.Bytes(), 0o644))
	check(os.WriteFile(filepath.Join(filepath.Dir(os.Args[2]), "available_actor_identifiers.bin"), identifiers(), 0o644))
	fmt.Println("wrote", all.Len(), "bytes,", len(mobs), "creatures,", total, "entries in biomes,", count, "drops")
}

// identifiers encodes the packet with the names of all entities. Clients ignore those that it leaves out.
func identifiers() []byte {
	names := []string{"xp_orb", "item", "tnt", "lightning_bolt", "arrow", "small_fireball", "fireball", "snowball", "egg", "ender_pearl",
		"splash_potion", "lingering_potion", "xp_bottle", "falling_block", "ender_crystal", "fireworks_rocket"}
	for _, m := range mobs {
		names = append(names, m.name)
	}
	list := make([]map[string]any, 0, len(names))
	for _, n := range names {
		list = append(list, map[string]any{"id": "minecraft:" + n})
	}
	data, err := nbt.Marshal(map[string]any{"idlist": list})
	check(err)
	return data
}
