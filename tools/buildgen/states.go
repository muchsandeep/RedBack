package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/df-mc/dragonfly/server/world"
	_ "github.com/df-mc/dragonfly/server/world/biome"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/df-mc/worldupgrader/blockupgrader"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
)

// props are the properties of a block of Java Edition.
type props map[string]string

func (p props) clone() props {
	c := props{}
	for k, v := range p {
		c[k] = v
	}
	return c
}

func key(name string, p props) string {
	var list []string
	for k, v := range p {
		list = append(list, k+"="+v)
	}
	sort.Strings(list)
	return name + "[" + strings.Join(list, ",") + "]"
}

func parse(s string) (string, props) {
	name, rest, _ := strings.Cut(strings.TrimRight(s, "]"), "[")
	if !strings.Contains(name, ":") {
		name = "minecraft:" + name
	}
	p := props{}
	for _, kv := range strings.Split(rest, ",") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			p[k] = strings.Trim(v, `"`)
		}
	}
	return name, p
}

// translator turns states of Java Edition into the runtime IDs of Bedrock Edition.
type translator struct {
	table  map[string]string  // Java state -> Bedrock state.
	byName map[string][]props // All states of a block of Java Edition.
	rids   map[string]uint32  // Bedrock state -> runtime ID.
}

func plain(v any) string {
	switch v := v.(type) {
	case bool:
		if v {
			return "1"
		}
		return "0"
	case string:
		if v == "true" {
			return "1"
		} else if v == "false" {
			return "0"
		}
	}
	return fmt.Sprint(v)
}

func bedrockKey(name string, m map[string]any) string {
	p := props{}
	for k, v := range m {
		p[k] = plain(v)
	}
	return key(name, p)
}

func newTranslator(path string) *translator {
	t := &translator{table: map[string]string{}, byName: map[string][]props{}, rids: map[string]uint32{}}
	b, err := os.ReadFile(path)
	check(err)
	check(json.Unmarshal(b, &t.table))
	for k := range t.table {
		name, p := parse(k)
		t.byName[name] = append(t.byName[name], p)
	}
	for _, list := range t.byName {
		sort.Slice(list, func(i, j int) bool { return key("", list[i]) < key("", list[j]) })
	}
	br := world.DefaultBlockRegistry
	br.Finalize()
	for rid := uint32(0); ; rid++ {
		name, m, ok := br.RuntimeIDToState(rid)
		if !ok {
			break
		}
		t.rids[bedrockKey(name, m)] = rid
	}
	return t
}

// usual lists the values that properties have when nothing else is said. The order counts.
var usual = map[string]string{
	"waterlogged": "false", "half": "bottom lower", "shape": "straight north_south", "open": "false", "powered": "false",
	"lit": "false", "facing": "north", "axis": "y", "north": "false none", "south": "false none", "east": "false none",
	"west": "false none", "up": "false true", "down": "false", "in_wall": "false", "type": "bottom single", "hinge": "left",
	"part": "foot", "occupied": "false", "snowy": "false", "level": "0", "age": "0", "persistent": "false", "distance": "7",
	"attached": "false", "disarmed": "false", "rotation": "0", "face": "wall", "layers": "1", "moisture": "0", "power": "0",
	"signal_fire": "false", "berries": "false", "eye": "false", "triggered": "false", "crafting": "false",
}

// full completes the properties of a state of which only some are given.
func (t *translator) full(name string, p props) props {
	list := t.byName[name]
	var best props
	least := 1 << 30
	for _, q := range list {
		cost := 0
		for k, v := range q {
			if want, ok := p[k]; ok {
				if want != v {
					cost += 1 << 20
				}
			} else if i := slices.Index(strings.Fields(usual[k]), v); i >= 0 {
				cost += i
			} else {
				cost += 10
			}
		}
		if cost < least {
			least, best = cost, q
		}
	}
	if best == nil || least >= 1<<20 {
		panic("unknown state " + key(name, p))
	}
	return best
}

var unknown = map[string]bool{}

// rid finds the runtime ID of a complete state of Java Edition.
func (t *translator) rid(name string, p props) uint32 {
	s, ok := t.table[key(name, p)]
	if !ok {
		s = t.table[key(name, t.full(name, p))]
	}
	bn, bp := parse(s)
	for k, v := range bp {
		bp[k] = plain(v)
	}
	if bn == "minecraft:redstone_wire" {
		for _, side := range []string{"north", "east", "south", "west"} {
			bp["redstone_"+side] = p[side]
		}
	}
	if rid, ok := t.rids[key(bn, bp)]; ok {
		return rid
	}
	// The table may be older than the game: bring the state up to date.
	for _, bytes := range []bool{true, false} {
		m := map[string]any{}
		for k, v := range bp {
			if n, err := strconv.Atoi(v); err == nil {
				if bytes && strings.HasSuffix(k, "_bit") {
					m[k] = uint8(n)
				} else {
					m[k] = int32(n)
				}
			} else {
				m[k] = v
			}
		}
		up := blockupgrader.Upgrade(blockupgrader.BlockState{Name: bn, Properties: m, Version: 18100737})
		if rid, ok := t.rids[bedrockKey(up.Name, up.Properties)]; ok {
			return rid
		}
	}
	if rid, ok := t.closest(bn, bp); ok {
		return rid
	}
	unknown[s] = true
	return 0
}

// closest finds a state of the block whose name and values agree, whatever properties are new.
func (t *translator) closest(name string, want props) (uint32, bool) {
	found, best, extra := uint32(0), false, 0
	for k, rid := range t.rids {
		n, p := parse(k)
		if n != name {
			continue
		}
		fits, more := true, 0
		for k, v := range p {
			if w, ok := want[k]; ok && w != v {
				fits = false
			} else if !ok {
				more++
			}
		}
		if fits && (!best || more < extra || more == extra && rid < found) {
			found, best, extra = rid, true, more
		}
	}
	if best {
		loose[name] = fmt.Sprint(want, " ", found)
	}
	return found, best
}

var loose = map[string]string{}

var clockwise = map[string]string{"north": "east", "east": "south", "south": "west", "west": "north"}
var flipped = map[string]string{"east": "west", "west": "east"}

// turn gives the properties of a block after a turn by 90 degrees.
func turn(p props) props {
	q := p.clone()
	for k, v := range p {
		switch k {
		case "facing":
			if w, ok := clockwise[v]; ok {
				q[k] = w
			}
		case "axis":
			q[k] = map[string]string{"x": "z", "z": "x", "y": "y"}[v]
		case "rotation":
			n, _ := strconv.Atoi(v)
			q[k] = strconv.Itoa((n + 4) % 16)
		case "north", "east", "south", "west":
			q[clockwise[k]] = v
		case "shape":
			q[k] = turnRail(v, clockwise)
		}
	}
	return q
}

// flip swaps east and west.
func flip(p props) props {
	q := p.clone()
	for k, v := range p {
		switch k {
		case "facing":
			if w, ok := flipped[v]; ok {
				q[k] = w
			}
		case "rotation":
			n, _ := strconv.Atoi(v)
			q[k] = strconv.Itoa((16 - n) % 16)
		case "east", "west":
			q[flipped[k]] = v
		case "shape":
			q[k] = turnRail(v, flipped)
		case "hinge":
			q[k] = map[string]string{"left": "right", "right": "left"}[v]
		case "type":
			if w, ok := map[string]string{"left": "right", "right": "left"}[v]; ok {
				q[k] = w
			}
		}
	}
	return q
}

func turnRail(v string, m map[string]string) string {
	to := func(d string) string {
		if w, ok := m[d]; ok {
			return w
		}
		return d
	}
	if d, ok := strings.CutPrefix(v, "ascending_"); ok {
		return "ascending_" + to(d)
	}
	a, b, ok := strings.Cut(v, "_")
	if _, side := clockwise[b]; !ok || !side {
		return v // The shape of stairs, which Bedrock Edition works out itself.
	}
	a, b = to(a), to(b)
	switch a + "_" + b {
	case "south_north", "north_south":
		return "north_south"
	case "east_west", "west_east":
		return "east_west"
	}
	if a == "east" || a == "west" {
		a, b = b, a
	}
	return a + "_" + b
}

// field returns a block as a field of network NBT, which is how block entities hold blocks.
func (t *translator) field(name string, rid uint32) string {
	id, m, _ := world.DefaultBlockRegistry.RuntimeIDToState(rid)
	b, err := nbt.MarshalEncoding(struct {
		Name    string         `nbt:"name"`
		States  map[string]any `nbt:"states"`
		Version int32          `nbt:"version"`
	}{id, m, chunk.CurrentBlockVersion}, nbt.NetworkLittleEndian)
	check(err)
	// The name of the root is empty.
	return "\x0a" + string(byte(len(name))) + name + string(b[2:])
}
