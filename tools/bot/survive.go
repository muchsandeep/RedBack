package main

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const (
	hotbar    = protocol.ContainerHotBar
	inventory = protocol.ContainerInventory
	grid      = protocol.ContainerCraftingInput
)

func itemName(i protocol.ItemInstance) string {
	if i.Stack.Count == 0 {
		return ""
	}
	if it, ok := world.ItemByRuntimeID(i.Stack.NetworkID, int16(i.Stack.MetadataValue)); ok {
		name, _ := it.EncodeItem()
		return strings.TrimPrefix(name, "minecraft:")
	}
	name, _ := itemNames.Load(i.Stack.NetworkID)
	return strings.TrimPrefix(fmt.Sprint(name), "minecraft:")
}

// itemNames holds what the server calls its items, as the library does not know all of them.
var itemNames sync.Map

// count returns how many items with this name are in the inventory.
func (b *bot) count(name string) int {
	return see(b, func() int {
		n := 0
		for _, i := range b.slots {
			if itemName(i) == name {
				n += int(i.Stack.Count)
			}
		}
		return n
	})
}

// find returns the slot of an item, or -1.
func (b *bot) find(name string) int32 {
	return see(b, func() int32 {
		for i := range uint32(36) {
			if itemName(b.slots[i]) == name {
				return int32(i)
			}
		}
		return -1
	})
}

// has waits until the inventory holds this many items.
func (b *bot) has(name string, n int) bool {
	for range 300 {
		if b.count(name) == n {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func (b *bot) hold(slot int32) {
	b.send(&packet.MobEquipment{EntityRuntimeID: 1, HotBarSlot: byte(slot), InventorySlot: byte(slot)})
}

// items sends a request and waits for the answer.
func (b *bot) items(actions ...protocol.StackRequestAction) bool {
	n := see(b, func() int { return len(b.stacks) })
	b.send(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -5, Actions: actions}}})
	return b.until(func() bool { return len(b.stacks) > n }) && see(b, func() bool { return b.stacks[n].Status == protocol.ItemStackResponseStatusOK })
}

func move(count byte, from, to protocol.StackRequestSlotInfo) protocol.StackRequestAction {
	a := &protocol.PlaceStackRequestAction{}
	a.Count, a.Source, a.Destination = count, from, to
	return a
}

func take(from protocol.StackRequestSlotInfo, count byte) protocol.StackRequestAction {
	a := &protocol.ConsumeStackRequestAction{}
	a.Count, a.Source = count, from
	return a
}

// dig breaks a block as survival players do and waits for the time it takes.
func (b *bot) dig(pos protocol.BlockPos, ticks int) {
	b.act(protocol.PlayerActionStartBreak, pos)
	time.Sleep(time.Duration(ticks) * 50 * time.Millisecond)
	b.act(protocol.PlayerActionPredictDestroyBlock, pos)
}

func (b *bot) block(pos protocol.BlockPos) uint32 {
	if id, ok := b.blocks[pos]; ok {
		return id
	}
	c := b.chunks[protocol.ChunkPos{pos[0] >> 4, pos[2] >> 4}]
	if c == nil {
		return 0
	}
	return c.Block(uint8(pos[0]&15), int16(pos[1]), uint8(pos[2]&15), 0)
}

func (b *bot) becomes(pos protocol.BlockPos, name string, props map[string]any) bool {
	want := block(name, props)
	return b.until(func() bool { return b.block(pos) == want })
}

// recipes holds the network IDs of recipes by what they make.
var recipes = map[string]uint32{}

var learned sync.Once

func learn(pk *packet.CraftingData) {
	note := func(id uint32, output []protocol.ItemStack, input []protocol.ItemDescriptorCount) {
		name := itemName(protocol.ItemInstance{Stack: output[0]})
		_, known := recipes[name]
		oak := slices.ContainsFunc(input, func(d protocol.ItemDescriptorCount) bool {
			i, ok := d.Descriptor.(*protocol.DefaultItemDescriptor)
			return ok && (i.Name == "minecraft:oak_log" || i.Name == "minecraft:oak_planks")
		})
		if !known || oak {
			recipes[name] = id
		}
	}
	for _, r := range pk.SmithingTransformRecipes {
		recipes["smithing "+itemName(protocol.ItemInstance{Stack: r.Result})] = r.RecipeNetworkID
	}
	for _, r := range pk.SmithingTrimRecipes {
		recipes["trim"] = r.RecipeNetworkID
	}
	for _, r := range pk.ShapelessRecipes {
		if r.Block == "stonecutter" {
			if d, ok := r.Input[0].Descriptor.(*protocol.DefaultItemDescriptor); ok && d.Name == "minecraft:stone" {
				recipes["stonecutter "+itemName(protocol.ItemInstance{Stack: r.Output[0]})] = r.RecipeNetworkID
			}
			continue
		}
		note(r.RecipeNetworkID, r.Output, r.Input)
	}
	for _, r := range pk.ShapedRecipes {
		note(r.RecipeNetworkID, r.Output, r.Input)
	}
}

func recipeFor(output string) uint32 {
	return recipes[output]
}

// survive needs a flat world, survival mode, and Alice as an operator.
func survive(addr string) {
	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	b, err := join(addr, "Bob")
	if err != nil {
		check("Bob joins", false, err)
		return
	}
	air := world.DefaultBlockRegistry.AirRuntimeID()
	alice, bob := uint64(0), uint64(0)
	check("they see each other", a.until(func() bool { bob = a.entity("Bob"); return bob != 0 }) && b.until(func() bool { alice = b.entity("Alice"); return alice != 0 }))
	check("full health", a.stats["health"] == 20 && a.stats["player.hunger"] == 20, a.stats)
	give := func(to *bot, item string, n int) {
		have := to.count(item)
		out := a.command(fmt.Sprintf("/give %q %s %d", to.name, item, n))
		check("giving "+item, strings.HasPrefix(out, "true Gave") && to.has(item, have+n), out, to.count(item))
	}
	a.walk(mgl32.Vec3{20.5, -60 + eyes, 20.5})
	b.walk(mgl32.Vec3{40.5, -60 + eyes, 20.5})

	// Mining and picking up.
	ground := protocol.BlockPos{22, -61, 20}
	a.act(protocol.PlayerActionPredictDestroyBlock, ground)
	check("no instant mining", a.until(func() bool { return a.blocks[ground] == block("minecraft:grass_block", nil) }))
	a.dig(ground, 18)
	check("mining dirt", a.until(func() bool { return a.blocks[ground] == air }))
	check("the drop appears", a.until(func() bool { return len(a.things) == 1 }), len(a.things))
	check("the drop falls into the hole", a.until(func() bool {
		for _, t := range a.things {
			return t.Position[1] < -60.5
		}
		return false
	}), len(a.things))
	a.walk(mgl32.Vec3{21.5, -60 + eyes, 20.5})
	a.walk(mgl32.Vec3{22.5, -61 + eyes, 20.5})
	check("picking it up", a.has("dirt", 1), a.slots[0])
	check("the drop disappears", a.until(func() bool { return len(a.things) == 0 }))

	// Tools.
	a.walk(mgl32.Vec3{20.5, -60 + eyes, 20.5})
	give(a, "stone", 5)
	give(a, "wooden_pickaxe", 1)
	a.click(protocol.BlockPos{20, -61, 22}, 1, a.find("stone"), mgl32.Vec3{0.5, 1, 0.5})
	stone := protocol.BlockPos{20, -60, 22}
	check("placing uses up an item", a.becomes(stone, "minecraft:stone", nil) && a.has("stone", 4))
	pick := a.find("wooden_pickaxe")
	a.hold(pick)
	a.dig(stone, 26)
	check("stone gives cobblestone", a.until(func() bool { return a.blocks[stone] == air }) && func() bool {
		a.walk(mgl32.Vec3{20.5, -60 + eyes, 22.5})
		return a.has("cobblestone", 1)
	}())
	check("the pickaxe wears out", a.until(func() bool { return a.slots[uint32(pick)].Stack.NBTData["Damage"] == int32(1) }), a.slots[uint32(pick)].Stack.NBTData)

	// Dropping: a key for the held item, or out of the inventory.
	at := a.find("cobblestone")
	old := a.slots[uint32(at)]
	one := old
	one.Stack.Count = 1
	a.walk(mgl32.Vec3{20.5, -60 + eyes, 21.5})
	a.yaw = 180 // North, away from where Alice stands.
	a.input(nil)
	a.send(&packet.InventoryTransaction{TransactionData: &protocol.NormalTransactionData{}, Actions: []protocol.InventoryAction{
		{SourceType: protocol.InventoryActionSourceWorld, NewItem: one},
		{SourceType: protocol.InventoryActionSourceContainer, WindowID: protocol.Option(int8(0)), InventorySlot: uint32(at), OldItem: old},
	}})
	check("dropping the held item", a.has("cobblestone", 0) && b.until(func() bool { return len(b.things) == 1 }), a.count("cobblestone"), len(b.things))
	time.Sleep(2500 * time.Millisecond)
	a.walk(mgl32.Vec3{20.5, -60 + eyes, 19})
	check("taking it back", a.has("cobblestone", 1))

	// Crafting.
	out := a.command("/clear")
	check("/clear", out == "true Removed all items of Alice" && a.until(func() bool { return a.slots[0].Stack.Count == 0 }), out)
	give(a, "oak_log", 4)
	a.send(&packet.Interact{ActionType: packet.InteractActionOpenInventory})
	craft := func(what string, output string, times byte, count byte, to int, consumed ...protocol.StackRequestAction) bool {
		return a.items(append(append([]protocol.StackRequestAction{&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: recipeFor(output), NumberOfCrafts: times}}, consumed...),
			move(count, slot(protocol.ContainerCreatedOutput, 50), slot(inventory, byte(to))))...)
	}
	log := byte(a.find("oak_log"))
	check("putting logs into the grid", a.items(move(4, slot(hotbar, log), slot(grid, 28))))
	check("crafting planks", craft("planks", "oak_planks", 3, 12, 9, take(slot(grid, 28), 3)))
	check("a recipe needs its ingredients", !craft("planks", "oak_planks", 2, 8, 10, take(slot(grid, 28), 2)))
	check("a table is needed for large recipes", !craft("chest", "chest", 1, 1, 12))
	check("filling the grid", a.items(move(1, slot(inventory, 9), slot(grid, 29)), move(1, slot(inventory, 9), slot(grid, 30)), move(1, slot(inventory, 9), slot(grid, 31)),
		move(1, slot(grid, 28), slot(inventory, 13)), move(1, slot(inventory, 9), slot(grid, 28))))
	check("crafting a table", craft("table", "crafting_table", 1, 1, 14, take(slot(grid, 28), 1), take(slot(grid, 29), 1), take(slot(grid, 30), 1), take(slot(grid, 31), 1)))
	check("the table goes to the hotbar", a.items(move(1, slot(inventory, 14), slot(hotbar, 3))))
	a.send(&packet.ContainerClose{WindowID: 0, ContainerType: 255})
	a.click(protocol.BlockPos{20, -61, 17}, 1, 3, mgl32.Vec3{0.5, 1, 0.5})
	table := protocol.BlockPos{20, -60, 17}
	check("placing the table", a.becomes(table, "minecraft:crafting_table", nil))
	a.click(table, 1, 5, mgl32.Vec3{0.5, 1, 0.5})
	check("opening the table", a.until(func() bool { return a.window != nil && a.window.ContainerType == 1 }))
	check("8 planks are left", a.items(move(8, slot(inventory, 9), slot(protocol.ContainerCursor, 0))) && func() bool {
		var fill []protocol.StackRequestAction
		for i := range byte(9) {
			if i != 4 {
				fill = append(fill, move(1, slot(protocol.ContainerCursor, 0), slot(grid, 32+i)))
			}
		}
		return a.items(fill...)
	}())
	var used []protocol.StackRequestAction
	for i := range byte(9) {
		if i != 4 {
			used = append(used, take(slot(grid, 32+i), 1))
		}
	}
	check("crafting a chest", craft("chest", "chest", 1, 1, 9, used...))
	a.send(&packet.ContainerClose{WindowID: a.window.WindowID, ContainerType: a.window.ContainerType})
	check("closing the table", a.until(func() bool { return a.window == nil }))
	a.send(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -9, Actions: []protocol.StackRequestAction{
		&protocol.AutoCraftRecipeStackRequestAction{RecipeNetworkID: recipeFor("oak_planks"), NumberOfCrafts: 1},
		take(slot(inventory, 13), 1), move(4, slot(protocol.ContainerCreatedOutput, 50), slot(inventory, 20)),
	}}}})
	check("crafting straight from the inventory", a.until(func() bool { return a.stacks[len(a.stacks)-1].RequestID == -9 && a.stacks[len(a.stacks)-1].Status == 0 }), a.stacks[len(a.stacks)-1])

	// Chests.
	check("the chest goes to the hotbar", a.items(move(1, slot(inventory, 9), slot(hotbar, 4))))
	a.click(protocol.BlockPos{22, -61, 18}, 1, 4, mgl32.Vec3{0.5, 1, 0.5})
	chest := protocol.BlockPos{22, -60, 18}
	check("placing the chest", b.until(func() bool {
		name, _, _ := world.DefaultBlockRegistry.RuntimeIDToState(b.blocks[chest])
		return name == "minecraft:chest"
	}))
	a.click(chest, 1, 5, mgl32.Vec3{0.5, 1, 0.5})
	check("opening the chest", a.until(func() bool { return a.window != nil && a.window.ContainerType == 0 && len(a.content) == 27 }), a.window)
	b.walk(mgl32.Vec3{24.5, -60 + eyes, 18.5})
	b.click(chest, 1, 0, mgl32.Vec3{0.5, 1, 0.5})
	check("two players look into it", b.until(func() bool { return b.window != nil && len(b.content) == 27 }))
	check("putting planks into the chest", a.items(move(3, slot(inventory, 20), slot(protocol.ContainerLevelEntity, 5))))
	check("the other player sees them", b.until(func() bool { return itemName(b.content[5]) == "oak_planks" && b.content[5].Stack.Count == 3 }))
	b.items(move(1, slot(protocol.ContainerLevelEntity, 5), slot(hotbar, 0)))
	b.send(&packet.ContainerClose{WindowID: b.window.WindowID})
	a.send(&packet.ContainerClose{WindowID: a.window.WindowID})
	check("both close it", a.until(func() bool { return a.window == nil }) && b.until(func() bool { return b.window == nil }))

	// Furnaces.
	a.command("/clear Alice")
	give(a, "furnace", 1)
	give(a, "raw_iron", 2)
	give(a, "coal", 1)
	a.click(protocol.BlockPos{18, -61, 19}, 1, a.find("furnace"), mgl32.Vec3{0.5, 1, 0.5})
	furnace := protocol.BlockPos{18, -60, 19}
	a.until(func() bool { return a.blocks[furnace] != 0 })
	a.click(furnace, 1, 5, mgl32.Vec3{0.5, 1, 0.5})
	check("opening a furnace", a.until(func() bool { return a.window != nil && a.window.ContainerType == 2 && len(a.content) == 3 }), a.window)
	check("filling it", a.items(move(2, slot(hotbar, byte(a.find("raw_iron"))), slot(protocol.ContainerFurnaceIngredient, 0)), move(1, slot(hotbar, byte(a.find("coal"))), slot(protocol.ContainerFurnaceFuel, 1))))
	check("nothing goes into its result", !a.items(move(1, slot(protocol.ContainerFurnaceIngredient, 0), slot(protocol.ContainerFurnaceResult, 2))))
	check("the furnace burns", a.until(func() bool {
		name, _, _ := world.DefaultBlockRegistry.RuntimeIDToState(a.blocks[furnace])
		return name == "minecraft:lit_furnace" && a.data[1] > 0
	}), a.data)

	// Falling, eating and healing, while the furnace works.
	a.send(&packet.ContainerClose{WindowID: a.window.WindowID, ContainerType: 2})
	fall := func(p *bot, height float32) {
		start := see(p, func() mgl32.Vec3 { return p.pos })
		p.walk(start.Add(mgl32.Vec3{0, height, 0}))
		for y := height; y > 0; y -= 2 {
			p.walk(start.Add(mgl32.Vec3{0, y, 0}))
		}
		p.mu.Lock()
		p.pos = start
		p.mu.Unlock()
		p.input([]int32{packet.InputFlagVerticalCollision})
	}
	fall(b, 10)
	check("falling hurts", b.until(func() bool { return b.stats["health"] == 13 || b.stats["health"] == 14 }), b.stats)
	check("others see the pain", a.until(func() bool { return slices.Contains(a.events[bob], 2) }))
	check("health comes back", b.until(func() bool { return b.stats["health"] > 14 }), b.stats)
	for range 60 {
		b.input([]int32{packet.InputFlagStartJumping, packet.InputFlagStartSprinting})
	}
	check("effort makes hungry", b.until(func() bool { return b.stats["player.hunger"] < 20 }), b.stats)
	give(b, "bread", 2)
	food := see(b, func() float32 { return b.stats["player.hunger"] })
	b.hold(b.find("bread"))
	eat := func() {
		b.send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{ActionType: protocol.UseItemActionClickAir, HotBarSlot: b.find("bread"), HeldItem: b.slots[uint32(b.find("bread"))]}})
	}
	eat()
	check("others see the eating", a.until(func() bool { return a.flags[bob]&16 != 0 }))
	eat() // Too early.
	time.Sleep(1600 * time.Millisecond)
	eat()
	check("eating", b.has("bread", 1) && b.until(func() bool { return b.stats["player.hunger"] > food }), b.stats)

	// Fights.
	b.walk(mgl32.Vec3{22.5, -60 + eyes, 21.5})
	a.walk(mgl32.Vec3{20.5, -60 + eyes, 21.5})
	a.command("/heal Bob")
	give(a, "iron_sword", 1)
	give(b, "iron_chestplate", 1)
	hit := func() {
		a.send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{TargetEntityRuntimeID: bob, ActionType: protocol.UseItemOnEntityActionAttack, HotBarSlot: a.find("iron_sword"), HeldItem: a.slots[uint32(a.find("iron_sword"))]}})
	}
	hit()
	check("a sword hurts", b.until(func() bool { return b.stats["health"] < 20 && b.stats["health"] >= 12 }) && b.motion[0] > 0.3, b.stats, b.motion)
	bare := 20 - see(b, func() float32 { return b.stats["health"] })
	check("putting on armour", b.items(move(1, slot(hotbar, byte(b.find("iron_chestplate"))), slot(protocol.ContainerArmor, 1))) && a.until(func() bool { return a.armour[bob] != 0 }))
	check("a chestplate does not fit on the head", !b.items(move(1, slot(protocol.ContainerArmor, 1), slot(protocol.ContainerArmor, 0))))
	a.command("/heal Bob")
	b.until(func() bool { return b.stats["health"] == 20 })
	time.Sleep(550 * time.Millisecond)
	hit()
	check("armour helps", b.until(func() bool { return b.stats["health"] < 20 }) && 20-b.stats["health"] < bare, b.stats, bare)
	out = a.command("/kill Bob")
	check("dying", out == "true Killed Bob" && b.until(func() bool { return b.stats["health"] == 0 && len(b.deaths) == 1 }) && a.until(func() bool { return a.heard("Bob died") }), out)
	check("the dead drop their items", b.has("bread", 0) && a.until(func() bool { return len(a.things) >= 3 }), len(a.things))
	b.send(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: 1})
	check("coming back", b.until(func() bool { return b.respawns == 1 && b.stats["health"] == 20 && b.pos[0] == 8.5 }), b.pos)
	b.walk(b.pos)
	check("the others see the new body", a.until(func() bool { return a.entity("Bob") != 0 }))

	a.click(furnace, 1, 5, mgl32.Vec3{0.5, 1, 0.5})
	smelted := func() bool { return len(a.content) == 3 && itemName(a.content[2]) == "iron_ingot" }
	// That takes ten seconds, some of which have passed.
	check("iron is smelted", a.until(smelted) || a.until(smelted) || a.until(smelted) || a.until(smelted), a.content)
	a.send(&packet.ContainerClose{WindowID: a.window.WindowID, ContainerType: 2})

	// Liquids.
	a.command("/clear")
	a.command("/tp 60.5 -60 60.5")
	a.walk(a.pos)
	give(a, "water_bucket", 1)
	give(a, "lava_bucket", 1)
	a.click(protocol.BlockPos{62, -61, 60}, 1, a.find("water_bucket"), mgl32.Vec3{0.5, 1, 0.5})
	source := protocol.BlockPos{62, -60, 60}
	check("emptying a bucket", a.becomes(source, "minecraft:water", map[string]any{"liquid_depth": int32(0)}) && a.has("bucket", 1))
	check("water flows seven blocks", a.becomes(protocol.BlockPos{62, -60, 67}, "minecraft:flowing_water", map[string]any{"liquid_depth": int32(7)}), a.block(protocol.BlockPos{62, -60, 67}))
	time.Sleep(300 * time.Millisecond)
	check("and no further", a.block(protocol.BlockPos{62, -60, 68}) == air)
	a.click(protocol.BlockPos{60, -61, 62}, 1, a.find("lava_bucket"), mgl32.Vec3{0.5, 1, 0.5})
	check("lava turns to obsidian in water", a.becomes(protocol.BlockPos{60, -60, 62}, "minecraft:obsidian", nil), a.block(protocol.BlockPos{60, -60, 62}))
	a.click(source, 1, a.find("bucket"), mgl32.Vec3{0.5, 1, 0.5})
	check("filling a bucket", a.has("water_bucket", 1))
	check("the water dries up", a.until(func() bool {
		return a.block(protocol.BlockPos{62, -60, 66}) == air && a.block(protocol.BlockPos{63, -60, 60}) == air
	}) ||
		a.until(func() bool { return a.block(protocol.BlockPos{62, -60, 66}) == air }), a.block(protocol.BlockPos{62, -60, 66}))

	// Sand, torches and doors.
	a.command("/clear")
	a.command("/tp 90.5 -60 90.5")
	a.walk(a.pos)
	give(a, "sand", 1)
	give(a, "stone", 2)
	give(a, "torch", 1)
	give(a, "wooden_door", 1)
	p := protocol.BlockPos{92, -60, 90}
	a.click(protocol.BlockPos{92, -61, 90}, 1, a.find("stone"), mgl32.Vec3{0.5, 1, 0.5})
	a.click(p, 1, a.find("stone"), mgl32.Vec3{0.5, 1, 0.5})
	a.click(protocol.BlockPos{92, -59, 90}, 1, a.find("sand"), mgl32.Vec3{0.5, 1, 0.5})
	a.click(p, 3, a.find("torch"), mgl32.Vec3{0.5, 0.5, 1})
	torch := protocol.BlockPos{92, -60, 91}
	check("a torch on a wall", a.becomes(torch, "minecraft:torch", map[string]any{"torch_facing_direction": "north"}), a.block(torch))
	a.command("/gamemode creative")
	a.act(protocol.PlayerActionStartBreak, protocol.BlockPos{92, -59, 90})
	check("sand falls", a.becomes(protocol.BlockPos{92, -59, 90}, "minecraft:sand", nil) && a.until(func() bool { return a.block(protocol.BlockPos{92, -58, 90}) == air }))
	a.act(protocol.PlayerActionStartBreak, p)
	check("a torch without a wall falls off", a.until(func() bool { return a.block(torch) == air && len(a.things) > 0 }))
	a.click(protocol.BlockPos{88, -61, 90}, 1, a.find("wooden_door"), mgl32.Vec3{0.5, 1, 0.5})
	door := protocol.BlockPos{88, -60, 90}
	open := func(pos protocol.BlockPos) any {
		name, props, _ := world.DefaultBlockRegistry.RuntimeIDToState(a.block(pos))
		return fmt.Sprint(name, " ", props["open_bit"], " ", props["upper_block_bit"])
	}
	above := protocol.BlockPos{88, -59, 90}
	check("a door has two halves", a.until(func() bool {
		return open(door) == "minecraft:wooden_door false false" && open(above) == "minecraft:wooden_door false true"
	}), open(door), open(above))
	a.click(above, 3, 8, mgl32.Vec3{0.5, 0.5, 1})
	check("opening a door", a.until(func() bool {
		return open(door) == "minecraft:wooden_door true false" && open(above) == "minecraft:wooden_door true true"
	}), open(door), open(above))
	a.act(protocol.PlayerActionStartBreak, above)
	check("breaking both halves", a.until(func() bool { return a.block(door) == air && a.block(above) == air }))

	// Breaking a chest in survival.
	a.command("/gamemode survival")
	a.command("/clear")
	give(a, "diamond", 7)
	give(a, "netherite_sword", 1)
	a.command("/tp 21 -60 20")
	a.walk(a.pos)
	b.walk(mgl32.Vec3{24.5, -60 + eyes, 18.5})
	b.click(chest, 1, 0, mgl32.Vec3{0.5, 1, 0.5})
	b.until(func() bool { return b.window != nil })
	before := see(a, func() map[uint64]bool {
		m := map[uint64]bool{}
		for id := range a.things {
			m[uint64(id)] = true
		}
		return m
	})
	a.dig(chest, 80)
	check("a broken chest drops what was in it", a.until(func() bool {
		for id := range a.things {
			if !before[uint64(id)] {
				return a.block(chest) == air
			}
		}
		return false
	}), len(a.things), len(before))
	check("and closes", b.until(func() bool { return b.window == nil }))

	// More commands.
	out = a.command("/time set noon")
	check("/time", out == "true The time is now 6000" && b.until(func() bool { return b.time == 6000 }), out)
	out = b.command("/give Bob diamond 1")
	check("only operators can give", strings.HasPrefix(out, "false Only"), out)
	out = b.command("/msg Alice psst")
	check("/msg", out == "true You whispered to Alice" && a.until(func() bool { return a.heard("Bob whispers: psst") }), out)
	out = a.command("/save")
	check("/save", out == "true Everything is saved", out)
	out = a.command("/ban Bob")
	check("/ban", out == "true Bob is banned now" && b.until(func() bool { return b.err != nil }), out)
	_, err = join(addr, "Bob")
	check("a banned player stays out", err != nil && strings.Contains(err.Error(), "banned"), err)
	a.command("/pardon Bob")
	c, err := join(addr, "Bob")
	check("/pardon", err == nil && a.until(func() bool { return len(a.listed) == 2 }), err)
	out = a.command("/kick Bob being silly")
	check("/kick", out == "true Kicked Bob" && c.until(func() bool { return c.err != nil && strings.Contains(c.err.Error(), "being silly") }), out, c.err)
	a.walk(mgl32.Vec3{25.5, -60 + eyes, 25.5})
	time.Sleep(200 * time.Millisecond)
	check("nobody was disconnected by an error", a.err == nil, a.err)
	_ = a.conn.Close()
}

// survived checks that a restarted server remembers Alice, and the furnace that was burning.
func survived(addr string) {
	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	check("she is where she was", a.pos[0] == 25.5 && a.pos[2] == 25.5, a.pos)
	check("she has what she had", a.has("diamond", 7) && a.has("netherite_sword", 1), a.count("diamond"))
	a.walk(mgl32.Vec3{20.5, -60 + eyes, 20.5})
	a.until(func() bool { return a.holes() == 0 })
	a.click(protocol.BlockPos{18, -60, 19}, 1, 5, mgl32.Vec3{0.5, 1, 0.5})
	check("the furnace has what it had", a.until(func() bool { return len(a.content) == 3 && itemName(a.content[2]) == "iron_ingot" }), a.content)
	check("no errors", a.err == nil, a.err)
}

// terrain needs a normal world. The number it prints depends on every block around the spawn.
func terrain(addr string) {
	b, err := join(addr, "Hiker")
	if err != nil {
		check("joining", false, err)
		return
	}
	check("all chunks arrive", b.until(func() bool { return b.holes() == 0 }), b.holes(), b.err)
	feet := protocol.BlockPos{int32(b.pos[0]), int32(b.pos[1] - eyes), int32(b.pos[2])}
	if b.pos[0] < 0 {
		feet[0]--
	}
	if b.pos[2] < 0 {
		feet[2]--
	}
	air := world.DefaultBlockRegistry.AirRuntimeID()
	below := feet
	below[1]--
	check("the player stands on the ground", b.block(below) != air && b.block(feet) != b.block(below), b.pos)
	h := fnv.New64a()
	kinds := map[uint32]bool{}
	centre := protocol.ChunkPos{feet[0] >> 4, feet[2] >> 4}
	for x := centre[0] - 5; x <= centre[0]+5; x++ {
		for z := centre[1] - 5; z <= centre[1]+5; z++ {
			c := b.chunks[protocol.ChunkPos{x, z}]
			for i := range 65536 {
				id := c.Block(uint8(i>>4&15), int16(i>>8)-64, uint8(i&15), 0)
				kinds[id] = true
				_, _ = h.Write([]byte{byte(id), byte(id >> 8)})
			}
		}
	}
	check("the world is varied", len(kinds) > 25, len(kinds))
	check("no errors", b.err == nil, b.err)
	fmt.Println("world", h.Sum64())
}
