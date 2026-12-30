// Command buildgen writes data/buildings.bin, the parts that villages and other buildings are put
// together from, and src/land/parts.blood with the numbers of those that the code mentions.
//
//	buildgen DATA J2B ROOT
//
// DATA is the folder data/minecraft of the game's data for version 1.21.4, as published at
// https://github.com/misode/mcmeta (tag 1.21.4-data), J2B the file blocksJ2B.json of
// https://github.com/PrismarineJS/minecraft-data (data/bedrock/1.21.100), which says which block of
// Java Edition is which in Bedrock Edition, and ROOT the folder of RedBack.
//
// The file starts with an offset and a count for each of its tables, in the order of the constants
// in src/land/kit.blood. Tables of things that differ in size list the offsets of these things.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "buildgen:", err)
		os.Exit(1)
	}
}

func read(path string, v any) {
	b, err := os.ReadFile(path)
	check(err)
	check(json.Unmarshal(b, v))
}

type buffer struct{ bytes.Buffer }

func (b *buffer) put(vs ...any) {
	for _, v := range vs {
		check(binary.Write(b, binary.LittleEndian, v))
	}
}

func (b *buffer) align() {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

// names numbers strings in the order in which they appear.
type names struct {
	index map[string]uint16
	list  []string
}

func (n *names) of(s string) uint16 {
	if n.index == nil {
		n.index = map[string]uint16{}
	}
	i, ok := n.index[s]
	if !ok {
		i = uint16(len(n.list))
		n.index[s] = i
		n.list = append(n.list, s)
	}
	return i
}

const none = 0xffff

var (
	data string
	// registry is the packet that tells clients which items there are.
	registry []byte
	tr       *translator
	states   names // Complete states of Java Edition.
	java     names // Names of its blocks.
	words    names // Names of joints, items and mobs.
	pools    names
	forms    names // Templates.
	procs    names
	loots    names
	tags     names
)

func short(s string) string { return strings.TrimPrefix(s, "minecraft:") }

func state(name string, p props) uint16 {
	name, _ = parse(name)
	if _, ok := tr.table[key(name, p)]; !ok {
		p = tr.full(name, p)
	}
	return states.of(key(name, p))
}

func stateOf(s string) uint16 { n, p := parse(s); return state(n, p) }

type rawState struct {
	Name       string
	Properties map[string]string
}

var colours = strings.Fields("white orange magenta light_blue yellow lime pink gray light_gray cyan purple blue brown green red black")

const (
	flagWet = 1 << iota
	flagAir
	flagLiquid
	flagSoaks // It can stand in water and be wet.
)

// What a block entity needs to know beside its block.
const (
	extraBed = iota + 1
	extraPot
	extraBanner
)

// darker names the blocks that the Nether has in place of others.
var darker = map[string]string{
	"stone": "polished_blackstone", "stone_slab": "polished_blackstone_slab", "stone_stairs": "polished_blackstone_stairs",
	"smooth_stone_slab": "polished_blackstone_slab", "chiseled_stone_bricks": "chiseled_polished_blackstone",
	"cracked_stone_bricks": "cracked_polished_blackstone_bricks", "iron_bars": "chain",
	"cobblestone": "blackstone", "cobblestone_slab": "blackstone_slab", "cobblestone_stairs": "blackstone_stairs", "cobblestone_wall": "blackstone_wall",
	"mossy_cobblestone": "blackstone", "mossy_cobblestone_slab": "blackstone_slab", "mossy_cobblestone_stairs": "blackstone_stairs", "mossy_cobblestone_wall": "blackstone_wall",
	"stone_bricks": "polished_blackstone_bricks", "stone_brick_slab": "polished_blackstone_brick_slab",
	"stone_brick_stairs": "polished_blackstone_brick_stairs", "stone_brick_wall": "polished_blackstone_brick_wall",
	"mossy_stone_bricks": "polished_blackstone_bricks", "mossy_stone_brick_slab": "polished_blackstone_brick_slab",
	"mossy_stone_brick_stairs": "polished_blackstone_brick_stairs", "mossy_stone_brick_wall": "polished_blackstone_brick_wall",
}

func stateTable() []byte {
	var b buffer
	for i := 0; i < len(states.list); i++ {
		name, p := parse(states.list[i])
		q := p
		for range 2 {
			r := q
			for range 4 {
				b.put(uint16(tr.rid(name, r)))
				r = turn(r)
			}
			q = flip(p)
		}
		n := short(name)
		flags, kind, value := byte(0), byte(0), uint16(0)
		if p["waterlogged"] == "true" || slices.Contains(strings.Fields("seagrass tall_seagrass kelp kelp_plant"), n) {
			flags |= flagWet
		}
		if _, ok := p["waterlogged"]; ok {
			flags |= flagSoaks
		}
		if n == "air" || n == "cave_air" || n == "void_air" {
			flags |= flagAir
		}
		if n == "water" || n == "lava" {
			flags |= flagLiquid
		}
		for c, colour := range colours {
			switch n {
			case colour + "_bed":
				kind, value = extraBed, uint16(c)
			case colour + "_banner", colour + "_wall_banner":
				kind, value = extraBanner, uint16(15-c)
			}
		}
		if plant, ok := strings.CutPrefix(n, "potted_"); ok {
			plant = strings.TrimSuffix(plant, "_bush")
			if plant == "dead" {
				plant = "dead_bush"
			}
			kind, value = extraPot, words.of(tr.field("PlantBlock", tr.rid("minecraft:"+plant, tr.full("minecraft:"+plant, nil))))
		}
		// Broken portals of the Nether are of another stone.
		dark := uint16(0)
		if other, ok := darker[n]; ok {
			q := p.clone()
			if n == "iron_bars" {
				q = props{"axis": "y", "waterlogged": "false"}
			}
			dark = state("minecraft:"+other, q)
		}
		b.put(java.of(n), flags, kind, value, dark)
	}
	return b.Bytes()
}

// Templates.

const (
	extraLoot  = 1 // A container and its table of loot.
	extraMob   = 2 // A creature that lives there.
	extraSpawn = 3 // What a spawner spawns.
)

var sides = map[string]byte{"down": 0, "up": 1, "north": 2, "south": 3, "west": 4, "east": 5}

func ints(v any) [3]int {
	var out [3]int
	switch v := v.(type) {
	case []any:
		for i := range 3 {
			switch n := v[i].(type) {
			case int32:
				out[i] = int(n)
			case float64:
				out[i] = int(math.Floor(n))
			}
		}
	}
	return out
}

func text(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func number(m map[string]any, k string) int8 {
	n, _ := m[k].(int32)
	if n < -128 || n > 127 {
		panic(k)
	}
	return int8(n)
}

// marked handles the blocks that mark places for the game's own code.
func marked(form, mark string) (loot, mob string, below bool) {
	switch {
	case strings.HasPrefix(form, "shipwreck/"):
		return map[string]string{"map_chest": "chests/shipwreck_map", "treasure_chest": "chests/shipwreck_treasure",
			"supply_chest": "chests/shipwreck_supply"}[mark], "", true
	case strings.HasPrefix(form, "igloo/"):
		return map[string]string{"chest": "chests/igloo_chest"}[mark], "", true
	case strings.HasPrefix(form, "underwater_ruin/"):
		if mark == "drowned" {
			return "", "drowned", false
		}
		if strings.Contains(form, "/big") {
			return "chests/underwater_ruin_big", "", false
		}
		return "chests/underwater_ruin_small", "", false
	case strings.HasPrefix(form, "woodland_mansion/"):
		if strings.HasPrefix(mark, "Chest") {
			return "chests/woodland_mansion", "", false
		}
		return "", map[string]string{"Mage": "evocation_illager", "Warrior": "vindicator", "Group of Allays": "allay"}[mark], false
	case strings.HasPrefix(form, "end_city/"):
		if strings.HasPrefix(mark, "Chest") {
			return "chests/end_city_treasure", "", true
		}
		return "", map[string]string{"Sentry": "shulker"}[mark], false
	}
	return "", "", false
}

func form(name string) []byte {
	raw, err := os.ReadFile(filepath.Join(data, "structure", name+".nbt"))
	if err != nil { // A pool of the game names a template that is not there, which counts as empty.
		fmt.Println("no template", name)
		return make([]byte, 24)
	}
	z, err := gzip.NewReader(bytes.NewReader(raw))
	check(err)
	plain, err := io.ReadAll(z)
	check(err)
	t := decode(plain)
	size := ints(t["size"])

	var palettes [][]uint16
	convert := func(list []any) {
		var p []uint16
		for _, e := range list {
			m := e.(map[string]any)
			q := props{}
			if sub, ok := m["Properties"].(map[string]any); ok {
				for k, v := range sub {
					q[k] = v.(string)
				}
			}
			p = append(p, state(m["Name"].(string), q))
		}
		palettes = append(palettes, p)
	}
	if list, ok := t["palettes"].([]any); ok {
		for _, p := range list {
			convert(p.([]any))
		}
	} else {
		convert(t["palette"].([]any))
	}
	local := func(s uint16) uint16 {
		if i := slices.Index(palettes[0], s); i >= 0 && len(palettes) == 1 {
			return uint16(i)
		}
		for i := range palettes {
			palettes[i] = append(palettes[i], s)
		}
		return uint16(len(palettes[0]) - 1)
	}

	grid := make([]uint16, size[0]*size[1]*size[2])
	for i := range grid {
		grid[i] = none
	}
	at := func(p [3]int) *uint16 { return &grid[(p[1]*size[0]+p[0])*size[2]+p[2]] }
	type joint struct {
		pos  [3]int
		body []byte
	}
	var joints []joint
	var extras buffer
	extra := func(p [3]int, kind byte, value uint16) {
		extras.put(byte(p[0]), byte(p[1]), byte(p[2]), kind, value, uint16(0))
	}
	type late struct {
		pos  [3]int
		mark string
	}
	var marks []late
	blocks, _ := t["blocks"].([]any)
	for _, e := range blocks {
		m := e.(map[string]any)
		p, s := ints(m["pos"]), uint16(m["state"].(int32))
		full := states.list[palettes[0][s]]
		block, _ := parse(full)
		more, _ := m["nbt"].(map[string]any)
		switch short(block) {
		case "structure_void":
			continue
		case "structure_block":
			marks = append(marks, late{p, text(more, "metadata")})
			continue
		case "jigsaw":
			_, q := parse(full)
			front, top, _ := strings.Cut(q["orientation"], "_")
			var b buffer
			rollable := byte(0)
			if j := text(more, "joint"); j == "rollable" || j == "" && (front == "up" || front == "down") {
				rollable = 1
			}
			final := text(more, "final_state")
			value := uint16(none)
			if !strings.Contains(final, "structure_void") {
				value = stateOf(final)
				*at(p) = local(value)
			}
			b.put(byte(p[0]), byte(p[1]), byte(p[2]), sides[front], sides[top], rollable,
				number(more, "selection_priority"), number(more, "placement_priority"),
				words.of(text(more, "name")), words.of(text(more, "target")), pools.of(short(text(more, "pool"))), value)
			joints = append(joints, joint{p, b.Bytes()})
			continue
		}
		*at(p) = s
		if table := text(more, "LootTable"); table != "" {
			extra(p, extraLoot, loots.of(short(table)))
		}
		if mob := spawned(more); mob != "" {
			extra(p, extraSpawn, words.of(mob))
		}
	}
	for _, m := range marks {
		loot, mob, below := marked(name, m.mark)
		p := m.pos
		if below {
			p[1]--
		}
		if loot != "" && p[1] >= 0 {
			if !below {
				side, _ := strings.CutPrefix(m.mark, "Chest")
				side = strings.ToLower(side)
				if _, ok := clockwise[side]; !ok {
					side = "north"
				}
				*at(p) = local(stateOf("chest[facing=" + side + ",type=single,waterlogged=false]"))
			}
			extra(p, extraLoot, loots.of(loot))
		}
		if mob != "" {
			extra(p, extraMob, words.of(mob))
		}
	}
	if list, ok := t["entities"].([]any); ok {
		for _, e := range list {
			m := e.(map[string]any)
			p := ints(m["pos"])
			id := short(text(m["nbt"].(map[string]any), "id"))
			if p[0] >= 0 && p[1] >= 0 && p[2] >= 0 && id != "armor_stand" && id != "item_frame" {
				extra(p, extraMob, words.of(id))
			}
		}
	}
	sort.SliceStable(joints, func(i, j int) bool {
		a, b := joints[i].pos, joints[j].pos
		return a[1] < b[1] || a[1] == b[1] && (a[0] < b[0] || a[0] == b[0] && a[2] < b[2])
	})

	var runs buffer
	count := uint32(0)
	for i := 0; i < len(grid); {
		n := i
		for n < len(grid) && grid[n] == grid[i] && n-i < 65535 {
			n++
		}
		runs.put(grid[i], uint16(n-i))
		count++
		i = n
	}
	var b buffer
	b.put(uint16(size[0]), uint16(size[1]), uint16(size[2]), uint16(len(palettes)))
	b.put(uint32(len(palettes[0])), uint32(len(joints)), uint32(extras.Len()/8), count)
	for _, j := range joints {
		b.Write(j.body)
	}
	b.Write(extras.Bytes())
	b.Write(runs.Bytes())
	for _, p := range palettes {
		b.put(p)
	}
	b.align()
	return b.Bytes()
}

// spawned finds the mob in the data of a spawner.
func spawned(m map[string]any) string {
	for _, k := range []string{"SpawnData", "spawn_data"} {
		if d, ok := m[k].(map[string]any); ok {
			if e, ok := d["entity"].(map[string]any); ok {
				return short(text(e, "id"))
			}
		}
	}
	if c, ok := m["normal_config"].(string); ok {
		return short(c)
	}
	if c, ok := m["normal_config"].(map[string]any); ok {
		if l, ok := c["spawn_potentials"].([]any); ok && len(l) > 0 {
			if d, ok := l[0].(map[string]any)["data"].(map[string]any); ok {
				return short(text(d["entity"].(map[string]any), "id"))
			}
		}
	}
	return ""
}

// Pools and what changes their blocks.

type element struct {
	Type       string `json:"element_type"`
	Location   string
	Feature    string
	Projection string
	Processors json.RawMessage
	Elements   []element
}

const (
	kindEmpty = iota
	kindSingle
	kindLegacy
	kindFeature
)

var inline = map[string]json.RawMessage{}

func processor(m json.RawMessage) uint16 {
	var s string
	if len(m) == 0 {
		return none
	}
	if json.Unmarshal(m, &s) != nil {
		var v struct{ Processors []json.RawMessage }
		check(json.Unmarshal(m, &v))
		if len(v.Processors) == 0 {
			return none
		}
		s = fmt.Sprintf("inline/%s", m)
		inline[s] = m
	}
	if short(s) == "empty" {
		return none
	}
	return procs.of(short(s))
}

// elements lists all elements of pools; one that belongs to another follows it.
var elements buffer

func add(e element, weight int, more bool) {
	kind, value := map[string]byte{"minecraft:empty_pool_element": kindEmpty, "minecraft:single_pool_element": kindSingle,
		"minecraft:legacy_single_pool_element": kindLegacy, "minecraft:feature_pool_element": kindFeature}[e.Type], uint16(none)
	if e.Type == "minecraft:list_pool_element" {
		for i, sub := range e.Elements {
			sub.Projection = e.Projection
			add(sub, weight, i+1 < len(e.Elements))
		}
		return
	}
	switch kind {
	case kindSingle, kindLegacy:
		value = forms.of(short(e.Location))
	case kindFeature:
		value = words.of(short(e.Feature))
	}
	match, next := byte(0), byte(0)
	if e.Projection == "terrain_matching" {
		match = 1
	}
	if more {
		next = 1
	}
	elements.put(kind, match, next, byte(0), uint16(weight), value, processor(e.Processors), uint16(0))
}

func pool(name string) []byte {
	var p struct {
		Fallback string
		Elements []struct {
			Element element
			Weight  int
		}
	}
	path := filepath.Join(data, "worldgen/template_pool", name+".json")
	var b buffer
	if _, err := os.Stat(path); err != nil {
		b.put(uint16(none), uint16(0), uint32(0), uint32(0))
		return b.Bytes()
	}
	read(path, &p)
	first, total := elements.Len()/12, 0
	for _, e := range p.Elements {
		add(e.Element, e.Weight, false)
		total += e.Weight
	}
	b.put(pools.of(short(p.Fallback)), uint16(total), uint32(first), uint32(elements.Len()/12-first))
	return b.Bytes()
}

type predicate struct {
	Type        string `json:"predicate_type"`
	Block       string
	Tag         string
	Probability float32
	State       rawState `json:"block_state"`
}

const (
	matchAlways = iota
	matchBlock
	matchState
	matchTag
)

func (p predicate) put(b *buffer) {
	switch short(p.Type) {
	case "always_true":
		b.put(uint16(matchAlways), uint16(0), float32(1))
	case "block_match":
		b.put(uint16(matchBlock), java.of(short(p.Block)), float32(1))
	case "random_block_match":
		b.put(uint16(matchBlock), java.of(short(p.Block)), p.Probability)
	case "blockstate_match":
		b.put(uint16(matchState), state(p.State.Name, p.State.Properties), float32(1))
	case "tag_match":
		b.put(uint16(matchTag), tags.of(short(p.Tag)), float32(1))
	default:
		panic(p.Type)
	}
}

const (
	doRule = iota
	doRot
	doProtect
	doCap
)

func rules(b *buffer, m json.RawMessage) uint16 {
	var v struct {
		Rules []struct {
			Input    predicate `json:"input_predicate"`
			Location predicate `json:"location_predicate"`
			Position struct {
				Type      string  `json:"predicate_type"`
				Axis      string  `json:"axis"`
				MinChance float32 `json:"min_chance"`
				MaxChance float32 `json:"max_chance"`
				MinDist   int32   `json:"min_dist"`
				MaxDist   int32   `json:"max_dist"`
			} `json:"position_predicate"`
			Output rawState `json:"output_state"`
			Entity struct {
				Table string `json:"loot_table"`
			} `json:"block_entity_modifier"`
		}
	}
	check(json.Unmarshal(m, &v))
	for _, r := range v.Rules {
		r.Input.put(b)
		r.Location.put(b)
		loot := uint16(none)
		if r.Entity.Table != "" {
			loot = loots.of(short(r.Entity.Table))
		}
		b.put(state(r.Output.Name, r.Output.Properties), loot, r.Position.MinChance, r.Position.MaxChance, r.Position.MinDist, r.Position.MaxDist)
	}
	return uint16(len(v.Rules))
}

func process(name string) []byte {
	var p struct{ Processors []json.RawMessage }
	if m, ok := inline[name]; ok {
		check(json.Unmarshal(m, &p))
	} else {
		read(filepath.Join(data, "worldgen/processor_list", name+".json"), &p)
	}
	var b buffer
	b.put(uint32(len(p.Processors)))
	for _, m := range p.Processors {
		var v struct {
			Type      string `json:"processor_type"`
			Integrity float32
			Rottable  string `json:"rottable_blocks"`
			Value     string
			Limit     uint32
			Delegate  json.RawMessage
		}
		check(json.Unmarshal(m, &v))
		var body buffer
		kind, count, tag := uint16(0), uint16(0), uint16(none)
		switch short(v.Type) {
		case "rule":
			kind, count = doRule, rules(&body, m)
		case "block_rot":
			kind = doRot
			if v.Rottable != "" {
				tag = tags.of(short(strings.TrimPrefix(v.Rottable, "#")))
			}
		case "protected_blocks":
			kind, tag = doProtect, tags.of(short(strings.TrimPrefix(v.Value, "#")))
		case "capped":
			kind, count = doCap, rules(&body, v.Delegate)
		default:
			panic(v.Type)
		}
		b.put(kind, count, tag, uint16(v.Limit), v.Integrity)
		b.Write(body.Bytes())
	}
	return b.Bytes()
}

// tagged lists the blocks of a tag.
func tagged(name string) []string {
	var t struct{ Values []string }
	read(filepath.Join(data, "tags/block", name+".json"), &t)
	var out []string
	for _, v := range t.Values {
		if sub, ok := strings.CutPrefix(v, "#"); ok {
			out = append(out, tagged(short(sub))...)
		} else {
			out = append(out, short(v))
		}
	}
	return out
}

func tag(name string) []byte {
	var b buffer
	list := tagged(name)
	b.put(uint32(len(list)))
	for _, n := range list {
		b.put(java.of(n))
	}
	b.align()
	return b.Bytes()
}

// Loot.

// renamed lists the items that have another name in Bedrock Edition.
var renamed = map[string]string{"enchanted_book": "book", "map": "empty_map", "enchanted_golden_apple": "enchanted_golden_apple", "melon": "melon_block",
	"lily_pad": "waterlily", "tipped_arrow": "arrow", "spectral_arrow": "arrow", "chain": "iron_chain", "sugar_cane": "sugar_cane", "powered_rail": "golden_rail", "snow_block": "snow",
	"slime_ball": "slime_ball", "cobweb": "web", "nether_bricks": "nether_brick", "totem_of_undying": "totem_of_undying",
	"dead_bush": "deadbush", "turtle_scute": "turtle_scute", "oak_sign": "oak_sign", "dirt_path": "grass_path", "terracotta": "hardened_clay",
	"white_dye": "white_dye", "bricks": "brick_block", "filled_map": "filled_map"}

type amount struct{ min, max float32 }

func (a *amount) UnmarshalJSON(b []byte) error {
	var n float32
	if json.Unmarshal(b, &n) == nil {
		*a = amount{n, n}
		return nil
	}
	var r struct{ Min, Max, Value float32 }
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	if r.Max == 0 {
		r.Min, r.Max = r.Value, r.Value
	}
	*a = amount{r.Min, r.Max}
	return nil
}

var strange = map[string]bool{}

func loot(name string) []byte {
	var t struct {
		Pools []struct {
			Rolls      amount
			Conditions []struct {
				Condition string
				Chance    float32
			}
			Entries []struct {
				Type, Name string
				Value      json.RawMessage
				Weight     int
				Functions  []struct {
					Function string
					Count    amount
					Damage   amount
				}
			}
		}
	}
	var b buffer
	path := filepath.Join(data, "loot_table", name+".json")
	if _, err := os.Stat(path); err != nil {
		strange["table "+name] = true
		b.put(uint32(0))
		return b.Bytes()
	}
	read(path, &t)
	b.put(uint32(len(t.Pools)))
	for _, p := range t.Pools {
		chance, total := float32(1), 0
		for _, c := range p.Conditions {
			if c.Condition != "minecraft:random_chance" {
				panic(c.Condition)
			}
			chance = c.Chance
		}
		for i := range p.Entries {
			p.Entries[i].Weight = max(1, p.Entries[i].Weight)
			total += p.Entries[i].Weight
		}
		b.put(byte(p.Rolls.min), byte(p.Rolls.max), uint16(len(p.Entries)), uint32(total), chance)
		for _, e := range p.Entries {
			kind, value, enchanted := byte(0), uint16(0), byte(0)
			count, damage := amount{1, 1}, amount{1, 1}
			switch short(e.Type) {
			case "item":
				kind = 1
				n := short(e.Name)
				if r, ok := renamed[n]; ok {
					n = r
				}
				if !bytes.Contains(registry, append([]byte{byte(len(n) + 10)}, "minecraft:"+n...)) {
					strange["item "+n] = true
				}
				value = words.of(n)
			case "loot_table":
				kind = 2
				var s string
				check(json.Unmarshal(e.Value, &s))
				value = loots.of(short(s))
			}
			for _, f := range e.Functions {
				switch short(f.Function) {
				case "set_count":
					count = f.Count
				case "set_damage":
					damage = f.Damage
				case "enchant_randomly", "enchant_with_levels", "set_enchantments":
					enchanted = 1
				}
			}
			b.put(kind, enchanted, uint16(e.Weight), value, byte(count.min), byte(count.max),
				byte(damage.min*100), byte(damage.max*100), uint16(0))
		}
	}
	return b.Bytes()
}

// Buildings that are put together from pools.

var layouts = strings.Fields(`village_plains village_desert village_savanna village_snowy village_taiga
	pillager_outpost ancient_city trail_ruins trial_chambers bastion_remnant`)

func layout(name string) []byte {
	var s struct {
		Size       int32
		Distance   int32  `json:"max_distance_from_center"`
		Pool       string `json:"start_pool"`
		Heightmap  string `json:"project_start_to_heightmap"`
		Joint      string `json:"start_jigsaw_name"`
		Expand     bool   `json:"use_expansion_hack"`
		Adaptation string `json:"terrain_adaptation"`
		Padding    int32  `json:"dimension_padding"`
		Liquid     string `json:"liquid_settings"`
		Height     struct {
			Absolute *int32
			Low      struct{ Absolute int32 } `json:"min_inclusive"`
			High     struct{ Absolute int32 } `json:"max_inclusive"`
		} `json:"start_height"`
		Aliases []struct {
			Type, Alias string
			Groups      []struct {
				Weight int
				Data   []struct{ Alias, Target string }
			}
			Targets []struct {
				Weight int
				Data   string
			}
		} `json:"pool_aliases"`
	}
	read(filepath.Join(data, "worldgen/structure", name+".json"), &s)
	low, high := s.Height.Low.Absolute, s.Height.High.Absolute
	if s.Height.Absolute != nil {
		low, high = *s.Height.Absolute, *s.Height.Absolute
	}
	flag := func(v bool) byte {
		if v {
			return 1
		}
		return 0
	}
	joint := uint16(none)
	if s.Joint != "" {
		joint = words.of(s.Joint)
	}
	var b buffer
	b.put(pools.of(short(s.Pool)), joint, s.Size, s.Distance, low, high, s.Padding)
	b.put(flag(s.Heightmap != ""), flag(s.Expand), byte(slices.Index([]string{"", "beard_thin", "beard_box", "bury", "encapsulate"}, s.Adaptation)), flag(s.Liquid == "ignore_waterlogging"))
	b.put(uint32(len(s.Aliases)))
	for _, a := range s.Aliases {
		type choice struct {
			weight int
			pairs  [][2]string
		}
		var list []choice
		for _, g := range a.Groups {
			c := choice{weight: g.Weight}
			for _, d := range g.Data {
				c.pairs = append(c.pairs, [2]string{d.Alias, d.Target})
			}
			list = append(list, c)
		}
		for _, t := range a.Targets {
			list = append(list, choice{t.Weight, [][2]string{{a.Alias, t.Data}}})
		}
		total := 0
		for _, c := range list {
			total += c.weight
		}
		b.put(uint32(len(list)), uint32(total))
		for _, c := range list {
			b.put(uint32(c.weight), uint32(len(c.pairs)))
			for _, p := range c.pairs {
				b.put(pools.of(short(p[0])), pools.of(short(p[1])))
			}
		}
	}
	return b.Bytes()
}

// coded lists the containers of buildings that the code puts up, and what their spawners spawn.
var coded = strings.Fields(`chests/desert_pyramid chests/jungle_temple chests/jungle_temple_dispenser chests/buried_treasure
	chests/stronghold_corridor chests/stronghold_crossing chests/stronghold_library chests/abandoned_mineshaft
	chests/simple_dungeon chests/ruined_portal archaeology/desert_pyramid archaeology/desert_well
	archaeology/ocean_ruin_cold archaeology/ocean_ruin_warm chests/nether_bridge`)

func upper(s string) string {
	return strings.ToUpper(strings.NewReplacer("/", "_", "-", "_", ":", "_").Replace(s))
}

func main() {
	data = os.Args[1]
	tr = newTranslator(os.Args[2])
	root := os.Args[3]
	registry, _ = os.ReadFile(filepath.Join(root, "data/item_registry.bin"))

	var out strings.Builder
	out.WriteString("/// The numbers of what data/buildings.bin contains. Generated by tools/buildgen. Do not edit.\nnamespace redback.parts\n\n// Blocks, as Java Edition calls them.\n")
	for _, line := range strings.Split(strings.TrimSpace(palette), "\n") {
		name, s, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			continue
		}
		fmt.Fprintf(&out, "pub const %s: u16 = %d\n", name, stateOf(strings.TrimSpace(s)))
	}
	out.WriteString("\n// Loot.\n")
	for _, l := range coded {
		n := strings.TrimPrefix(l, "chests/")
		if rest, ok := strings.CutPrefix(l, "archaeology/"); ok {
			n = "buried_in_" + rest
		}
		fmt.Fprintf(&out, "pub const LOOT_%s: u32 = %d\n", upper(n), loots.of(l))
	}
	out.WriteString("\n// Mobs.\n")
	for _, m := range strings.Fields("zombie skeleton spider cave_spider silverfish blaze elder_guardian") {
		fmt.Fprintf(&out, "pub const MOB_%s: u32 = %d\n", upper(m), words.of(m))
	}

	fmt.Fprintf(&out, "\n/// The name of the joint below things that grow.\npub const WORD_BOTTOM: u32 = %d\n", words.of("minecraft:bottom"))

	out.WriteString("\n// What grows where a pool says so.\n")
	for _, w := range strings.Fields("oak acacia spruce pine pile_hay pile_ice pile_melon pile_pumpkin pile_snow flower_plain patch_berry_bush patch_cactus patch_taiga_grass sculk_patch_ancient_city") {
		fmt.Fprintf(&out, "pub const WORD_%s: u32 = %d\n", upper(w), words.of(w))
	}

	pools.of("empty")
	var plans [][]byte
	out.WriteString("\n// Buildings that are put together from pools.\n")
	for i, l := range layouts {
		plans = append(plans, layout(l))
		fmt.Fprintf(&out, "pub const PLAN_%s: u32 = %d\n", upper(l), i)
	}
	tagID := tags.of("features_cannot_replace")

	var paths []string
	root2 := filepath.Join(data, "structure")
	check(filepath.WalkDir(root2, func(p string, d fs.DirEntry, err error) error {
		if strings.HasSuffix(p, ".nbt") {
			rel, _ := filepath.Rel(root2, p)
			paths = append(paths, strings.TrimSuffix(filepath.ToSlash(rel), ".nbt"))
		}
		return err
	}))
	out.WriteString("\n// Templates.\n")
	for _, p := range paths {
		i := forms.of(p)
		switch top, _, _ := strings.Cut(p, "/"); top {
		case "igloo", "shipwreck", "underwater_ruin", "ruined_portal", "woodland_mansion", "fossil", "nether_fossils", "end_city":
			fmt.Fprintf(&out, "pub const FORM_%s: u32 = %d\n", upper(p), i)
		}
	}

	// Everything may name new things, so go on until all are done.
	var formList, poolList, procList, lootList, tagList [][]byte
	for i := 0; i < len(forms.list); i++ {
		formList = append(formList, form(forms.list[i]))
	}
	for i := 0; i < len(pools.list); i++ {
		poolList = append(poolList, pool(pools.list[i]))
	}
	for i := len(formList); i < len(forms.list); i++ {
		formList = append(formList, form(forms.list[i]))
	}
	for i := 0; i < len(procs.list); i++ {
		procList = append(procList, process(procs.list[i]))
	}
	for i := 0; i < len(loots.list); i++ {
		lootList = append(lootList, loot(loots.list[i]))
	}
	for i := 0; i < len(tags.list); i++ {
		tagList = append(tagList, tag(tags.list[i]))
	}
	_ = tagID
	table := stateTable()
	fmt.Fprintf(&out, "\npub const FORMS: u32 = %d\n", len(forms.list))
	var wordList [][]byte
	for _, w := range words.list {
		var b buffer
		b.put(uint32(len(w)))
		b.WriteString(w)
		b.align()
		wordList = append(wordList, b.Bytes())
	}

	const tables = 10
	var b buffer
	head := make([]uint32, tables*2)
	b.put(head)
	flat := func(i int, body []byte, count int) {
		head[i*2], head[i*2+1] = uint32(b.Len()), uint32(count)
		b.Write(body)
		b.align()
	}
	list := func(i int, items [][]byte) {
		at := uint32(b.Len() + len(items)*4)
		var index buffer
		for _, it := range items {
			index.put(at)
			at += uint32(len(it))
		}
		flat(i, index.Bytes(), len(items))
		for _, it := range items {
			if len(it)%4 != 0 {
				panic("not aligned")
			}
			b.Write(it)
		}
	}
	flat(0, table, len(states.list))
	list(1, formList)
	list(2, poolList)
	flat(3, elements.Bytes(), elements.Len()/12)
	list(4, procList)
	list(5, plans)
	list(6, lootList)
	list(7, wordList)
	list(8, tagList)
	raw := b.Bytes()
	for i, v := range head {
		binary.LittleEndian.PutUint32(raw[i*4:], v)
	}
	check(os.WriteFile(filepath.Join(root, "data/buildings.bin"), raw, 0o644))
	check(os.WriteFile(filepath.Join(root, "src/land/parts.blood"), []byte(out.String()), 0o644))
	fmt.Println(len(raw), "bytes,", len(states.list), "states,", len(formList), "templates,", len(poolList), "pools,", len(lootList), "loot tables")
	for s := range unknown {
		fmt.Println("no such state:", s)
	}
	for n, s := range loose {
		fmt.Println("close enough:", n, s)
	}
	for s := range strange {
		fmt.Println("unknown", s)
	}
}
