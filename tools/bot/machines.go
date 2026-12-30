package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func at(x, y, z int32) protocol.BlockPos { return protocol.BlockPos{x, floor + y, z} }

// set puts a block with a command.
func (b *bot) set(item string, pos protocol.BlockPos) {
	out := b.command(fmt.Sprintf("/setblock %d %d %d %s", pos[0], pos[1], pos[2], item))
	if !strings.HasPrefix(out, "true") {
		check("setting "+item, false, out)
	}
}

// facing places a block on the ground while looking in a direction.
func (b *bot) facing(item string, pos protocol.BlockPos, yaw, pitch float32) {
	b.yaw, b.pitch = yaw, pitch
	b.input(nil)
	b.place(item, pos)
}

// state is a property of a block.
func (b *bot) state(pos protocol.BlockPos, property string) any {
	_, props, _ := world.DefaultBlockRegistry.RuntimeIDToState(b.block(pos))
	return props[property]
}
func (b *bot) turns(pos protocol.BlockPos, property string, value any) bool {
	return b.until(func() bool { return fmt.Sprint(b.state(pos, property)) == fmt.Sprint(value) })
}
func (b *bot) named(pos protocol.BlockPos, want string) bool {
	return b.until(func() bool { return name(b.block(pos)) == want })
}
func (b *bot) shows(pos protocol.BlockPos) string {
	return see(b, func() string {
		n, p, _ := world.DefaultBlockRegistry.RuntimeIDToState(b.block(pos))
		return fmt.Sprint(n, p)
	})
}
func (b *bot) touch(pos protocol.BlockPos) { b.click(pos, 1, 8, mgl32.Vec3{0.5, 1, 0.5}) }
func (b *bot) stand(x, z float32)          { b.walk(mgl32.Vec3{x, floor + eyes, z}) }

// opens clicks on a block and waits for its window.
func (b *bot) opens(pos protocol.BlockPos, slots int) bool {
	b.mu.Lock()
	b.window, b.content = nil, nil
	b.mu.Unlock()
	b.touch(pos)
	return b.until(func() bool { return b.window != nil && len(b.content) == slots })
}
func (b *bot) closes() {
	if w := see(b, func() *packet.ContainerOpen { return b.window }); w != nil {
		b.send(&packet.ContainerClose{WindowID: w.WindowID, ContainerType: w.ContainerType})
		b.until(func() bool { return b.window == nil })
	}
}

// inside counts an item in the open window.
func (b *bot) inside(item string) (n int) {
	for _, i := range b.content {
		if itemName(i) == "minecraft:"+item || itemName(i) == item {
			n += int(i.Stack.Count)
		}
	}
	return n
}
func (b *bot) empty() {
	b.command("/clear")
	b.mu.Lock()
	clear(b.slots) // What the client used up itself is not told.
	b.mu.Unlock()
}

// machines tests redstone and everything that works with it.
func machines(addr string) {
	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	a.command("/gamerule doDaylightCycle false")
	a.command("/time set noon")

	// A lever, a wire and a lamp at the end.
	a.stand(4.5, 2.5)
	lever, lamp := at(0, 0, 0), at(6, 0, 0)
	a.set("lever", lever)
	for x := range int32(5) {
		a.set("redstone", at(x+1, 0, 0))
	}
	a.set("redstone_lamp", lamp)
	a.touch(lever)
	check("a wire carries a signal", a.turns(at(1, 0, 0), "redstone_signal", 15) && a.turns(at(5, 0, 0), "redstone_signal", 11), a.shows(at(1, 0, 0)), a.shows(at(5, 0, 0)))
	check("a lamp lights up", a.named(lamp, "lit_redstone_lamp"), a.shows(lamp))
	a.touch(lever)
	check("and goes out", a.named(lamp, "redstone_lamp") && a.turns(at(5, 0, 0), "redstone_signal", 0), a.shows(lamp))
	a.set("redstone_torch", at(3, 0, 1))
	check("a torch gives a signal", a.named(lamp, "lit_redstone_lamp"), a.shows(lamp))
	a.set("air", at(3, 0, 1))
	check("until it is gone", a.named(lamp, "redstone_lamp"), a.shows(lamp))

	// A torch goes out when its block gets a signal.
	a.set("stone", at(1, 0, 3))
	a.stand(3.5, 5.5)
	a.get("redstone_torch", 1)
	torch := a.find("redstone_torch")
	a.hold(torch)
	a.click(at(1, 0, 3), 5, torch, mgl32.Vec3{1, 0.5, 0.5})
	check("a torch on a wall", a.named(at(2, 0, 3), "redstone_torch"), a.shows(at(2, 0, 3)))
	a.set("lever", at(1, 1, 3))
	a.touch(at(1, 1, 3))
	check("goes out with a signal", a.named(at(2, 0, 3), "unlit_redstone_torch"), a.shows(at(2, 0, 3)))
	a.touch(at(1, 1, 3))
	check("and on without", a.named(at(2, 0, 3), "redstone_torch"), a.shows(at(2, 0, 3)))
	a.empty()

	// Repeaters and comparators.
	a.stand(3.5, 7.5)
	a.set("lever", at(0, 0, 9))
	a.facing("repeater", at(1, 0, 9), -90, 0)
	a.set("redstone_lamp", at(2, 0, 9))
	check("a repeater can be set", func() bool { a.touch(at(1, 0, 9)); return a.turns(at(1, 0, 9), "repeater_delay", 1) }(), a.shows(at(1, 0, 9)))
	a.touch(at(0, 0, 9))
	check("a repeater passes a signal", a.named(at(1, 0, 9), "powered_repeater") && a.named(at(2, 0, 9), "lit_redstone_lamp"), a.shows(at(1, 0, 9)), a.shows(at(2, 0, 9)))
	a.touch(at(0, 0, 9))
	check("and stops", a.named(at(1, 0, 9), "unpowered_repeater") && a.named(at(2, 0, 9), "redstone_lamp"), a.shows(at(1, 0, 9)))
	a.empty()
	a.set("barrel", at(0, 0, 11))
	a.stand(3.5, 13.5)
	a.facing("comparator", at(1, 0, 11), -90, 0)
	a.set("redstone", at(2, 0, 11))
	a.get("stone", 64)
	stone := a.find("stone")
	check("a barrel opens", a.opens(at(0, 0, 11), 27))
	check("and takes items", a.items(move(64, slot(hotbar, byte(stone)), slot(protocol.ContainerBarrel, 0))))
	check("a comparator reads a container", a.turns(at(2, 0, 11), "redstone_signal", 1), a.shows(at(1, 0, 11)), a.shows(at(2, 0, 11)))
	check("items come out again", a.items(move(64, slot(protocol.ContainerBarrel, 0), slot(hotbar, byte(stone)))))
	check("and an empty one gives nothing", a.turns(at(2, 0, 11), "redstone_signal", 0), a.shows(at(2, 0, 11)))
	a.closes()
	a.empty()

	// Buttons, plates and iron doors.
	a.stand(12.5, 2.5)
	a.set("stone_button", at(10, 0, 0))
	a.set("redstone_lamp", at(11, 0, 0))
	a.touch(at(10, 0, 0))
	check("a button", a.named(at(11, 0, 0), "lit_redstone_lamp"), a.shows(at(10, 0, 0)))
	check("comes back out", a.named(at(11, 0, 0), "redstone_lamp"), a.shows(at(10, 0, 0)))
	door := at(14, 0, 0)
	a.facing("iron_door", door, 180, 0)
	a.set("stone_pressure_plate", at(15, 0, 0))
	a.touch(door)
	time.Sleep(150 * time.Millisecond)
	check("an iron door does not open by hand", fmt.Sprint(a.state(door, "open_bit")) == "0", a.shows(door))
	a.stand(15.5, 0.5)
	check("a plate opens it", a.turns(door, "open_bit", 1) && a.turns(at(14, 1, 0), "open_bit", 1), a.shows(door), a.shows(at(14, 1, 0)))
	a.stand(15.5, 3.5)
	check("it closes behind", a.turns(door, "open_bit", 0), a.shows(door), a.shows(at(15, 0, 0)))
	a.empty()

	// Pistons.
	a.stand(23.5, 5.5)
	base := at(20, 0, 3)
	a.facing("sticky_piston", base, 90, 0)
	check("a piston looks at who places it", a.named(at(20, 0, 3), "sticky_piston"), a.shows(base))
	a.set("stone", at(21, 0, 3))
	a.set("glass", at(22, 0, 3))
	a.set("lever", at(20, 1, 3))
	a.touch(at(20, 1, 3))
	check("a piston pushes a row", a.named(at(21, 0, 3), "sticky_piston_arm_collision") && a.named(at(22, 0, 3), "stone") && a.named(at(23, 0, 3), "glass"), a.shows(at(21, 0, 3)), a.shows(at(22, 0, 3)), a.shows(at(23, 0, 3)))
	check("its arm shows", a.until(func() bool { return fmt.Sprint(a.details[base]["State"]) == "2" }), a.details[base])
	a.touch(at(20, 1, 3))
	check("a sticky one pulls", a.named(at(21, 0, 3), "stone") && a.named(at(22, 0, 3), "air") && a.named(at(23, 0, 3), "glass"), a.shows(at(21, 0, 3)), a.shows(at(22, 0, 3)))
	a.set("obsidian", at(22, 0, 3))
	a.touch(at(20, 1, 3))
	time.Sleep(300 * time.Millisecond)
	check("obsidian does not move", name(a.block(at(21, 0, 3))) == "stone", a.shows(at(21, 0, 3)))
	a.set("air", at(22, 0, 3))
	a.touch(at(20, 1, 3))
	time.Sleep(150 * time.Millisecond)
	a.touch(at(20, 1, 3))
	check("it does once the way is free", a.named(at(21, 0, 3), "sticky_piston_arm_collision"), a.shows(at(21, 0, 3)))
	a.set("air", base)
	check("no arm without a piston", a.named(at(21, 0, 3), "air"), a.shows(at(21, 0, 3)))
	a.empty()

	// Observers.
	a.facing("observer", at(26, 0, 3), 90, 0)
	a.set("redstone_lamp", at(27, 0, 3))
	a.set("stone", at(25, 0, 3))
	lit := a.named(at(27, 0, 3), "lit_redstone_lamp")
	check("an observer gives a short signal", lit && a.named(at(27, 0, 3), "redstone_lamp"), a.shows(at(26, 0, 3)), lit)
	a.empty()

	// Hoppers and droppers.
	a.stand(33.5, 5.5)
	a.set("chest", at(30, 0, 3))
	a.set("hopper", at(30, 1, 3))
	a.command("/clear")
	a.get("cobblestone", 5)
	cobble := a.find("cobblestone")
	check("a hopper opens", a.opens(at(30, 1, 3), 5))
	check("and takes items", a.items(move(5, slot(hotbar, byte(cobble)), slot(protocol.ContainerLevelEntity, 2))))
	time.Sleep(100 * time.Millisecond)
	check("it hands them on", a.until(func() bool { return a.inside("cobblestone") == 0 }))
	a.closes()
	check("into the chest", a.opens(at(30, 0, 3), 27) && a.until(func() bool { return a.inside("cobblestone") == 5 }), a.inside("cobblestone"))
	a.closes()
	a.empty()
	a.set("lever", at(35, 0, 3))
	a.facing("dropper", at(34, 0, 3), 0, 0)
	a.get("diamond", 3)
	check("a dropper opens", a.opens(at(34, 0, 3), 9))
	check("and takes items", a.items(move(3, slot(hotbar, byte(a.find("diamond"))), slot(protocol.ContainerLevelEntity, 4))))
	a.touch(at(35, 0, 3))
	check("a dropper drops one", a.until(func() bool { return a.inside("diamond") == 2 }) && a.until(func() bool {
		for _, t := range a.things {
			if itemName(t.Item) == "diamond" {
				return true
			}
		}
		return false
	}), a.inside("diamond"), len(a.things))
	a.closes()
	a.stand(34.5, 1.5)
	a.has("diamond", 1)
	a.empty()
	a.stand(33.5, 5.5)
	a.facing("dispenser", at(36, 0, 3), 180, 0)
	a.get("water_bucket", 1)
	check("a dispenser opens", a.opens(at(36, 0, 3), 9))
	check("and takes a bucket", a.items(move(1, slot(hotbar, byte(a.find("water_bucket"))), slot(protocol.ContainerLevelEntity, 0))))
	a.touch(at(35, 0, 3))
	a.touch(at(35, 0, 3))
	check("a dispenser pours water", a.until(func() bool { return strings.Contains(name(a.block(at(36, 0, 4))), "water") }), a.shows(at(36, 0, 3)), a.shows(at(36, 0, 4)))
	check("the bucket stays", a.until(func() bool { return a.inside("bucket") == 1 }), a.content)
	a.closes()
	a.touch(at(35, 0, 3))
	time.Sleep(150 * time.Millisecond)
	a.touch(at(35, 0, 3))
	check("and takes it back", a.named(at(36, 0, 4), "air"), a.shows(at(36, 0, 4)))
	a.empty()

	// Note blocks and daylight detectors.
	a.stand(43.5, 5.5)
	a.set("noteblock", at(40, 0, 3))
	a.touch(at(40, 0, 3))
	check("a note block", a.until(func() bool { return a.sounds["note"] > 0 }), a.sounds)
	a.set("daylight_detector", at(42, 0, 3))
	a.set("redstone", at(43, 0, 3))
	check("a daylight detector", a.turns(at(43, 0, 3), "redstone_signal", 15), a.shows(at(42, 0, 3)), a.shows(at(43, 0, 3)))
	a.command("/time set midnight")
	check("sees the night", a.turns(at(43, 0, 3), "redstone_signal", 0), a.shows(at(42, 0, 3)))
	a.touch(at(42, 0, 3))
	check("and can be turned over", a.turns(at(43, 0, 3), "redstone_signal", 15), a.shows(at(42, 0, 3)))
	a.command("/time set noon")

	// TNT.
	a.stand(53.5, 5.5)
	a.command("/gamerule tntExplodes false")
	a.set("tnt", at(50, 0, 3))
	a.set("redstone_block", at(51, 0, 3))
	check("a signal sets off TNT", a.named(at(50, 0, 3), "air"), a.shows(at(50, 0, 3)))

	// A clock that nobody stops, and a big net.
	a.stand(63.5, 10.5)
	a.command(fmt.Sprintf("/fill 60 %d 0 75 %d 15 redstone", floor, floor))
	a.set("redstone_block", at(60, 0, 16))
	check("a field of wires", a.turns(at(60, 0, 15), "redstone_signal", 15) && a.turns(at(67, 0, 8), "redstone_signal", 1) && a.turns(at(75, 0, 0), "redstone_signal", 0), a.shows(at(67, 0, 8)))
	a.set("air", at(60, 0, 16))
	check("loses its signal", a.turns(at(60, 0, 15), "redstone_signal", 0) && a.turns(at(63, 0, 13), "redstone_signal", 0), a.shows(at(63, 0, 13)))
	check("no errors", see(a, func() error { return a.err }) == nil, a.err)
}

// comforts tests furniture: signs, beds, double chests, enchanting and brewing, and effects.
func comforts(addr string) {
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
	a.stand(3.5, 25.5)
	b.stand(4.5, 26.5)
	a.empty()

	// Signs.
	sign := at(1, 0, 23)
	a.facing("oak_sign", sign, 180, 0)
	check("a sign asks for a text", a.until(func() bool { return a.signs == 1 }), a.signs)
	a.send(&packet.BlockActorData{Position: sign, NBTData: map[string]any{"id": "Sign", "IsWaxed": byte(0), "FrontText": map[string]any{"Text": "Hello\nthere", "TextOwner": ""}, "BackText": map[string]any{"Text": "", "TextOwner": ""}}})
	text := func(b *bot) string {
		front, _ := b.details[sign]["FrontText"].(map[string]any)
		return fmt.Sprint(front["Text"])
	}
	check("others see the text", b.until(func() bool { return text(b) == "Hello\nthere" }), b.details[sign])

	// Double chests.
	a.facing("chest", at(5, 0, 23), 180, 0)
	a.facing("chest", at(6, 0, 23), 180, 0)
	check("chests join", a.until(func() bool {
		return a.details[at(5, 0, 23)]["pairx"] == int32(6) && a.details[at(6, 0, 23)]["pairx"] == int32(5)
	}), a.details[at(5, 0, 23)], a.details[at(6, 0, 23)])
	a.get("emerald", 2)
	check("a double chest opens", a.opens(at(6, 0, 23), 54), len(a.content))
	check("both halves take items", a.items(move(1, slot(hotbar, byte(a.find("emerald"))), slot(protocol.ContainerLevelEntity, 1))) && a.items(move(1, slot(hotbar, byte(a.find("emerald"))), slot(protocol.ContainerLevelEntity, 50))))
	check("from the other side too", b.opens(at(5, 0, 23), 54) && b.until(func() bool { return b.inside("emerald") == 2 && b.content[50].Stack.Count == 1 }), b.content)
	a.closes()
	b.closes()
	a.set("air", at(5, 0, 23))
	check("one half stays", a.opens(at(6, 0, 23), 27) && a.inside("emerald") <= 1, len(a.content))
	a.closes()

	// Ender chests.
	a.empty()
	a.set("ender_chest", at(8, 0, 23))
	a.get("gold_ingot", 7)
	check("an ender chest opens", a.opens(at(8, 0, 23), 27))
	check("and takes items", a.items(move(7, slot(hotbar, byte(a.find("gold_ingot"))), slot(protocol.ContainerLevelEntity, 3))))
	a.closes()
	b.stand(6.5, 25.5)
	check("that others do not see", b.opens(at(8, 0, 23), 27) && b.inside("gold_ingot") == 0)
	b.closes()
	check("but the owner does", a.opens(at(8, 0, 23), 27) && a.inside("gold_ingot") == 7)
	a.closes()

	// Enchanting.
	a.stand(13.5, 26.5)
	table := at(12, 0, 23)
	a.set("enchanting_table", table)
	for x := range int32(5) {
		for y := range int32(2) {
			a.set("bookshelf", at(10+x, y, 21))
		}
	}
	a.get("diamond_sword", 1)
	a.get("lapis_lazuli", 9)
	a.command("/xp 40L")
	a.mu.Lock()
	a.window = nil
	a.mu.Unlock()
	a.touch(table)
	check("an enchanting table opens", a.until(func() bool { return a.window != nil && a.window.ContainerType == 3 }))
	check("it takes a sword", a.items(move(1, slot(hotbar, byte(a.find("diamond_sword"))), slot(protocol.ContainerEnchantingInput, 14))))
	check("and lapis lazuli", a.items(move(9, slot(hotbar, byte(a.find("lapis_lazuli"))), slot(protocol.ContainerEnchantingMaterial, 15))))
	check("it makes three offers", a.until(func() bool { return len(a.charms) == 3 && a.charms[2].Cost >= 15 }), a.charms)
	check("and enchants", a.items(&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: 2, NumberOfCrafts: 1}, take(slot(protocol.ContainerEnchantingInput, 14), 1), take(slot(protocol.ContainerEnchantingMaterial, 15), 3), move(1, slot(protocol.ContainerCreatedOutput, 50), slot(hotbar, 4))))
	check("for three levels", a.until(func() bool { return a.stats["player.level"] == 37 }), a.stats)
	a.closes()
	a.stand(9.5, 25.5)
	a.opens(at(8, 0, 23), 27)
	a.items(move(1, slot(hotbar, 4), slot(protocol.ContainerLevelEntity, 9)))
	a.closes()
	check("the sword is enchanted", a.opens(at(8, 0, 23), 27) && a.content[9].Stack.NBTData["ench"] != nil, a.content[9])
	a.closes()
	a.empty()

	// Brewing.
	a.stand(20.5, 26.5)
	stand := at(18, 0, 23)
	a.set("brewing_stand", stand)
	a.get("blaze_powder", 1)
	a.get("nether_wart", 1)
	a.get("potion", 1)
	check("a brewing stand opens", a.opens(stand, 5))
	check("it takes fuel, a bottle and a reagent", a.items(move(1, slot(hotbar, byte(a.find("blaze_powder"))), slot(protocol.ContainerBrewingStandFuel, 4))) &&
		a.items(move(1, slot(hotbar, byte(a.find("potion"))), slot(protocol.ContainerBrewingStandResult, 1))) &&
		a.items(move(1, slot(hotbar, byte(a.find("nether_wart"))), slot(protocol.ContainerBrewingStandInput, 0))))
	check("it brews", a.until(func() bool { return a.data[0] > 0 }), a.data)
	check("the bottle shows", a.turns(stand, "brewing_stand_slot_a_bit", true), a.shows(stand))
	brewed := false
	for range 9 {
		brewed = brewed || a.until(func() bool { return len(a.content) == 5 && a.content[1].Stack.MetadataValue == 4 })
	}
	check("an awkward potion", brewed, a.content)
	a.closes()

	// Potions, effects and cake.
	a.command("/clear")
	a.command("/give Alice potion:8 1")
	a.has("potion", 1)
	potion := a.find("potion")
	a.hold(potion)
	a.use(potion)
	time.Sleep(1700 * time.Millisecond)
	a.use(potion)
	check("a potion works", a.until(func() bool { _, ok := a.under[16]; return ok || a.under[14] >= 0 && len(a.under) > 0 }), a.under)
	a.command("/effect Alice speed 60 2")
	check("/effect", a.until(func() bool { return a.under[1] == 2 && a.stats["movement"] > 0.13 }), a.under, a.stats["movement"])
	a.command("/effect Alice clear")
	check("effects end", a.until(func() bool { return len(a.under) == 0 && a.stats["movement"] < 0.11 }), a.under, a.stats["movement"])
	a.set("cake", at(22, 0, 23))
	a.command("/effect Alice hunger 6 200")
	check("hunger", a.until(func() bool { return a.stats["player.hunger"] < 19 }), a.stats)
	a.command("/effect Alice clear")
	a.touch(at(22, 0, 23))
	check("a cake", a.turns(at(22, 0, 23), "bite_counter", 1), a.shows(at(22, 0, 23)))

	// Beds.
	a.stand(30.5, 26.5)
	b.stand(31.5, 26.5)
	a.facing("bed", at(30, 0, 24), 180, 0)
	b.command("/spawn")
	b.stand(31.5, 26.5)
	b.facing("bed", at(33, 0, 24), 180, 0)
	a.touch(at(30, 0, 24))
	check("nobody sleeps by day", a.until(func() bool { return a.heard("only sleep at night") }))
	a.command("/time set midnight")
	a.touch(at(30, 0, 24))
	check("a bed", a.until(func() bool { return a.bed == 2 }) && a.turns(at(30, 0, 24), "occupied_bit", 1), a.bed, a.shows(at(30, 0, 24)))
	time.Sleep(200 * time.Millisecond)
	a.send(&packet.PlayerAction{EntityRuntimeID: 1, ActionType: protocol.PlayerActionStopSleeping})
	check("getting up", a.until(func() bool { return a.bed == 0 }) && a.turns(at(30, 0, 24), "occupied_bit", 0), a.bed)
	a.touch(at(30, 0, 24))
	a.command("/setblock 33 -60 24 red_bed")
	b.command("/list")
	b.send(&packet.PlayerAction{EntityRuntimeID: 1, ActionType: protocol.PlayerActionStopSleeping})
	a.command("/gamemode spectator Bob")
	check("the night passes when all sleep", func() bool {
		for range 3 {
			if a.until(func() bool { return a.time%24000 < 1000 }) {
				return true
			}
		}
		return false
	}(), a.time)
	check("and they wake up", a.until(func() bool { return a.bed == 0 }), a.bed)
	a.command("/kill Alice")
	a.until(func() bool { return a.stats["health"] <= 0 })
	time.Sleep(300 * time.Millisecond)
	a.send(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: 1})
	check("coming back beside the bed", a.until(func() bool {
		return a.pos.Sub(mgl32.Vec3{30.5, floor + eyes, 24.5}).Len() < 4 && a.stats["health"] == 20
	}), a.pos)
	check("no errors", see(a, func() error { return a.err }) == nil && see(b, func() error { return b.err }) == nil, a.err, b.err)
}

// machined and comforted check what a restarted server still knows.
func machined(addr string) {
	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	a.stand(33.5, 5.5)
	check("the chest under the hopper", a.opens(at(30, 0, 3), 27) && a.inside("cobblestone") == 5, a.inside("cobblestone"))
	a.closes()
	a.get("cobblestone", 3)
	check("the hopper opens", a.opens(at(30, 1, 3), 5))
	a.items(move(3, slot(hotbar, byte(a.find("cobblestone"))), slot(protocol.ContainerLevelEntity, 0)))
	a.closes()
	check("and goes on", a.opens(at(30, 0, 3), 27) && a.until(func() bool { return a.inside("cobblestone") == 8 }), a.inside("cobblestone"))
	a.closes()
	a.stand(4.5, 2.5)
	a.touch(at(0, 0, 0))
	check("the lamp", a.named(at(6, 0, 0), "lit_redstone_lamp"), a.shows(at(6, 0, 0)))
}

func comforted(addr string) {
	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	a.stand(3.5, 25.5)
	a.until(func() bool { return len(a.chunks) > 40 })
	check("the sign", a.until(func() bool {
		front, _ := a.details[at(1, 0, 23)]["FrontText"].(map[string]any)
		return front["Text"] == "Hello\nthere"
	}), a.details[at(1, 0, 23)])
	check("the ender chest", a.opens(at(8, 0, 23), 27) && a.inside("gold_ingot") == 7)
	a.closes()
}

// mash lets players put random machines next to each other, use them and break them, all at once.
func mash(addr string, n, seconds int) {
	kinds := strings.Fields("lever redstone redstone redstone redstone_torch repeater comparator piston sticky_piston observer hopper dropper dispenser chest barrel furnace brewing_stand redstone_lamp redstone_block stone_button stone_pressure_plate noteblock daylight_detector iron_door iron_trapdoor stone slime tnt cake oak_sign red_bed ender_chest enchanting_table sand water_bucket anvil grindstone stonecutter_block smithing_table composter rail rail golden_rail detector_rail activator_rail")
	things := strings.Fields("rail rail golden_rail minecart minecart oak_boat iron_sword diamond_chestplate netherite_ingot name_tag emerald stone arrow snowball egg tnt water_bucket lava_bucket bucket bone_meal flint_and_steel diamond coal potion cow_spawn_egg sand")
	stations := []protocol.StackRequestSlotInfo{
		slot(protocol.ContainerAnvilInput, 1), slot(protocol.ContainerAnvilMaterial, 2), slot(protocol.ContainerGrindstoneInput, 16), slot(protocol.ContainerGrindstoneAdditional, 17), slot(protocol.ContainerStonecutterInput, 3),
		slot(protocol.ContainerSmithingTableInput, 51), slot(protocol.ContainerSmithingTableMaterial, 52), slot(protocol.ContainerSmithingTableTemplate, 53), slot(protocol.ContainerTradeTwoIngredientOne, 4), slot(protocol.ContainerTradeTwoIngredientTwo, 5),
	}
	var wait sync.WaitGroup
	lost, bots := make([]error, n), make([]*bot, n)
	for i := range n {
		wait.Go(func() {
			b, err := join(addr, fmt.Sprint("Fuzz", i))
			if err != nil {
				lost[i] = err
				return
			}
			spot := func() protocol.BlockPos { return at(rand.Int32N(9), rand.Int32N(3), rand.Int32N(9)) }
			b.command("/gamemode creative")
			for end := time.Now().Add(time.Duration(seconds) * time.Second); time.Now().Before(end); time.Sleep(3 * time.Millisecond) {
				b.yaw, b.pitch = rand.Float32()*360, rand.Float32()*180-90
				b.walk(mgl32.Vec3{rand.Float32() * 9, floor + eyes + rand.Float32()*3, rand.Float32() * 9})
				p, held := spot(), rand.Int32N(9)
				switch rand.IntN(11) {
				case 8:
					// Work at whatever station is open.
					request := func(actions ...protocol.StackRequestAction) {
						b.send(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -5, Actions: actions, FilterStrings: []string{fmt.Sprint("Name ", rand.IntN(99))}}}})
					}
					request(move(byte(1+rand.IntN(3)), slot(hotbar, byte(held)), stations[rand.IntN(len(stations))]))
					made := move(1, created, slot(hotbar, byte(rand.IntN(9))))
					switch rand.IntN(4) {
					case 0:
						request(&protocol.CraftRecipeOptionalStackRequestAction{FilterStringIndex: rand.Int32N(3) - 1}, made)
					case 1:
						request(&protocol.CraftGrindstoneRecipeStackRequestAction{NumberOfCrafts: 1}, made)
					default:
						request(&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: uint32(rand.IntN(2 + rand.IntN(3000))), NumberOfCrafts: byte(rand.IntN(3))}, made)
					}
				case 9:
					// Get onto something, hit it, trade with it or name it.
					var ids []uint64
					see(b, func() bool {
						for id := range b.actors {
							ids = append(ids, id)
						}
						return true
					})
					if len(ids) > 0 {
						b.on(ids[rand.IntN(len(ids))], int32(min(rand.IntN(6), 1)^1), held)
					} else {
						b.send(&packet.CommandRequest{CommandLine: "/summon villager_v2", CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}, Version: "latest"})
					}
				case 10:
					b.input([]int32{packet.InputFlagClientPredictedVehicle, []int32{packet.InputFlagUp, packet.InputFlagStartSneaking}[min(rand.IntN(5), 4)/4]}, func(pk *packet.PlayerAuthInput) {
						pk.VehicleRotation, pk.ClientPredictedVehicle = protocol.Option(mgl32.Vec2{0, b.yaw}), protocol.Option(int64(1))
						pk.MoveVector = mgl32.Vec2{rand.Float32()*2 - 1, rand.Float32()*2 - 1}
					})
				case 0, 1:
					b.send(&packet.CommandRequest{CommandLine: fmt.Sprintf("/setblock %d %d %d %s", p[0], p[1], p[2], kinds[rand.IntN(len(kinds))]), CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}, Version: "latest"})
				case 2:
					all := append(slices.Clone(kinds), things...)
					b.send(&packet.CommandRequest{CommandLine: fmt.Sprintf("/give Fuzz%d %s %d", i, all[rand.IntN(len(all))], 1+rand.IntN(9)), CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}, Version: "latest"})
				case 3:
					b.act(protocol.PlayerActionStartBreak, p)
				case 4:
					w := see(b, func() *packet.ContainerOpen { return b.window })
					if w != nil {
						b.send(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -5, Actions: []protocol.StackRequestAction{move(1, slot(hotbar, byte(held)), slot(protocol.ContainerLevelEntity, byte(held)))}}}})
					}
					if w != nil && rand.IntN(4) == 0 {
						b.send(&packet.ContainerClose{WindowID: w.WindowID, ContainerType: w.ContainerType})
					}
				default:
					b.click(p, rand.Int32N(6), held, mgl32.Vec3{0.5, rand.Float32(), 0.5})
				}
			}
			lost[i] = see(b, func() error { return b.err })
			bots[i] = b
		})
	}
	wait.Wait()
	bad := slices.DeleteFunc(lost, func(e error) bool { return e == nil })
	check(fmt.Sprint(n, " players mash machines"), len(bad) == 0, bad)
	late, err := join(addr, "Late")
	if err != nil || len(bad) > 0 {
		check("somebody else can join", err == nil, err)
		return
	}
	late.until(func() bool { return late.chunks[protocol.ChunkPos{}] != nil })
	var wrong []string
	placed := 0
	for k := range int32(9 * 9 * 3) {
		p := at(k%9, k/81, k/9%9)
		if late.shows(p) != "minecraft:airmap[]" {
			placed++
		}
		for _, b := range bots {
			// Some machines never rest.
			same := false
			for range 100 {
				if same = b.shows(p) == late.shows(p); same {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if !same {
				wrong = append(wrong, fmt.Sprint(b.name, p, b.shows(p), " instead of ", late.shows(p)))
			}
		}
	}
	check(fmt.Sprint("everybody sees the same ", placed, " blocks"), placed > 20 && len(wrong) == 0, len(wrong), " ", wrong[:min(len(wrong), 4)])
}
