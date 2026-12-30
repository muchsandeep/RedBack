package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// bare is an item of the creative inventory that Dragonfly has no code for, such as spawn eggs.
type bare struct {
	name  string
	meta  int16
	nbt   map[string]any
	block uint32 // What it places, or 0.
	shown bool   // Whether clients are told about the block.
	group int32
}

func (b *bare) EncodeItem() (string, int16) { return b.name, b.meta }

// placedBy names the blocks of items that are called differently, or that have an item of their own.
var placedBy = map[string]string{
	"iron_door": "iron_door", "cauldron": "cauldron", "flower_pot": "flower_pot", "repeater": "unpowered_repeater",
	"comparator": "unpowered_comparator", "sweet_berries": "sweet_berry_bush", "glow_berries": "cave_vines",
	"torchflower_seeds": "torchflower_crop", "pitcher_pod": "pitcher_crop",
}

// simplest finds the state of a block in which nothing is on, open, filled or grown.
func simplest(name string) uint32 {
	br := world.DefaultBlockRegistry
	best, least := uint32(0), -1
	for rid := range uint32(br.BlockCount()) {
		n, props, _ := br.RuntimeIDToState(rid)
		if n != "minecraft:"+name {
			continue
		}
		sum := 0
		for _, v := range props {
			switch v := v.(type) {
			case string:
				if v != "south" && v != "water" {
					sum++
				}
			default:
				sum += integer(v)
			}
		}
		if least < 0 || sum < least {
			best, least = rid, sum
		}
	}
	return best
}

func integer(v any) int {
	switch v := v.(type) {
	case bool:
		if v {
			return 1
		}
	case uint8:
		return int(v)
	case int32:
		return int(v)
	}
	return 0
}

// complete adds the items that Dragonfly leaves out of the creative inventory to the table and to the
// packet. The others keep their numbers, which worlds are saved with.
func complete(items *itemTable, captured []byte) []byte {
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/df-mc/dragonfly").Output()
	check(err)
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), "server/item/creative/creative_items.nbt"))
	check(err)
	type entry struct {
		Name       string         `nbt:"name"`
		Meta       int16          `nbt:"meta"`
		NBT        map[string]any `nbt:"nbt,omitempty"`
		Properties map[string]any `nbt:"block_properties,omitempty"`
		Group      int32          `nbt:"group_index,omitempty"`
	}
	var all struct {
		Groups []struct {
			Category int32  `nbt:"category"`
			Name     string `nbt:"name"`
			Icon     entry  `nbt:"icon"`
		} `nbt:"groups"`
		Items []entry `nbt:"items"`
	}
	check(nbt.Unmarshal(data, &all))
	var pk packet.CreativeContent
	pk.Marshal(protocol.NewReader(bytes.NewBuffer(captured), 0, false))

	// known tells which entries Dragonfly has taken over, the way it decides itself.
	known := func(e entry) bool {
		if len(e.Properties) > 0 {
			b, ok := world.BlockByName(e.Name, e.Properties)
			if ok {
				_, ok = b.(world.Item)
			}
			return ok
		}
		it, ok := world.ItemByName(e.Name, e.Meta)
		if !ok {
			return false
		}
		if _, meta := it.EncodeItem(); meta != e.Meta {
			return false
		}
		if books, ok := e.NBT["ench"].([]any); ok {
			for _, b := range books {
				if _, ok := item.EnchantmentByID(integer16(b.(map[string]any)["id"])); !ok {
					return false
				}
			}
		}
		return true
	}
	convert := func(e entry) *bare {
		b := &bare{name: e.Name, meta: e.Meta, nbt: e.NBT, group: e.Group}
		if rid, ok := world.DefaultBlockRegistry.StateToRuntimeID(e.Name, e.Properties); ok {
			b.block, b.shown = rid, true
		}
		if other := placedBy[strings.TrimPrefix(e.Name, "minecraft:")]; other != "" {
			b.block, b.shown = simplest(other), false
			if b.block == 0 {
				panic("no block " + other)
			}
		}
		return b
	}
	stack := func(b *bare) protocol.ItemStack {
		id, _, ok := world.ItemRuntimeID(b)
		if !ok {
			panic("no item " + b.name)
		}
		s := protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: id, MetadataValue: uint32(b.meta)}, Count: 1, NBTData: b.nbt}
		if b.shown {
			s.BlockRuntimeID = int32(b.block)
		}
		return s
	}

	for i, g := range all.Groups {
		if g.Icon.Name != "" && pk.Groups[i].Icon.NetworkID == 0 {
			pk.Groups[i].Icon = stack(convert(g.Icon))
		}
	}
	old := pk.Items
	pk.Items = nil
	added := 0
	for _, e := range all.Items {
		if known(e) {
			if id, _, ok := world.ItemRuntimeID(&bare{name: e.Name}); !ok || id != old[0].Item.NetworkID {
				panic(fmt.Sprint("the creative inventory of Dragonfly has another order at ", e.Name))
			}
			pk.Items = append(pk.Items, old[0])
			old = old[1:]
			continue
		}
		b := convert(e)
		n := uint16(len(items.stacks))
		if _, dup := items.numbers[itemKey(b)]; !dup {
			items.numbers[itemKey(b)] = n
		}
		items.stacks = append(items.stacks, item.NewStack(b, 1))
		pk.Items = append(pk.Items, protocol.CreativeItem{CreativeItemNetworkID: uint32(n), Item: stack(b), GroupIndex: uint32(e.Group)})
		added++
	}
	if len(old) != 0 {
		panic(fmt.Sprint(len(old), " creative items are left over"))
	}
	fmt.Println("creative items:", len(pk.Items), "of which Dragonfly does not have", added)
	var out bytes.Buffer
	shield, _, _ := world.ItemRuntimeID(&bare{name: "minecraft:shield"})
	pk.Marshal(protocol.NewWriter(&out, shield)) // Shields have more data than other items.
	return out.Bytes()
}

func integer16(v any) int {
	if v, ok := v.(int16); ok {
		return int(v)
	}
	return -1
}

// traits returns the stack size, durability, attack damage, food and saturation of a bare item.
func (b *bare) traits() (stack, durability int, attack float64, food int, saturation float64) {
	name := strings.TrimPrefix(b.name, "minecraft:")
	stack, attack = 64, 1
	switch {
	case strings.HasSuffix(name, "_spear"):
		stack = 1
		switch strings.TrimSuffix(name, "_spear") {
		case "wooden":
			durability, attack = 59, 1
		case "golden":
			durability, attack = 32, 1
		case "stone":
			durability, attack = 131, 2
		case "copper":
			durability, attack = 190, 2
		case "iron":
			durability, attack = 250, 3
		case "diamond":
			durability, attack = 1561, 4
		case "netherite":
			durability, attack = 2031, 5
		}
	case name == "trident":
		stack, durability, attack = 1, 250, 9
	case name == "mace":
		stack, durability, attack = 1, 500, 6
	case name == "shield":
		stack, durability = 1, 336
	case name == "fishing_rod":
		stack, durability = 1, 384
	case name == "brush":
		stack, durability = 1, 64
	case name == "wolf_armor":
		stack, durability = 1, 64
	case strings.HasSuffix(name, "_hanging_sign"), name == "brown_egg", name == "blue_egg", name == "armor_stand", name == "ice_ball":
		stack = 16
	case strings.HasSuffix(name, "_boat"), strings.HasSuffix(name, "_raft"), strings.HasSuffix(name, "minecart"), strings.HasSuffix(name, "bundle"),
		strings.HasSuffix(name, "_harness"), strings.HasSuffix(name, "_armor"), strings.HasSuffix(name, "_bucket"),
		strings.HasPrefix(name, "music_disc"), name == "saddle", name == "enchanted_book":
		stack = 1
	case name == "sweet_berries":
		food, saturation = 2, 0.4
	case name == "glow_berries":
		food, saturation = 2, 0.4
	case name == "chorus_fruit":
		food, saturation = 4, 2.4
	}
	return
}
