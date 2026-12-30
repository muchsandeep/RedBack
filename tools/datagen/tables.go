package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/entity/effect"
	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/creative"
	"github.com/df-mc/dragonfly/server/item/recipe"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl64"
)

// itemTable numbers items. Creative items keep the number the creative inventory gives them, which
// counts from 1; items that only come from blocks, recipes or furnaces follow.
type itemTable struct {
	stacks  []item.Stack
	numbers map[string]uint16
}

func itemKey(it world.Item) string {
	name, meta := it.EncodeItem()
	return fmt.Sprint(name, " ", meta)
}

func newItemTable() *itemTable {
	t := &itemTable{stacks: []item.Stack{{}}, numbers: map[string]uint16{}}
	for _, c := range creative.Items() {
		if _, dup := t.numbers[itemKey(c.Stack.Item())]; !dup {
			t.numbers[itemKey(c.Stack.Item())] = uint16(len(t.stacks))
		}
		t.stacks = append(t.stacks, c.Stack)
	}
	return t
}

// blockOf returns the block that an item places, or 0.
func blockOf(it world.Item) uint32 {
	if b, ok := it.(*bare); ok {
		return b.block
	}
	if b, ok := it.(world.Block); ok {
		return world.DefaultBlockRegistry.BlockRuntimeID(b)
	}
	return 0
}

func (t *itemTable) number(it world.Item) uint16 {
	if it == nil {
		return 0
	}
	if name, _ := it.EncodeItem(); name == "minecraft:air" {
		return 0
	}
	if _, _, ok := world.ItemRuntimeID(it); !ok {
		return 0
	}
	key := itemKey(it)
	if n, ok := t.numbers[key]; ok {
		return n
	}
	n := uint16(len(t.stacks))
	t.numbers[key] = n
	t.stacks = append(t.stacks, item.NewStack(it, 1))
	return n
}

// Block flags, kinds and uses. Keep them in step with src/blocks.blood and src/items.blood.
const (
	flagOpaque      = 1
	flagSolid       = 2
	flagReplaceable = 4
	flagGravity     = 16
	flagWater       = 64
	flagLava        = 128

	kindCraftingTable = 1
	kindChest         = 2
	kindBarrel        = 3
	kindFurnace       = 4
	kindDoor          = 5

	useWaterBucket = 1
	useLavaBucket  = 2
	useBucket      = 3
	useFlint       = 4
	useFireCharge  = 5
)

var plants = strings.Fields(`short_grass fern tall_grass large_fern dandelion poppy blue_orchid allium azure_bluet
	red_tulip orange_tulip white_tulip pink_tulip oxeye_daisy cornflower lily_of_the_valley sunflower lilac rose_bush
	peony deadbush oak_sapling spruce_sapling birch_sapling jungle_sapling acacia_sapling dark_oak_sapling
	cherry_sapling brown_mushroom red_mushroom seagrass wheat carrots potatoes beetroot melon_stem pumpkin_stem
	reeds cactus snow_layer bamboo_sapling pink_petals wildflowers bush firefly_bush leaf_litter short_dry_grass
	tall_dry_grass wither_rose torchflower crimson_fungus warped_fungus kelp`)

// blocks renders the properties of every block state in records of 32 bytes.
func blocks(items *itemTable) []byte {
	br := world.DefaultBlockRegistry
	var out bytes.Buffer
	with := func(name string, props map[string]any, key string, v any) (uint16, bool) {
		m := map[string]any{}
		for k, p := range props {
			m[k] = p
		}
		m[key] = v
		rid, ok := br.StateToRuntimeID(name, m)
		return uint16(rid), ok
	}
	tools := []item.Tool{
		item.Pickaxe{Tier: item.ToolTierNetherite}, item.Axe{Tier: item.ToolTierNetherite}, item.Shovel{Tier: item.ToolTierNetherite},
		item.Hoe{Tier: item.ToolTierNetherite}, item.Sword{Tier: item.ToolTierNetherite}, item.Shears{},
	}
	tiers := []item.ToolTier{item.ToolTierWood, item.ToolTierStone, item.ToolTierIron, item.ToolTierDiamond}
	for rid := range uint32(br.BlockCount()) {
		b, _ := br.BlockByRuntimeID(rid)
		name, props, _ := br.RuntimeIDToState(rid)
		short := strings.TrimPrefix(name, "minecraft:")
		hardness, flags := float32(1), byte(0)
		var effective, needed, level, kind, depth, mateSide, support byte
		var mate, toggled uint16
		type drop struct {
			item     uint16
			min, max byte
			chance   byte
		}
		var drops [3]drop

		if br.FilteringBlock(rid) == 15 {
			flags |= flagOpaque
		}
		if solid(b) {
			flags |= flagSolid
		}
		if r, ok := b.(block.Replaceable); ok && r.ReplaceableBy(block.Stone{}) {
			flags |= flagReplaceable
		}
		switch short {
		case "seagrass", "short_dry_grass", "tall_dry_grass", "leaf_litter":
			flags |= flagReplaceable
		case "snow_layer":
			if props["height"] == int32(0) {
				flags |= flagReplaceable
				flags &^= flagSolid
			}
		}
		if slices.Contains(plants, short) {
			support = 1
			if short != "cactus" && short != "snow_layer" {
				flags &^= flagSolid | flagOpaque
			}
		}
		if _, ok := b.(interface {
			Solidifies(cube.Pos, *world.Tx) bool
		}); ok || short == "sand" || short == "red_sand" || short == "gravel" {
			flags |= flagGravity
		}
		switch b := b.(type) {
		case block.Water:
			flags |= flagWater
			depth = byte(props["liquid_depth"].(int32))
		case block.Lava:
			flags |= flagLava
			depth = byte(props["liquid_depth"].(int32))
		case block.CraftingTable:
			kind = kindCraftingTable
		case block.Chest:
			kind = kindChest
		case block.Barrel:
			kind = kindBarrel
		case block.Furnace:
			kind = kindFurnace
			other := "minecraft:lit_furnace"
			if b.Lit {
				other = "minecraft:furnace"
			}
			v, _ := br.StateToRuntimeID(other, props)
			toggled = uint16(v)
		case block.Torch:
			if side := byte(b.Facing); side < 6 {
				support = side + 1
			}
		case block.Ladder:
			if side := props["facing_direction"].(int32); side >= 2 {
				support = byte(cube.Face(side).Opposite()) + 1
			}
		}
		if short == "trapped_chest" || strings.HasSuffix(short, "copper_chest") {
			kind = kindChest
		}
		if open, ok := props["open_bit"].(bool); ok && kind == 0 && short != "iron_door" && short != "iron_trapdoor" && short != "lever" {
			if v, ok := with(name, props, "open_bit", !open); ok {
				kind, toggled = kindDoor, v
			}
		}
		if upper, ok := props["upper_block_bit"].(bool); ok {
			if v, ok := with(name, props, "upper_block_bit", !upper); ok {
				mate, mateSide = v, byte(cube.FaceUp)+1
				if upper {
					mateSide, support = byte(cube.FaceDown)+1, 0
				} else if strings.HasSuffix(short, "_door") {
					support = 1
				}
			}
		}
		if bed, ok := b.(block.Bed); ok {
			v, _ := with(name, props, "head_piece_bit", 1-props["head_piece_bit"].(uint8))
			mate, mateSide = v, byte(bed.Facing.Face())+1
			if bed.Head {
				mateSide = byte(bed.Facing.Opposite().Face()) + 1
			}
		}

		if breakable, ok := b.(block.Breakable); ok {
			info := breakable.BreakInfo()
			hardness = float32(info.Hardness)
			var best item.Tool = item.ToolNone{}
			for _, t := range tools {
				if info.Effective(t) {
					effective, best = toolNumber(t.ToolType()), t
					break
				}
			}
			if !info.Harvestable(item.ToolNone{}) {
				needed = 255 // Never, unless one of the tools does it.
				for _, t := range tools {
					if info.Harvestable(t) {
						needed, level, best = toolNumber(t.ToolType()), 0, t
						break
					}
				}
				for _, tier := range slices.Backward(tiers) {
					var t item.Tool = item.Pickaxe{Tier: tier}
					if needed == toolNumber(item.TypeShovel) {
						t = item.Shovel{Tier: tier}
					}
					if toolNumber(t.ToolType()) == needed && info.Harvestable(t) {
						level = byte(tier.HarvestLevel)
					}
				}
			}
			if info.Drops != nil {
				drops = [3]drop{}
				type tally struct {
					item          uint16
					min, max, hit int
				}
				var seen []tally
				const samples = 400
				for range samples {
					for _, s := range info.Drops(best, nil) {
						n := items.number(s.Item())
						if n == 0 || s.Count() == 0 {
							continue
						}
						i := slices.IndexFunc(seen, func(t tally) bool { return t.item == n })
						if i < 0 {
							seen = append(seen, tally{n, s.Count(), s.Count(), 0})
							i = len(seen) - 1
						}
						seen[i].min, seen[i].max = min(seen[i].min, s.Count()), max(seen[i].max, s.Count())
						seen[i].hit++
					}
				}
				for i, t := range seen {
					if i < len(drops) {
						drops[i] = drop{t.item, byte(t.min), byte(t.max), byte(max(1, t.hit*255/samples))}
					}
				}
			}
		} else if i, ok := b.(world.Item); ok && flags&(flagWater|flagLava) == 0 {
			drops[0] = drop{items.number(i), 1, 1, 255}
		} else if n := items.numbers[name+" 0"]; n != 0 && !slices.Contains(lost, short) {
			drops[0] = drop{n, 1, 1, 255} // One that Dragonfly does not have.
		}
		switch b.(type) {
		case block.Bedrock, block.Barrier, block.InvisibleBedrock, block.EndPortal, block.EndPortalFrame, block.Portal, block.Light:
			hardness, drops = -1, [3]drop{}
		}
		if slices.Contains(plants, short) && short != "cactus" && short != "snow_layer" {
			hardness = 0
		}
		if (mateSide == byte(cube.FaceDown)+1 || (short == "bed" && props["head_piece_bit"] == uint8(1))) && short != "bamboo" {
			drops = [3]drop{} // One half of two drops for both.
		}

		rec := binary.LittleEndian.AppendUint32(nil, math.Float32bits(hardness))
		rec = append(rec, flags, effective, needed, level, kind, depth, mateSide, support)
		rec = binary.LittleEndian.AppendUint16(rec, mate)
		rec = binary.LittleEndian.AppendUint16(rec, toggled)
		for _, d := range drops {
			rec = append(binary.LittleEndian.AppendUint16(rec, d.item), d.min, d.max)
		}
		entity := byte(0)
		if n, ok := b.(world.NBTer); ok && br.NBTBlock(rid) {
			entity = entityNumber(n)
		}
		if name := extraEntities[short]; name != "" {
			entity = entityByName(name)
		} else if strings.HasSuffix(short, "copper_chest") {
			entity = entityByName("Chest")
		} else if strings.HasSuffix(short, "_hanging_sign") {
			entity = entityByName("HangingSign")
		}
		rec = append(rec, drops[0].chance, drops[1].chance, drops[2].chance, entity)
		out.Write(rec)
	}
	return out.Bytes()
}

// lost are blocks without code in Dragonfly that leave nothing behind.
var lost = strings.Fields(`mob_spawner trial_spawner vault budding_amethyst frog_spawn suspicious_sand suspicious_gravel
	turtle_egg sniffer_egg sculk sculk_vein sculk_catalyst sculk_shrieker sculk_sensor glow_lichen brown_mushroom_block
	red_mushroom_block mushroom_stem chorus_plant creaking_heart small_amethyst_bud medium_amethyst_bud
	large_amethyst_bud amethyst_cluster hanging_roots seagrass short_dry_grass tall_dry_grass bush weeping_vines
	twisting_vines bee_nest brittle_ice`)

// entityNames are the names of block entities, whose numbers count from 1.
var entityNames []string

// extraEntities are blocks with a block entity that Dragonfly does not have.
var extraEntities = map[string]string{"mob_spawner": "MobSpawner", "flower_pot": "FlowerPot", "trapped_chest": "Chest",
	"bell": "Bell", "conduit": "Conduit", "daylight_detector": "DaylightDetector"}

func entityNumber(n world.NBTer) (number byte) {
	defer func() { _ = recover() }() // Some need a world to describe themselves.
	name, ok := n.EncodeNBT()["id"].(string)
	if !ok {
		return 0
	}
	return entityByName(name)
}

func entityByName(name string) byte {
	if i := slices.Index(entityNames, name); i >= 0 {
		return byte(i + 1)
	}
	entityNames = append(entityNames, name)
	return byte(len(entityNames))
}

// toolNumber numbers tool types: 0 is none.
func toolNumber(t item.ToolType) byte {
	return byte(1 + slices.Index([]item.ToolType{item.TypePickaxe, item.TypeAxe, item.TypeHoe, item.TypeShovel, item.TypeShears, item.TypeSword}, t))
}

// solid returns whether the block has a collision box.
func solid(b world.Block) (ok bool) {
	switch b.(type) {
	case block.Water, block.Lava, block.Air:
		return false
	}
	defer func() {
		if recover() != nil { // Models that depend on their neighbours are solid ones.
			ok = true
		}
	}()
	return len(b.Model().BBox(cube.Pos{}, nil)) > 0
}

// eater records what eating something does.
type eater struct {
	item.Consumer
	food       int
	saturation float64
}

func (e *eater) Saturate(food int, saturation float64) { e.food, e.saturation = food, saturation }
func (*eater) AddEffect(effect.Effect)                 {}
func (*eater) RemoveEffect(effect.Type)                {}
func (*eater) Position() mgl64.Vec3                    { return mgl64.Vec3{} }

func ticks(d time.Duration) uint16 { return uint16(min(int64(d/(50*time.Millisecond)), 65535)) }

// itemRecords renders the properties of every item in records of 48 bytes.
func itemRecords(items *itemTable) []byte {
	var out bytes.Buffer
	// Smelting products and leftovers may add items, so the table can grow on the way.
	for n := 0; n < len(items.stacks); n++ {
		rec := make([]byte, 48)
		put16 := func(at int, v uint16) { binary.LittleEndian.PutUint16(rec[at:], v) }
		put32 := func(at int, v uint32) { binary.LittleEndian.PutUint32(rec[at:], v) }
		float := func(at int, v float64) { put32(at, math.Float32bits(float32(v))) }
		s := items.stacks[n]
		if n == 0 || s.Empty() {
			out.Write(rec)
			continue
		}
		it := s.Item()
		id, meta, _ := world.ItemRuntimeID(it)
		put32(0, uint32(id))
		put32(4, uint32(uint16(meta)))
		put32(8, blockOf(it))
		rec[12] = byte(s.MaxCount())
		if t, ok := it.(item.Tool); ok {
			rec[13], rec[14] = toolNumber(t.ToolType()), byte(t.HarvestLevel())
			float(20, t.BaseMiningEfficiency(block.Stone{}))
		}
		if d, ok := it.(item.Durable); ok {
			put16(16, uint16(d.DurabilityInfo().MaxDurability))
		}
		if a, ok := it.(item.Armour); ok {
			rec[18] = byte(a.DefencePoints())
			switch it.(type) {
			case item.HelmetType:
				rec[15] = 1
			case item.ChestplateType:
				rec[15] = 2
			case item.LeggingsType:
				rec[15] = 3
			case item.BootsType:
				rec[15] = 4
			}
		}
		if w, ok := it.(item.Weapon); ok {
			float(24, w.AttackDamage())
		} else {
			float(24, 1)
		}
		if b, ok := it.(*bare); ok {
			stack, durability, attack, food, saturation := b.traits()
			rec[12], rec[19] = byte(stack), byte(food)
			put16(16, uint16(durability))
			float(24, attack)
			float(28, saturation)
		}
		if c, ok := it.(item.Consumable); ok {
			func() {
				defer func() { _ = recover() }() // Potions and milk need more than a mouth.
				e := &eater{}
				rest := c.Consume(nil, e)
				rec[19] = byte(e.food)
				float(28, e.saturation)
				if !rest.Empty() {
					put16(36, items.number(rest.Item()))
				}
				if c.AlwaysConsumable() {
					rec[39] = 1
				}
			}()
		}
		if f, ok := it.(item.Fuel); ok {
			put16(32, ticks(f.FuelInfo().Duration))
			if r := f.FuelInfo().Residue; !r.Empty() {
				put16(36, items.number(r.Item()))
			}
		}
		if m, ok := it.(item.Smeltable); ok && !m.SmeltInfo().Product.Empty() {
			put16(34, items.number(m.SmeltInfo().Product.Item()))
		}
		switch name, _ := it.EncodeItem(); name {
		case "minecraft:water_bucket":
			rec[38] = useWaterBucket
		case "minecraft:lava_bucket":
			rec[38] = useLavaBucket
		case "minecraft:bucket":
			rec[38] = useBucket
		case "minecraft:flint_and_steel":
			rec[38] = useFlint
		case "minecraft:fire_charge":
			rec[38] = useFireCharge
		}
		out.Write(rec)
	}
	return append(binary.LittleEndian.AppendUint32(nil, uint32(len(items.stacks))), out.Bytes()...)
}

// recipes renders the recipes of the crafting table: u32 count, then for each u32 network ID, u8
// inputs, u8 outputs, u8 whether it fits a 2x2 grid, u8 where it is made (0 crafting table, 1
// stonecutter, 2 smithing table, 3 armour trims there); outputs as u16 item, u16 count; inputs as u16
// count, u16 number of choices and that many u16 items.
func recipes(items *itemTable) []byte {
	var out bytes.Buffer
	n := uint32(0)
	w16 := func(v uint16) { check(binary.Write(&out, binary.LittleEndian, v)) }
	var all []world.Item
	for _, it := range world.Items() {
		all = append(all, it)
	}
next:
	for i, r := range recipe.Recipes() {
		small, place := byte(0), byte(0)
		switch r := r.(type) {
		case recipe.Shaped:
			if r.Shape().Width() <= 2 && r.Shape().Height() <= 2 {
				small = 1
			}
		case recipe.Shapeless:
			if len(r.Input()) <= 4 {
				small = 1
			}
		case recipe.SmithingTransform:
			place = 2
		case recipe.SmithingTrim:
			place = 3
		default:
			continue
		}
		switch r.Block() {
		case "crafting_table", "smithing_table":
		case "stonecutter":
			place = 1
		default:
			continue
		}
		var inputs []recipe.Item
		var choices [][]uint16
		for _, in := range r.Input() {
			if in.Empty() {
				continue
			}
			var c []uint16
			switch in := in.(type) {
			case item.Stack:
				if _, any := in.Value("variants"); any {
					name, _ := in.Item().EncodeItem()
					for _, it := range all {
						if other, _ := it.EncodeItem(); other == name {
							c = append(c, items.number(it))
						}
					}
				} else {
					c = append(c, items.number(in.Item()))
				}
			case recipe.ItemTag:
				for _, it := range all {
					if name, _ := it.EncodeItem(); in.Contains(name) {
						c = append(c, items.number(it))
					}
				}
			}
			c = slices.DeleteFunc(c, func(v uint16) bool { return v == 0 })
			if len(c) == 0 {
				continue next
			}
			inputs, choices = append(inputs, in), append(choices, c)
		}
		// Inputs with fewer choices first, so that one with many does not take their items.
		order := make([]int, len(inputs))
		for k := range order {
			order[k] = k
		}
		if place == 0 {
			slices.SortStableFunc(order, func(a, b int) int { return len(choices[a]) - len(choices[b]) })
		}
		check(binary.Write(&out, binary.LittleEndian, uint32(i+1)))
		out.Write([]byte{byte(len(inputs)), byte(len(r.Output())), small, place})
		for _, o := range r.Output() {
			w16(items.number(o.Item()))
			w16(uint16(o.Count()))
		}
		for _, k := range order {
			w16(uint16(inputs[k].Count()))
			w16(uint16(len(choices[k])))
			for _, c := range choices[k] {
				w16(c)
			}
		}
		n++
	}
	fmt.Println("recipes:", n, "items:", len(items.stacks))
	return append(binary.LittleEndian.AppendUint32(nil, n), out.Bytes()...)
}
