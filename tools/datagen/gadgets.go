package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/potion"
	"github.com/df-mc/dragonfly/server/item/recipe"
	"github.com/df-mc/dragonfly/server/world"
)

// The kinds of gadgets. Keep them in step with src/gadgets.blood.
const (
	gadgetWire = iota + 1
	gadgetTorch
	gadgetLever
	gadgetButton
	gadgetPlate
	gadgetRepeater
	gadgetComparator
	gadgetLamp
	gadgetPiston
	gadgetArm
	gadgetOpening
	gadgetSource
	gadgetNote
	gadgetDispenser
	gadgetDropper
	gadgetHopper
	gadgetObserver
	gadgetDaylight
	gadgetBed
	gadgetSign
	gadgetEnchanting
	gadgetBrewing
	gadgetEnder
	gadgetCake
	gadgetRail
	gadgetPoweredRail
	gadgetDetectorRail
	gadgetActivatorRail
	gadgetAnvil
	gadgetGrindstone
	gadgetStonecutter
	gadgetSmithing
)

// gadgetSides are the names of the sides of a block, in the order of their numbers.
var gadgetSides = []string{"down", "up", "north", "south", "west", "east"}

// gadgets renders the blocks that carry a signal, react to one or do something when they are used: u32
// count and records of 40 bytes, then the states of redstone wire by its connections and its power.
func gadgets() []byte {
	br := world.DefaultBlockRegistry
	var out bytes.Buffer
	count := uint32(0)
	for rid := range uint32(br.BlockCount()) {
		full, props, _ := br.RuntimeIDToState(rid)
		name := strings.TrimPrefix(full, "minecraft:")
		// state finds a block that differs from this one in some properties.
		state := func(name string, change map[string]any) uint16 {
			m := map[string]any{}
			for k, v := range props {
				m[k] = v
			}
			for k, v := range change {
				switch m[k].(type) {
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
			v, ok := br.StateToRuntimeID("minecraft:"+name, m)
			if !ok {
				panic(fmt.Sprint("no state ", name, m))
			}
			return uint16(v)
		}
		type p = map[string]any
		number := func(key string) byte {
			switch v := props[key].(type) {
			case uint8:
				return v
			case int32:
				return byte(v)
			case bool:
				if v {
					return 1
				}
			}
			return 0
		}
		side, support := byte(255), byte(0)
		if v, ok := props["minecraft:cardinal_direction"].(string); ok {
			side = byte(slices.Index(gadgetSides, v))
		}
		var kind, power, level, flags byte
		var links [16]uint16
		opposite := func(s byte) byte { return s ^ 1 }
		signals := func() {
			power, support = number("redstone_signal"), 1
			for i := range 16 {
				links[i] = state(name, p{"redstone_signal": i})
			}
		}
		// aimed adds the states that look into each direction.
		aimed := func(first int) {
			side = number("facing_direction")
			for i := range 6 {
				links[first+i] = state(name, p{"facing_direction": i})
			}
		}
		switch {
		case name == "redstone_wire":
			kind, support, power = gadgetWire, 1, number("redstone_signal")
			for i, s := range []string{"north", "south", "west", "east"} {
				flags |= byte(slices.Index([]string{"none", "side", "up"}, props["redstone_"+s].(string))) << (i * 2)
			}
		case name == "redstone_torch" || name == "unlit_redstone_torch":
			kind, side = gadgetTorch, 0
			if i := slices.Index(gadgetSides, props["torch_facing_direction"].(string)); i > 0 {
				side = byte(i)
			}
			support = side + 1
			if name == "redstone_torch" {
				power = 15
			}
			links[0], links[1] = state("unlit_redstone_torch", nil), state("redstone_torch", nil)
		case name == "lever":
			direction, _, _ := strings.Cut(props["lever_direction"].(string), "_")
			kind, side = gadgetLever, opposite(byte(slices.Index(gadgetSides, direction)))
			support, power = side+1, 15*number("open_bit")
			links[0], links[1] = state(name, p{"open_bit": 0}), state(name, p{"open_bit": 1})
		case strings.HasSuffix(name, "_button"):
			kind, side = gadgetButton, opposite(number("facing_direction"))
			support, power, level = side+1, 15*number("button_pressed_bit"), 30
			if name == "stone_button" || name == "polished_blackstone_button" {
				level = 20
			}
			links[0], links[1] = state(name, p{"button_pressed_bit": 0}), state(name, p{"button_pressed_bit": 1})
		case strings.HasSuffix(name, "_pressure_plate"):
			kind = gadgetPlate
			signals()
			switch name {
			case "light_weighted_pressure_plate":
				level = 1
			case "heavy_weighted_pressure_plate":
				level = 10
			case "stone_pressure_plate", "polished_blackstone_pressure_plate":
				flags = 1 // Items are too light for it.
			}
		case strings.HasSuffix(name, "powered_repeater"):
			kind, support, level = gadgetRepeater, 1, number("repeater_delay")
			if name == "powered_repeater" {
				power = 15
			}
			flags = number("locked")
			links[0], links[1] = state("unpowered_repeater", nil), state("powered_repeater", nil)
			links[2] = state(name, p{"repeater_delay": int(level+1) % 4})
			links[3] = state(name, p{"locked": int(1 - flags)})
		case strings.HasSuffix(name, "powered_comparator"):
			kind, support, flags = gadgetComparator, 1, number("output_subtract_bit")
			if name == "powered_comparator" {
				power = 15
			}
			links[0], links[1] = state("unpowered_comparator", p{"output_lit_bit": 0}), state("powered_comparator", p{"output_lit_bit": 1})
			links[2] = state(name, p{"output_subtract_bit": int(1 - flags)})
		case name == "redstone_lamp" || name == "lit_redstone_lamp":
			kind = gadgetLamp
			if name == "lit_redstone_lamp" {
				power = 15
			}
			links[0], links[1] = state("redstone_lamp", nil), state("lit_redstone_lamp", nil)
		case name == "piston" || name == "sticky_piston":
			kind = gadgetPiston
			aimed(2)
			// The numbers of horizontal directions are the wrong way round for pistons.
			for i := range byte(6) {
				from := i
				if i > 1 {
					from = opposite(i)
				}
				links[2+i] = state(name, p{"facing_direction": int(from)})
			}
			if side > 1 {
				side = opposite(side)
			}
			arm := "piston_arm_collision"
			if name == "sticky_piston" {
				flags, arm = 1, "sticky_piston_arm_collision"
			}
			links[0] = state(arm, nil)
		case name == "piston_arm_collision" || name == "sticky_piston_arm_collision":
			kind, side = gadgetArm, number("facing_direction")
			if side > 1 {
				side = opposite(side)
			}
		case props["open_bit"] != nil:
			kind, power, side = gadgetOpening, 15*number("open_bit"), 255
			if name == "iron_door" || name == "iron_trapdoor" {
				flags = 1 // Hands do not open it.
			}
			links[0], links[1] = state(name, p{"open_bit": 0}), state(name, p{"open_bit": 1})
			if props["upper_block_bit"] != nil {
				level = 1 + number("upper_block_bit")
				links[2] = state(name, p{"upper_block_bit": int(2 - level), "open_bit": 0})
				links[3] = state(name, p{"upper_block_bit": int(2 - level), "open_bit": 1})
			}
		case name == "redstone_block":
			kind, power = gadgetSource, 15
		case name == "noteblock":
			kind = gadgetNote
		case name == "dispenser" || name == "dropper":
			kind = gadgetDispenser
			if name == "dropper" {
				kind = gadgetDropper
			}
			aimed(2)
			power = 15 * number("triggered_bit")
			links[0], links[1] = state(name, p{"triggered_bit": 0}), state(name, p{"triggered_bit": 1})
		case name == "hopper":
			kind = gadgetHopper
			aimed(2)
			power = 15 * number("toggle_bit")
			links[0], links[1] = state(name, p{"toggle_bit": 0}), state(name, p{"toggle_bit": 1})
		case name == "observer":
			kind, side = gadgetObserver, byte(slices.Index(gadgetSides, props["minecraft:facing_direction"].(string)))
			power = 15 * number("powered_bit")
			links[0], links[1] = state(name, p{"powered_bit": 0}), state(name, p{"powered_bit": 1})
			for i, s := range gadgetSides {
				links[2+i] = state(name, p{"minecraft:facing_direction": s})
			}
		case strings.HasPrefix(name, "daylight_detector"):
			kind = gadgetDaylight
			signals()
			support = 0
			if name == "daylight_detector_inverted" {
				flags = 1
			}
		case name == "bed":
			kind, side, level = gadgetBed, []byte{3, 4, 2, 5}[number("direction")], number("head_piece_bit")
			power = number("occupied_bit")
			links[0], links[1] = state(name, p{"occupied_bit": 0}), state(name, p{"occupied_bit": 1})
		case strings.HasSuffix(name, "standing_sign"):
			kind, support, level = gadgetSign, 1, number("ground_sign_direction")
			for i := range 16 {
				links[i] = state(name, p{"ground_sign_direction": i})
			}
		case strings.HasSuffix(name, "wall_sign"):
			kind, side = gadgetSign, number("facing_direction")
			support = opposite(side) + 1
			for i := range 6 {
				links[2+i] = state(name, p{"facing_direction": i})
			}
		case name == "enchanting_table":
			kind = gadgetEnchanting
		case name == "brewing_stand":
			kind = gadgetBrewing
			for i := range 8 {
				links[i] = state(name, p{"brewing_stand_slot_a_bit": i & 1, "brewing_stand_slot_b_bit": i >> 1 & 1, "brewing_stand_slot_c_bit": i >> 2 & 1})
			}
		case name == "ender_chest":
			kind = gadgetEnder
		case name == "cake":
			kind, support, level = gadgetCake, 1, number("bite_counter")
			links[0] = state(name, p{"bite_counter": min(int(level)+1, 6)})
		case name == "rail":
			kind, support, level = gadgetRail, 1, number("rail_direction")
			for i := range 10 {
				links[i] = state(name, p{"rail_direction": i})
			}
		case name == "golden_rail" || name == "detector_rail" || name == "activator_rail":
			kind = map[string]byte{"golden_rail": gadgetPoweredRail, "detector_rail": gadgetDetectorRail, "activator_rail": gadgetActivatorRail}[name]
			support, level, power = 1, number("rail_direction"), 15*number("rail_data_bit")
			for i := range 6 {
				links[i] = state(name, p{"rail_direction": i})
			}
			links[10], links[11] = state(name, p{"rail_data_bit": 0}), state(name, p{"rail_data_bit": 1})
		case name == "anvil" || name == "chipped_anvil" || name == "damaged_anvil":
			kind = gadgetAnvil
			if name != "damaged_anvil" {
				links[0] = state(map[string]string{"anvil": "chipped_anvil", "chipped_anvil": "damaged_anvil"}[name], nil)
			}
		case name == "grindstone":
			kind = gadgetGrindstone
		case name == "stonecutter_block":
			kind = gadgetStonecutter
		case name == "smithing_table":
			kind = gadgetSmithing
		default:
			continue
		}
		check(binary.Write(&out, binary.LittleEndian, uint16(rid)))
		out.Write([]byte{kind, side, support, power, level, flags})
		check(binary.Write(&out, binary.LittleEndian, links))
		count++
	}
	// Two bits for each of the north, south, west and east, as in the flags above, and then the power.
	for i := range 256 * 16 {
		names := []string{"none", "side", "up", "none"}
		v, ok := br.StateToRuntimeID("minecraft:redstone_wire", map[string]any{
			"redstone_signal": int32(i & 15), "redstone_north": names[i>>4&3], "redstone_south": names[i>>6&3],
			"redstone_west": names[i>>8&3], "redstone_east": names[i>>10&3],
		})
		if !ok {
			panic("no such wire")
		}
		check(binary.Write(&out, binary.LittleEndian, uint16(v)))
	}
	// The signs that hang on walls, for those that stand.
	var signs [][2]uint16
	for rid := range uint32(br.BlockCount()) {
		full, props, _ := br.RuntimeIDToState(rid)
		if strings.HasSuffix(full, "standing_sign") && props["ground_sign_direction"] == int32(0) {
			v, ok := br.StateToRuntimeID(strings.Replace(full, "standing", "wall", 1), map[string]any{"facing_direction": int32(2)})
			if !ok {
				panic("no wall sign for " + full)
			}
			signs = append(signs, [2]uint16{uint16(rid), uint16(v)})
		}
	}
	check(binary.Write(&out, binary.LittleEndian, uint16(len(signs))))
	check(binary.Write(&out, binary.LittleEndian, signs))
	fmt.Println("gadgets:", count)
	return append(binary.LittleEndian.AppendUint32(nil, count), out.Bytes()...)
}

// brewing lists what a brewing stand makes: u16 input, u16 reagent and u16 output.
func brewing(items *itemTable) []byte {
	var out bytes.Buffer
	reagents := map[uint16]bool{}
	for n, s := range items.stacks {
		if n == 0 || s.Empty() {
			continue
		}
		if name, _ := s.Item().EncodeItem(); name != "minecraft:air" {
			reagents[uint16(n)] = true
		}
	}
	bottles := []func(potion.Potion) world.Item{
		func(p potion.Potion) world.Item { return item.Potion{Type: p} },
		func(p potion.Potion) world.Item { return item.SplashPotion{Type: p} },
		func(p potion.Potion) world.Item { return item.LingeringPotion{Type: p} },
	}
	count := 0
	for _, bottle := range bottles {
		for _, p := range potion.All() {
			in := bottle(p)
			for n := range uint16(len(items.stacks)) {
				if !reagents[n] {
					continue
				}
				result, ok := perform(in, items.stacks[n].Item())
				if !ok || items.number(in) == 0 {
					continue
				}
				check(binary.Write(&out, binary.LittleEndian, []uint16{items.number(in), n, items.number(result)}))
				count++
			}
		}
	}
	fmt.Println("potions:", count)
	return out.Bytes()
}

// perform brews one bottle, if anything comes out of it.
func perform(in, reagent world.Item) (world.Item, bool) {
	out, ok := recipe.Perform("brewing_stand", in, reagent)
	if !ok || len(out) == 0 || out[0].Empty() {
		return nil, false
	}
	return out[0].Item(), true
}
