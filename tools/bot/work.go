package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

var created = slot(protocol.ContainerCreatedOutput, 50)

// starts opens the window of a station, which has no content of its own.
func (b *bot) starts(pos protocol.BlockPos, kind byte) bool {
	b.closes()
	b.touch(pos)
	return b.until(func() bool { return b.window != nil && b.window.ContainerType == kind })
}

// with moves an item out of the hotbar.
func (b *bot) with(item string, count byte, to protocol.StackRequestSlotInfo) bool {
	return b.items(move(count, slot(hotbar, byte(b.find(item))), to))
}

// renames does work at an anvil that needs a text.
func (b *bot) renames(text string, actions ...protocol.StackRequestAction) bool {
	n := see(b, func() int { return len(b.stacks) })
	all := append([]protocol.StackRequestAction{&protocol.CraftRecipeOptionalStackRequestAction{}}, actions...)
	b.send(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -5, Actions: all, FilterStrings: []string{text}}}})
	return b.until(func() bool { return len(b.stacks) > n }) && see(b, func() bool { return b.stacks[n].Status == protocol.ItemStackResponseStatusOK })
}

func (b *bot) extra(at uint32) map[string]any {
	return see(b, func() map[string]any { return b.slots[at].Stack.NBTData })
}

// fresh empties the inventory and asks for it again.
func (b *bot) fresh() {
	b.closes()
	b.empty()
}

// refresh drops something that is not there, whereupon it sends the inventory again.
func (b *bot) refresh() {
	b.mu.Lock()
	clear(b.slots)
	b.mu.Unlock()
	stone := protocol.ItemInstance{Stack: protocol.ItemStack{ItemType: protocol.ItemType{NetworkID: 1}, Count: 1}}
	b.send(&packet.InventoryTransaction{TransactionData: &protocol.NormalTransactionData{}, Actions: []protocol.InventoryAction{
		{SourceType: protocol.InventoryActionSourceWorld, NewItem: stone},
		{SourceType: protocol.InventoryActionSourceContainer, WindowID: protocol.Option(int8(0)), InventorySlot: 35, OldItem: stone},
	}})
	b.until(func() bool { return len(b.slots) >= 36 })
}

func (b *bot) levelIs(n float32) bool {
	return b.until(func() bool { return b.stats["player.level"] == n })
}

// work tests anvils, grindstones, stonecutters, smithing tables, name tags and trades.
func work(addr string) {
	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	a.command("/gamerule doMobLoot false")
	a.stand(3.5, 25.5)
	a.fresh()

	// Names.
	anvil := at(2, 0, 23)
	a.set("anvil", anvil)
	a.command("/xp 30L")
	sword := a.get("iron_sword", 1)
	check("an anvil opens", a.starts(anvil, protocol.ContainerTypeAnvil))
	check("it takes a sword", a.with("iron_sword", 1, slot(protocol.ContainerAnvilInput, 1)))
	check("nothing to do is refused", !a.renames(""))
	check("it names the sword", a.renames("  Biter ", take(slot(protocol.ContainerAnvilInput, 1), 1), move(1, created, slot(hotbar, byte(sword)))))
	check("for one level", a.levelIs(29), a.stats)
	a.closes()
	a.refresh()
	display, _ := a.extra(uint32(sword))["display"].(map[string]any)
	check("the name shows", display["Name"] == "Biter", a.extra(uint32(sword)))

	// Repairs and books.
	a.get("iron_ingot", 5)
	a.starts(anvil, protocol.ContainerTypeAnvil)
	a.with("iron_sword", 1, slot(protocol.ContainerAnvilInput, 1))
	check("a whole sword needs no iron", a.with("iron_ingot", 5, slot(protocol.ContainerAnvilMaterial, 2)) && !a.renames("Biter"))
	a.closes()
	a.fresh()

	// Merging two damaged pickaxes at a grindstone and with an anvil.
	grindstone := at(4, 0, 23)
	a.set("grindstone", grindstone)
	pick := a.get("diamond_pickaxe", 1)
	a.hold(pick)
	check("/enchant", strings.HasPrefix(a.command("/enchant Alice efficiency 3"), "true"))
	a.until(func() bool { return a.slots[uint32(pick)].Stack.NBTData["ench"] != nil })
	check("a grindstone opens", a.starts(grindstone, protocol.ContainerTypeGrindstone))
	check("it takes a pickaxe", a.with("diamond_pickaxe", 1, slot(protocol.ContainerGrindstoneInput, 16)))
	before := see(a, func() float32 { return a.stats["player.level"] + a.stats["player.experience"] })
	check("it takes the enchantment off", a.items(&protocol.CraftGrindstoneRecipeStackRequestAction{NumberOfCrafts: 1}, take(slot(protocol.ContainerGrindstoneInput, 16), 1), move(1, created, slot(hotbar, byte(pick)))))
	a.closes()
	a.refresh()
	check("the pickaxe is plain", a.extra(uint32(pick))["ench"] == nil, a.extra(uint32(pick)))
	a.stand(4.5, 23.9)
	check("there is experience", a.until(func() bool { return a.stats["player.level"]+a.stats["player.experience"] > before }), a.stats)
	a.stand(3.5, 25.5)
	a.fresh()

	// Books go onto items.
	book := a.get("book", 1)
	a.hold(book)
	check("a book can be enchanted", strings.HasPrefix(a.command("/enchant Alice sharpness 3"), "true") && a.until(func() bool { return itemName(a.slots[uint32(book)]) == "enchanted_book" }), a.slots[uint32(book)])
	a.get("diamond_sword", 1)
	a.command("/xp 30L")
	a.starts(anvil, protocol.ContainerTypeAnvil)
	a.with("diamond_sword", 1, slot(protocol.ContainerAnvilInput, 1))
	a.with("enchanted_book", 1, slot(protocol.ContainerAnvilMaterial, 2))
	had := see(a, func() float32 { return a.stats["player.level"] })
	check("a book enchants a sword", a.renames("", take(slot(protocol.ContainerAnvilInput, 1), 1), take(slot(protocol.ContainerAnvilMaterial, 2), 1), move(1, created, slot(hotbar, 5))))
	check("for three levels", a.levelIs(had-3), had, a.stats)
	a.closes()
	a.refresh()
	check("it remembers the work", a.extra(5)["ench"] != nil && a.extra(5)["RepairCost"] == int32(1), a.extra(5))
	a.fresh()

	// Stonecutter.
	cutter := at(6, 0, 23)
	a.set("stonecutter_block", cutter)
	a.stand(5.5, 25.5)
	a.get("stone", 10)
	check("a stonecutter opens", a.starts(cutter, protocol.ContainerTypeStonecutter))
	a.with("stone", 10, slot(protocol.ContainerStonecutterInput, 3))
	check("it cuts", a.items(
		&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: recipes["stonecutter stone_bricks"], NumberOfCrafts: 4}, take(slot(protocol.ContainerStonecutterInput, 3), 4), move(4, created, slot(hotbar, 3))))
	check("more than there is is refused", !a.items(
		&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: recipes["stonecutter stone_bricks"], NumberOfCrafts: 7}, take(slot(protocol.ContainerStonecutterInput, 3), 7), move(7, created, slot(hotbar, 4))))
	a.closes()
	a.refresh()
	check("the rest comes back", a.until(func() bool { return a.many("stone_bricks") == 4 && a.many("stone") == 6 }), a.slots)
	a.fresh()

	// Smithing.
	smith := at(8, 0, 23)
	a.set("smithing_table", smith)
	a.stand(7.5, 25.5)
	chest := a.get("diamond_chestplate", 1)
	a.hold(chest)
	a.command("/enchant Alice protection 2")
	a.get("netherite_ingot", 1)
	a.get("netherite_upgrade_smithing_template", 1)
	input, material, template := slot(protocol.ContainerSmithingTableInput, 51), slot(protocol.ContainerSmithingTableMaterial, 52), slot(protocol.ContainerSmithingTableTemplate, 53)
	check("a smithing table opens", a.starts(smith, protocol.ContainerTypeSmithingTable))
	check("it takes three items", a.with("diamond_chestplate", 1, input) && a.with("netherite_ingot", 1, material) && a.with("netherite_upgrade_smithing_template", 1, template))
	check("it makes netherite", a.items(&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: recipes["smithing netherite_chestplate"], NumberOfCrafts: 1}, take(input, 1), take(material, 1), take(template, 1), move(1, created, slot(hotbar, 5))))
	a.closes()
	a.refresh()
	a.get("gold_ingot", 1)
	a.get("coast_armor_trim_smithing_template", 1)
	a.starts(smith, protocol.ContainerTypeSmithingTable)
	check("it takes them for a trim", a.with("netherite_chestplate", 1, input) && a.with("gold_ingot", 1, material) && a.with("coast_armor_trim_smithing_template", 1, template))
	check("it trims", a.items(&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: recipes["trim"], NumberOfCrafts: 1}, take(input, 1), take(material, 1), take(template, 1), move(1, created, slot(hotbar, 5))))
	a.closes()
	a.refresh()
	trim, _ := a.extra(5)["Trim"].(map[string]any)
	check("the trim shows", trim["Material"] == "gold" && trim["Pattern"] == "coast" && a.extra(5)["ench"] != nil, a.extra(5))
	a.stand(9.5, 25.5)
	a.set("chest", at(10, 0, 23))
	a.opens(at(10, 0, 23), 27)
	check("a chest takes it", a.with("netherite_chestplate", 1, slot(protocol.ContainerLevelEntity, 0)))
	a.closes()
	a.fresh()

	// Name tags.
	a.get("name_tag", 1)
	a.stand(3.5, 25.5)
	a.command("/xp 5L")
	a.starts(anvil, protocol.ContainerTypeAnvil)
	a.with("name_tag", 1, slot(protocol.ContainerAnvilInput, 1))
	check("a name tag gets a name", a.renames("Bessie", take(slot(protocol.ContainerAnvilInput, 1), 1), move(1, created, slot(hotbar, 0))))
	a.closes()
	cow := a.summon("cow", mgl32.Vec3{5.5, floor, 27.5})
	a.hold(0)
	a.on(cow, protocol.UseItemOnEntityActionInteract, 0)
	check("a cow gets a name", a.until(func() bool { return a.titles[cow] == "Bessie" && a.many("name_tag") == 0 }), a.titles)

	// Trading.
	a.fresh()
	a.command("/tp Alice 60.5 -60 25.5")
	a.stand(60.5, 25.5)
	a.set("composter", at(62, 0, 24))
	villager := a.summon("villager_v2", mgl32.Vec3{60.5, floor, 27.5})
	a.trades = nil
	offers := func() []offer { return see(a, func() []offer { return a.offers() }) }
	for range 5 { // It may be one that never works.
		a.on(villager, protocol.UseItemOnEntityActionInteract, 0)
		if a.until(func() bool { return a.trades != nil }) {
			break
		}
		villager = a.summon("villager_v2", mgl32.Vec3{60.5, floor, 27.5})
	}
	list := offers()
	check("a farmer trades", len(list) == 2 && a.trades.DisplayName == "Farmer" && a.trades.TradeTier == 0, a.trades, list)
	if len(list) == 0 {
		return
	}
	buy := func(o offer) bool {
		a.empty()
		a.get(o.BuyA.Name, int(o.BuyA.Count))
		in := slot(protocol.ContainerTradeTwoIngredientOne, 4)
		return a.with(o.BuyA.Name, o.BuyA.Count, in) && a.items(&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: uint32(o.NetID), NumberOfCrafts: 1}, take(in, o.BuyA.Count), move(o.Sell.Count, created, slot(hotbar, 6)))
	}
	check("a trade", buy(list[0]), list[0])
	a.refresh()
	check("brings something", itemName(a.slots[6]) == list[0].Sell.Name, a.slots[6])
	check("without the price it is refused", !a.items(&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: uint32(list[0].NetID), NumberOfCrafts: 1}, move(list[0].Sell.Count, created, slot(hotbar, 7))))
	// Ten trades are enough for the next tier, whatever they are.
	for range 9 {
		buy(list[0])
	}
	check("the farmer learns", a.until(func() bool { return a.trades.TradeTier == 1 }) && len(offers()) == 4, a.trades.TradeTier, offers())
	a.command("/save")
}

// worked checks what is left after a restart.
func worked(addr string) {
	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	a.stand(9.5, 25.5)
	check("the trim is still there", a.opens(at(10, 0, 23), 27) && fmt.Sprint(a.content[0].Stack.NBTData["Trim"]) == "map[Material:gold Pattern:coast]", a.content)
	a.closes()
	check("the cow still has its name", a.until(func() bool {
		for _, name := range a.titles {
			if name == "Bessie" {
				return true
			}
		}
		return false
	}), a.titles)
	a.command("/tp Alice 60.5 -60 25.5")
	a.stand(60.5, 25.5)
	a.until(func() bool { return len(a.shown("villager_v2")) > 0 })
	for _, id := range see(a, func() []uint64 { return a.shown("villager_v2") }) {
		a.on(id, protocol.UseItemOnEntityActionInteract, 0)
		if a.until(func() bool { return a.trades != nil }) {
			break
		}
	}
	check("the farmer is still one", a.trades != nil && a.trades.DisplayName == "Farmer" && a.trades.TradeTier == 1, a.trades)
}

type ware struct {
	Count byte
	Name  string
}
type offer struct {
	NetID      int32
	BuyA, Sell ware
}

// offers reads what the last trader offers.
func (b *bot) offers() (list []offer) {
	if b.trades == nil {
		return nil
	}
	var all map[string]any
	if err := nbt.UnmarshalEncoding(b.trades.SerialisedOffers, &all, nbt.NetworkLittleEndian); err != nil {
		check("reading offers", false, err)
	}
	recipes, _ := all["Recipes"].([]any)
	for _, r := range recipes {
		m := r.(map[string]any)
		if m["netId"] == nil { // Only says that there are higher tiers.
			continue
		}
		read := func(key string) ware {
			w := m[key].(map[string]any)
			return ware{w["Count"].(byte), strings.TrimPrefix(w["Name"].(string), "minecraft:")}
		}
		list = append(list, offer{m["netId"].(int32), read("buyA"), read("sell")})
	}
	return list
}

// ride tests boats, minecarts and rails.
func ride(addr string) {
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
	alice := uint64(0)
	b.until(func() bool { alice = b.entity("Alice"); return alice != 0 })
	a.stand(3.5, 25.5)
	b.stand(4.5, 26.5)
	a.fresh()
	where := func(b *bot, id uint64) mgl32.Vec3 { return see(b, func() mgl32.Vec3 { return b.spot(id) }) }
	only := func(b *bot, kind string) (id uint64) {
		b.until(func() bool {
			if l := b.shown(kind); len(l) > 0 {
				id = l[0]
			}
			return id != 0
		})
		return id
	}

	// A boat.
	boat := a.get("spruce_boat", 1)
	a.hold(boat)
	a.click(at(3, -1, 22), 1, boat, mgl32.Vec3{0.5, 1, 0.5})
	ship := only(a, "boat")
	check("a boat appears", ship != 0 && a.actors[ship].EntityMetadata[protocol.EntityDataKeyVariant] == int32(1) && a.until(func() bool { return a.many("spruce_boat") == 0 }))
	a.on(ship, protocol.UseItemOnEntityActionInteract, 0)
	check("getting on", a.until(func() bool { return a.seats[1] == int64(ship) }), a.seats)
	check("others see it", b.until(func() bool { return b.seats[int64(alice)] == int64(ship) }), b.seats)
	b.on(ship, protocol.UseItemOnEntityActionInteract, 0)
	check("a second one gets on", b.until(func() bool { return b.seats[1] == int64(ship) }))
	start := where(b, ship)
	row := func(to mgl32.Vec3) {
		a.mu.Lock()
		a.pos = to
		a.mu.Unlock()
		a.input([]int32{packet.InputFlagClientPredictedVehicle}, func(pk *packet.PlayerAuthInput) {
			pk.VehicleRotation, pk.ClientPredictedVehicle = protocol.Option(mgl32.Vec2{0, 90}), protocol.Option(int64(ship))
		})
	}
	y := float32(floor) + 0.35 + 0.87
	for k := range 20 {
		row(mgl32.Vec3{3.5, y, 22.5 - float32(k)*0.3})
		time.Sleep(20 * time.Millisecond)
	}
	check("rowing", b.until(func() bool { return b.spot(ship)[2] < start[2]-5 }), start, where(b, ship))
	row(mgl32.Vec3{30.5, y, 22.5})
	check("no jumps", !b.within(300, func() bool { return b.spot(ship)[0] > 10 }))
	a.input([]int32{packet.InputFlagStartSneaking, packet.InputFlagSneaking})
	check("getting off", a.until(func() bool { return a.seats[1] == 0 }) && b.until(func() bool { return b.seats[int64(alice)] == 0 }))
	b.send(&packet.Interact{ActionType: packet.InteractActionLeaveVehicle, TargetEntityRuntimeID: ship})
	check("the other too", b.until(func() bool { return b.seats[1] == 0 }))
	time.Sleep(1500 * time.Millisecond) // It still glides.
	a.input(nil)
	p := where(a, ship)
	a.walk(mgl32.Vec3{p[0] + 1, floor + eyes, p[2]})
	a.fresh()
	for range 8 {
		a.on(ship, protocol.UseItemOnEntityActionAttack, 0)
		time.Sleep(60 * time.Millisecond)
	}
	check("breaking it", a.until(func() bool { return a.actors[ship] == nil }))
	time.Sleep(700 * time.Millisecond)
	a.walk(mgl32.Vec3{p[0], floor + eyes, p[2]})
	check("the boat comes back", a.until(func() bool { return a.many("spruce_boat") == 1 }), len(a.things))

	// Rails.
	a.fresh()
	a.command("/tp Alice 20.5 -60 25.5")
	a.stand(20.5, 25.5)
	b.stand(20.5, 26.5)
	for x := range int32(5) {
		a.facing("rail", at(18+x, 0, 23), 180, 0)
	}
	a.facing("rail", at(18, 0, 22), 180, 0)
	check("rails join", a.turns(at(20, 0, 23), "rail_direction", 1), a.shows(at(20, 0, 23)))
	check("a curve", a.turns(at(18, 0, 23), "rail_direction", 9), a.shows(at(18, 0, 23)))
	a.set("stone", at(23, 0, 23))
	a.facing("rail", at(23, 1, 23), 180, 0)
	check("a slope", a.turns(at(22, 0, 23), "rail_direction", 2), a.shows(at(22, 0, 23)))
	a.set("air", at(23, 1, 23))
	a.set("air", at(23, 0, 23))
	a.facing("golden_rail", at(23, 0, 23), 180, 0)
	a.set("air", at(19, 0, 23))
	a.facing("detector_rail", at(19, 0, 23), 180, 0)
	a.set("redstone_lamp", at(19, 0, 24))
	a.set("stone", at(24, 0, 23))
	check("a powered rail joins", a.turns(at(23, 0, 23), "rail_direction", 1) && a.turns(at(22, 0, 23), "rail_direction", 1), a.shows(at(23, 0, 23)), a.shows(at(22, 0, 23)))

	// A minecart.
	cart := a.get("minecart", 1)
	a.hold(cart)
	a.click(at(23, 0, 23), 1, cart, mgl32.Vec3{0.5, 0.1, 0.5})
	wagon := only(a, "minecart")
	check("a minecart appears", wagon != 0)
	a.on(wagon, protocol.UseItemOnEntityActionInteract, 0)
	check("getting on it", a.until(func() bool { return a.seats[1] == int64(wagon) }))
	time.Sleep(200 * time.Millisecond)
	from := where(b, wagon)
	a.set("redstone_block", at(23, -1, 23))
	check("the rail has power", a.turns(at(23, 0, 23), "rail_data_bit", 1), a.shows(at(23, 0, 23)))
	check("it pushes the cart", b.until(func() bool { return b.spot(wagon)[0] < from[0]-2 }), from, where(b, wagon))
	check("over a detector", a.named(at(19, 0, 24), "lit_redstone_lamp"), a.shows(at(19, 0, 24)))
	check("around the curve", b.until(func() bool { p := b.spot(wagon); return math.Abs(float64(p[0]-18.5)) < 0.1 && p[2] < 22.8 }), where(b, wagon))
	check("off the rails", b.until(func() bool { return b.spot(wagon)[2] < 21.9 }), where(b, wagon))
	check("the detector rests", a.named(at(19, 0, 24), "redstone_lamp"), a.shows(at(19, 0, 24)))
	time.Sleep(500 * time.Millisecond)
	a.input([]int32{packet.InputFlagStartSneaking, packet.InputFlagSneaking})
	check("getting off it", a.until(func() bool { return a.seats[1] == 0 }))
	a.command("/save")
}

// spot is where an entity is, for a locked bot.
func (b *bot) spot(id uint64) mgl32.Vec3 {
	if e := b.actors[id]; e != nil {
		return e.Position
	}
	return mgl32.Vec3{}
}

// within is until with another limit, in milliseconds.
func (b *bot) within(limit int, f func() bool) bool {
	for range limit / 10 {
		if see(b, f) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// rode checks that rides survive a restart.
func rode(addr string) {
	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	check("the minecart is still there", a.until(func() bool { return len(a.shown("minecart")) == 1 }))
}
