// Command worldgen writes data/terrain.bin: the numbers that shape the land of the game.
//
//	worldgen DATA CUBIOMES OUT
//
// DATA is the folder data/minecraft of the game's data for version 1.21.4, as published at
// https://github.com/misode/mcmeta (tag 1.21.4-data), and CUBIOMES a checkout of
// https://github.com/Cubitect/cubiomes, whose table of biomes is used.
package main

import (
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/df-mc/dragonfly/server/world"
	_ "github.com/df-mc/dragonfly/server/world/biome"
)

// noises lists the noises in the order of the constants in src/land/noise.blood.
var noises = strings.Fields(`temperature vegetation continentalness erosion ridge offset jagged
	cave_entrance cave_layer cave_cheese pillar pillar_rareness pillar_thickness
	spaghetti_2d spaghetti_2d_elevation spaghetti_2d_modulator spaghetti_2d_thickness
	spaghetti_3d_1 spaghetti_3d_2 spaghetti_3d_rarity spaghetti_3d_thickness
	spaghetti_roughness spaghetti_roughness_modulator
	noodle noodle_thickness noodle_ridge_a noodle_ridge_b
	aquifer_barrier aquifer_fluid_level_floodedness aquifer_lava aquifer_fluid_level_spread
	ore_veininess ore_vein_a ore_vein_b ore_gap
	surface surface_secondary clay_bands_offset badlands_pillar badlands_pillar_roof badlands_surface
	iceberg_pillar iceberg_pillar_roof iceberg_surface surface_swamp gravel powder_snow packed_ice ice calcite
	patch netherrack nether_wart nether_state_selector soul_sand_layer gravel_layer`)

// factories lists the names of other sources of random numbers.
var factories = strings.Fields("terrain aquifer ore clay_bands bedrock_floor deepslate bedrock_roof")

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "worldgen:", err)
		os.Exit(1)
	}
}

func read(path string, v any) {
	b, err := os.ReadFile(path)
	check(err)
	check(json.Unmarshal(b, v))
}

type buffer struct{ bytes.Buffer }

func (b *buffer) put(v any)         { check(binary.Write(b, binary.LittleEndian, v)) }
func (b *buffer) set(at int, v int) { binary.LittleEndian.PutUint32(b.Bytes()[at:], uint32(v)) }
func (b *buffer) hash(s string) {
	h := md5.Sum([]byte(s))
	b.put(binary.BigEndian.Uint64(h[:]))
	b.put(binary.BigEndian.Uint64(h[8:]))
}

type spline struct {
	Coordinate string
	Points     []struct {
		Location, Derivative float32
		Value                json.RawMessage
	}
}

var coordinates = map[string]int32{"continents": 0, "erosion": 1, "ridges": 2, "ridges_folded": 3}

// curve writes a spline and returns where it starts: its coordinate (or -1), the number of points
// and, for each of them, its location, derivative and value, which is another spline.
func (b *buffer) curve(m json.RawMessage) int {
	var constant float32
	if json.Unmarshal(m, &constant) == nil {
		at := b.Len()
		b.put(int32(-1))
		b.put(constant)
		return at
	}
	var s spline
	check(json.Unmarshal(m, &s))
	var children []int
	for _, p := range s.Points {
		children = append(children, b.curve(p.Value))
	}
	at := b.Len()
	b.put(coordinates[strings.TrimPrefix(s.Coordinate, "minecraft:overworld/")])
	b.put(int32(len(s.Points)))
	for i, p := range s.Points {
		b.put(p.Location)
		b.put(p.Derivative)
		b.put(int32(children[i]))
	}
	return at
}

// find returns the first spline inside a density function.
func find(v any) any {
	switch v := v.(type) {
	case map[string]any:
		if v["type"] == "minecraft:spline" {
			return v["spline"]
		}
		for _, x := range v {
			if s := find(x); s != nil {
				return s
			}
		}
	}
	return nil
}

func main() {
	if len(os.Args) != 4 {
		check(fmt.Errorf("usage: worldgen DATA CUBIOMES OUT"))
	}
	data, cubiomes := filepath.Join(os.Args[1], "worldgen"), os.Args[2]
	b := &buffer{}
	b.Write(make([]byte, 64))

	b.set(0, b.Len())
	b.set(4, len(noises))
	for _, name := range noises {
		var n struct {
			FirstOctave int32
			Amplitudes  []float64
		}
		read(filepath.Join(data, "noise", name+".json"), &n)
		b.hash("minecraft:" + name)
		b.put(n.FirstOctave)
		b.put(int32(len(n.Amplitudes)))
		b.put(append(n.Amplitudes, make([]float64, 16-len(n.Amplitudes))...))
	}
	b.set(8, b.Len())
	for i := -16; i <= 3; i++ {
		b.hash(fmt.Sprintf("octave_%d", i))
	}
	b.set(12, b.Len())
	for _, name := range factories {
		b.hash("minecraft:" + name)
	}
	for i, name := range []string{"offset", "factor", "jaggedness"} {
		var v any
		read(filepath.Join(data, "density_function/overworld", name+".json"), &v)
		m, err := json.Marshal(find(v))
		check(err)
		b.set(16+i*4, b.curve(m))
	}

	// The search tree of biomes.
	table, err := os.ReadFile(filepath.Join(cubiomes, "tables/btree21wd.h"))
	check(err)
	parts := strings.Split(string(table), "static const")
	comment := regexp.MustCompile(`//.*`)
	numbers := func(s string) (list []int64) {
		s = comment.ReplaceAllString(s[strings.Index(s, "=")+1:], "")
		for _, m := range regexp.MustCompile(`0x[0-9A-Fa-f]+|-?\d+`).FindAllString(s, -1) {
			v, err := strconv.ParseUint(m, 0, 64)
			if err != nil {
				i, err := strconv.ParseInt(m, 10, 64)
				check(err)
				v = uint64(i)
			}
			list = append(list, int64(v))
		}
		return list
	}
	b.Write(make([]byte, -b.Len()&7))
	b.set(28, b.Len())
	for _, v := range numbers(parts[2]) {
		b.put(int32(v))
	}
	b.Write(make([]byte, -b.Len()&7))
	nodes := numbers(parts[3])
	b.set(32, b.Len())
	b.set(36, len(nodes))
	b.put(nodes)

	// The number Bedrock has for each biome that cubiomes knows.
	known := map[string]int{}
	for _, x := range world.Biomes() {
		known[x.String()] = x.EncodeBiome()
	}
	b.set(40, b.Len())
	ids := make([]byte, 256)
	for _, n := range nodes {
		if uint64(n)>>56 != 0xFF { // Only leaves name a biome.
			continue
		}
		id := int(uint64(n) >> 48 & 255)
		number, ok := known[bedrock[id]]
		if !ok {
			check(fmt.Errorf("no biome for %d %q", id, bedrock[id]))
		}
		ids[id] = byte(number)
	}
	b.Write(ids)
	check(os.WriteFile(os.Args[3], b.Bytes(), 0o644))
	fmt.Println("wrote", b.Len(), "bytes")
}

// bedrock names the biomes of Bedrock by the numbers that cubiomes, like Java before 1.18, uses.
var bedrock = map[int]string{
	0: "ocean", 1: "plains", 2: "desert", 3: "extreme_hills", 4: "forest", 5: "taiga", 6: "swampland",
	7: "river", 10: "frozen_ocean", 11: "frozen_river", 12: "ice_plains", 14: "mushroom_island",
	16: "beach", 21: "jungle", 23: "jungle_edge", 24: "deep_ocean", 25: "stone_beach", 26: "cold_beach",
	27: "birch_forest", 29: "roofed_forest", 30: "cold_taiga", 32: "mega_taiga",
	34: "extreme_hills_plus_trees", 35: "savanna", 36: "savanna_plateau", 37: "mesa",
	38: "mesa_plateau_stone", 44: "warm_ocean", 45: "lukewarm_ocean", 46: "cold_ocean",
	48: "deep_lukewarm_ocean", 49: "deep_cold_ocean", 50: "deep_frozen_ocean",
	129: "sunflower_plains", 131: "extreme_hills_mutated", 132: "flower_forest", 140: "ice_plains_spikes",
	155: "birch_forest_mutated", 160: "redwood_taiga_mutated", 163: "savanna_mutated",
	165: "mesa_bryce", 168: "bamboo_jungle", 174: "dripstone_caves", 175: "lush_caves", 177: "meadow",
	178: "grove", 179: "snowy_slopes", 180: "jagged_peaks", 181: "frozen_peaks", 182: "stony_peaks",
	183: "deep_dark", 184: "mangrove_swamp", 185: "cherry_grove", 186: "pale_garden",
}
