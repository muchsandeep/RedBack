package main

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// shown lists the entities of a kind, without the `minecraft:`.
func (b *bot) shown(kind string) (ids []uint64) {
	for id, a := range b.actors {
		if a.EntityType == "minecraft:"+kind {
			ids = append(ids, id)
		}
	}
	return ids
}

// summon puts a creature somewhere and returns its runtime ID.
func (b *bot) summon(kind string, pos mgl32.Vec3) uint64 {
	old := map[uint64]bool{}
	for _, id := range see(b, func() []uint64 { return b.shown(kind) }) {
		old[id] = true
	}
	out := b.command(fmt.Sprintf("/summon %s %.1f %.1f %.1f", kind, pos[0], pos[1], pos[2]))
	var found uint64
	ok := b.until(func() bool {
		for _, id := range b.shown(kind) {
			if !old[id] {
				found = id
				return true
			}
		}
		return false
	})
	check("a "+kind+" appears", ok && strings.HasPrefix(out, "true"), out)
	return found
}

func (b *bot) had(id uint64, event byte) bool { return bytes.IndexByte(b.events[id], event) >= 0 }

// many counts items while the bot is locked, as in until.
func (b *bot) many(name string) (n int) {
	for _, i := range b.slots {
		if itemName(i) == name {
			n += int(i.Stack.Count)
		}
	}
	return n
}

func (b *bot) on(target uint64, action int32, slot int32) {
	b.send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{
		TargetEntityRuntimeID: target, ActionType: action, HotBarSlot: slot, HeldItem: see(b, func() protocol.ItemInstance { return b.slots[uint32(slot)] }), Position: b.pos,
	}})
}

func (b *bot) use(slot int32) {
	b.send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
		ActionType: protocol.UseItemActionClickAir, TriggerType: protocol.TriggerTypePlayerInput, HotBarSlot: slot,
		HeldItem: see(b, func() protocol.ItemInstance { return b.slots[uint32(slot)] }), Position: b.pos,
	}})
}

// kill hits a creature until it is dead.
func (b *bot) kill(id uint64) bool {
	for range 60 {
		if see(b, func() bool { return b.had(id, packet.ActorEventDeath) }) {
			return true
		}
		if p := see(b, func() *packet.AddActor { return b.actors[id] }); p != nil {
			b.walk(see(b, func() mgl32.Vec3 { return p.Position }).Add(mgl32.Vec3{1, eyes, 1}))
		}
		b.on(id, protocol.UseItemOnEntityActionAttack, 0)
		time.Sleep(110 * time.Millisecond)
	}
	return false
}

func (b *bot) get(item string, n int) int32 {
	b.command(fmt.Sprintf("/give %q %s %d", b.name, item, n))
	b.until(func() bool { return b.many(item) >= n })
	return b.find(item)
}

func name(id uint32) string {
	n, _, _ := world.DefaultBlockRegistry.RuntimeIDToState(id)
	return strings.TrimPrefix(n, "minecraft:")
}

// place puts blocks down with commands' help: it gives them and clicks on the ground.
func (b *bot) place(item string, pos protocol.BlockPos) {
	slot := b.get(item, 1)
	b.hold(slot)
	b.click(protocol.BlockPos{pos[0], pos[1] - 1, pos[2]}, 1, slot, mgl32.Vec3{0.5, 1, 0.5})
	b.until(func() bool { return name(b.block(pos)) != "air" })
}

const floor = -60

func life(addr string) {
	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	defer a.conn.Close()
	stand := func(x, z float32) { a.walk(mgl32.Vec3{x, floor + eyes, z}) }
	// jump goes further than a player can walk at once.
	jump := func(x, z float32) {
		a.command(fmt.Sprintf("/tp %.1f %d %.1f", x, floor, z))
		a.until(func() bool { return a.pos.Sub(mgl32.Vec3{x, a.pos[1], z}).Len() < 1 })
		stand(x, z)
		a.until(func() bool {
			return name(a.block(protocol.BlockPos{int32(x) + 10, floor - 1, int32(z)})) == "grass_block"
		})
	}
	stand(20.5, 20.5)
	a.command("/time set 1000")
	a.command("/gamerule keepInventory true")
	check("game rules reach clients", a.until(func() bool { return a.rules["keepinventory"] == true }), a.rules)
	check("a wrong rule is refused", strings.HasPrefix(a.command("/gamerule nonsense true"), "false"))
	check("the weather changes", strings.HasPrefix(a.command("/weather thunder"), "true") && a.until(func() bool {
		return a.level[packet.LevelEventStartRaining] == 1 && a.level[packet.LevelEventStartThunderstorm] == 1
	}), a.level)
	a.command("/weather clear 100000")
	check("the sky clears up", a.until(func() bool {
		return a.level[packet.LevelEventStopRaining] > 0 && a.level[packet.LevelEventStopThunderstorm] > 0
	}), a.level)
	a.command("/xp 5L")
	check("experience shows", a.until(func() bool { return a.stats["player.level"] == 5 && a.stats["player.experience"] == 0 }), a.stats)
	a.command("/xp 9")
	check("and grows", a.until(func() bool {
		return a.stats["player.level"] == 5 && a.stats["player.experience"] > 0.4 && a.stats["player.experience"] < 0.6
	}), a.stats)
	a.command("/xp -20000L")

	// Items that Dragonfly, and so the bot, has no code for.
	a.command("/clear")
	for i, item := range []string{"shield", "trident", "oak_boat", "piston"} {
		out := a.command("/give Alice " + item)
		check("there are items like "+item, a.until(func() bool { return a.slots[uint32(i)].Stack.Count == 1 }) && a.err == nil, out, a.err)
	}
	a.hold(3)
	a.click(protocol.BlockPos{18, floor - 1, 20}, 1, 3, mgl32.Vec3{0.5, 1, 0.5})
	check("a piston can be placed", a.until(func() bool { return name(a.block(protocol.BlockPos{18, floor, 20})) == "piston" }))
	a.command("/clear")

	// Farming.
	field := protocol.BlockPos{22, floor, 20}
	ground := protocol.BlockPos{22, floor - 1, 20}
	hoe := a.get("iron_hoe", 1)
	a.click(ground, 1, hoe, mgl32.Vec3{0.5, 1, 0.5})
	check("a hoe makes farmland", a.until(func() bool { return name(a.block(ground)) == "farmland" }), name(a.block(ground)))
	check("the hoe wears out", a.until(func() bool { return a.slots[uint32(hoe)].Stack.NBTData["Damage"] == int32(1) }))
	seeds := a.get("wheat_seeds", 2)
	a.click(ground, 1, seeds, mgl32.Vec3{0.5, 1, 0.5})
	check("seeds go into it", a.until(func() bool { return name(a.block(field)) == "wheat" }), name(a.block(field)))
	a.click(protocol.BlockPos{24, floor - 1, 20}, 1, seeds, mgl32.Vec3{0.5, 1, 0.5})
	time.Sleep(200 * time.Millisecond)
	check("but not into grass", name(a.block(protocol.BlockPos{24, floor, 20})) != "wheat")
	meal := a.get("bone_meal", 64)
	a.click(field, 1, meal, mgl32.Vec3{0.5, 0.5, 0.5})
	growth := func() int32 {
		_, p, _ := world.DefaultBlockRegistry.RuntimeIDToState(a.block(field))
		g, _ := p["growth"].(int32)
		return g
	}
	check("bone meal makes it grow", a.until(func() bool { return growth() >= 2 }), growth())
	a.command("/gamerule randomTickSpeed 4000")
	ripe := false
	for i := 0; i < 8 && !ripe; i++ { // Dry farmland makes it slow.
		ripe = a.until(func() bool { return growth() == 7 })
	}
	check("and it grows by itself", ripe, see(a, growth))
	a.command("/gamerule randomTickSpeed 1")
	a.command("/clear")
	a.act(protocol.PlayerActionPredictDestroyBlock, field)
	a.act(protocol.PlayerActionStartBreak, field)
	stand(22.5, 20.5)
	check("ripe wheat gives wheat", a.until(func() bool { return a.many("wheat") > 0 }), a.count("wheat"))
	stand(20.5, 20.5)
	sapling := a.get("oak_sapling", 1)
	young := protocol.BlockPos{26, floor, 20}
	a.walk(mgl32.Vec3{24.5, floor + eyes, 20.5})
	a.click(protocol.BlockPos{26, floor - 1, 20}, 1, sapling, mgl32.Vec3{0.5, 1, 0.5})
	check("planting a tree", a.until(func() bool { return name(a.block(young)) == "oak_sapling" }), name(a.block(young)))
	meal = a.get("bone_meal", 64)
	for range 64 {
		if see(a, func() bool { return name(a.block(young)) == "oak_log" }) {
			break
		}
		a.click(young, 1, meal, mgl32.Vec3{0.5, 0.5, 0.5})
		time.Sleep(60 * time.Millisecond)
	}
	leaves := func() (n int) {
		for _, id := range a.blocks {
			if name(id) == "oak_leaves" {
				n++
			}
		}
		return n
	}
	check("a tree grows", a.until(func() bool { return name(a.block(young)) == "oak_log" && leaves() > 20 }), name(a.block(young)), leaves())
	a.command("/clear")

	// Fire.
	a.command("/gamerule doFireTick true")
	stand(40.5, 20.5)
	for x := range int32(3) {
		a.place("oak_planks", protocol.BlockPos{42 + x, floor, 20})
	}
	flint := a.get("flint_and_steel", 1)
	a.click(protocol.BlockPos{43, floor, 20}, 1, flint, mgl32.Vec3{0.5, 1, 0.5})
	check("planks burn", a.until(func() bool { return name(a.block(protocol.BlockPos{43, floor + 1, 20})) == "fire" }), name(a.block(protocol.BlockPos{43, floor + 1, 20})))
	burnt := func() bool {
		for x := range int32(3) {
			if name(a.block(protocol.BlockPos{42 + x, floor, 20})) != "oak_planks" {
				return true
			}
		}
		return false
	}
	stand(36.5, 20.5)
	for i := 0; i < 25 && !a.until(burnt); i++ {
	}
	check("and burn down", see(a, burnt))
	a.command("/clear")
	a.command("/heal")

	// Animals.
	a.command("/gamerule doFireTick false")
	stand(60.5, 20.5)
	sword := func() { a.hold(a.get("diamond_sword", 1)) }
	first := a.summon("cow", mgl32.Vec3{62.5, floor, 20.5})
	second := a.summon("cow", mgl32.Vec3{62.5, floor, 22.5})
	wheat := a.get("wheat", 8)
	a.hold(wheat)
	a.on(first, protocol.UseItemOnEntityActionInteract, wheat)
	check("a fed cow is in love", a.until(func() bool { return a.had(first, 21) && a.flags[first]&(1<<protocol.EntityDataFlagInLove) != 0 }), a.events[first])
	a.on(second, protocol.UseItemOnEntityActionInteract, wheat)
	check("two of them have a calf", a.until(func() bool { return len(a.shown("cow")) == 3 }) || a.until(func() bool { return len(a.shown("cow")) == 3 }), len(a.shown("cow")))
	check("breeding gives experience", a.until(func() bool { return a.stats["player.experience"] > 0 || len(a.shown("xp_orb")) > 0 }), a.stats)
	check("food is used up", a.count("wheat") == 6, a.count("wheat"))
	bucket := a.get("bucket", 1)
	a.hold(bucket)
	a.on(first, protocol.UseItemOnEntityActionInteract, bucket)
	check("milking", a.until(func() bool { return a.many("milk_bucket") == 1 }))
	a.command("/clear")
	sheep := a.summon("sheep", mgl32.Vec3{58.5, floor, 20.5})
	shears := a.get("shears", 1)
	a.hold(shears)
	a.on(sheep, protocol.UseItemOnEntityActionInteract, shears)
	check("shearing", a.until(func() bool { return len(a.things) > 0 && a.flags[sheep]&(1<<protocol.EntityDataFlagSheared) != 0 }), len(a.things), a.flags[sheep])
	a.command("/clear")
	sword()
	before := see(a, func() float32 { return a.stats["player.level"] + a.stats["player.experience"] })
	check("killing a cow", a.kill(first), a.events[first])
	check("the body vanishes", a.until(func() bool { return a.actors[first] == nil }))
	stand(60.5, 20.5)
	at := see(a, func() mgl32.Vec3 {
		for _, t := range a.things {
			if itemName(t.Item) == "beef" {
				return t.Position
			}
		}
		return a.pos
	})
	a.walk(mgl32.Vec3{at[0], floor + eyes, at[2]})
	check("it leaves beef", a.until(func() bool { return a.many("beef") > 0 }), a.count("beef"), len(a.things))
	check("and experience", a.until(func() bool { return a.stats["player.level"]+a.stats["player.experience"] > before }), a.stats)
	// The bot has no name for spawn eggs.
	a.command("/clear")
	a.until(func() bool { return a.slots[0].Stack.Count == 0 })
	a.command("/give Alice pig_spawn_egg")
	a.until(func() bool { return a.slots[0].Stack.Count == 1 })
	egg := int32(0)
	stand(70.5, 20.5)
	a.click(protocol.BlockPos{72, floor - 1, 20}, 1, egg, mgl32.Vec3{0.5, 1, 0.5})
	check("spawn eggs", a.until(func() bool { return len(a.shown("pig")) == 1 }), len(a.shown("pig")))
	if len(see(a, func() []uint64 { return a.shown("pig") })) == 0 {
		return
	}
	moved := see(a, func() mgl32.Vec3 { return a.actors[a.shown("pig")[0]].Position })
	stand(74.5, 20.5)
	carrot := a.get("carrot", 1)
	a.hold(carrot)
	stand(78.5, 20.5)
	check("a pig follows a carrot", a.until(func() bool { return a.actors[a.shown("pig")[0]].Position.Sub(moved).Len() > 2 }), a.actors[a.shown("pig")[0]].Position)

	// Monsters.
	jump(100.5, 20.5)
	a.command("/clear")
	zombie := a.summon("zombie", mgl32.Vec3{106.5, floor, 20.5})
	check("zombies burn by day", a.until(func() bool { return a.flags[zombie]&1 != 0 }), a.flags[zombie])
	a.command("/time set 18000")
	zombie = a.summon("zombie", mgl32.Vec3{94.5, floor, 24.5})
	check("a zombie comes and hits", a.until(func() bool { return a.stats["health"] < 20 }) || a.until(func() bool { return a.stats["health"] < 20 }), a.stats["health"], a.actors[zombie])
	sword()
	check("killing it", a.kill(zombie))
	a.command("/kill")
	check("a player dies and comes back with the items", a.until(func() bool { return a.stats["health"] == 0 }) && a.count("diamond_sword") == 1)
	a.send(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: 1})
	check("respawning", a.until(func() bool { return a.stats["health"] == 20 }))
	jump(130.5, 20.5)
	skeleton := a.summon("skeleton", mgl32.Vec3{138.5, floor, 20.5})
	check("a skeleton shoots", a.until(func() bool { return len(a.shown("arrow")) > 0 }) || a.until(func() bool { return len(a.shown("arrow")) > 0 }))
	check("and hits", a.until(func() bool { return a.stats["health"] < 20 }) || a.until(func() bool { return a.stats["health"] < 20 }) || a.until(func() bool { return a.stats["health"] < 20 }), a.stats["health"])
	check("killing it", a.kill(skeleton))
	a.command("/heal")
	jump(160.5, 20.5)
	a.summon("creeper", mgl32.Vec3{164.5, floor, 20.5})
	check("a creeper explodes", a.until(func() bool { return a.level[packet.LevelEventParticlesExplosion] > 0 }) || a.until(func() bool { return a.level[packet.LevelEventParticlesExplosion] > 0 }), a.level)
	holes := func(from, to int32) (n int) {
		for pos, id := range a.blocks {
			if pos[0] >= from && pos[0] < to && pos[1] < floor && name(id) == "air" {
				n++
			}
		}
		return n
	}
	check("it leaves a hole", a.until(func() bool { return holes(150, 175) > 5 }), holes(150, 175))
	check("and hurts", a.until(func() bool { return a.stats["health"] < 20 }), a.stats["health"])
	a.command("/kill")
	a.send(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: 1})
	a.until(func() bool { return a.stats["health"] == 20 })

	// Bows and TNT.
	a.command("/clear")
	jump(200.5, 20.5)
	pig := a.summon("pig", mgl32.Vec3{200.5, floor, 26.5})
	bow := a.get("bow", 1)
	a.get("arrow", 5)
	a.hold(bow)
	a.yaw = 0
	a.input(nil)
	a.use(bow)
	time.Sleep(1200 * time.Millisecond)
	a.input(nil)
	a.send(&packet.InventoryTransaction{TransactionData: &protocol.ReleaseItemTransactionData{ActionType: protocol.ReleaseItemActionRelease, HotBarSlot: bow, HeldItem: see(a, func() protocol.ItemInstance { return a.slots[uint32(bow)] }), HeadPosition: a.pos}})
	check("shooting uses an arrow", a.until(func() bool { return a.many("arrow") == 4 }), a.count("arrow"))
	check("the arrow flies", a.until(func() bool { return a.sounds["bow"] > 0 }), a.sounds)
	_ = pig
	ball := a.get("snowball", 1)
	a.hold(ball)
	a.use(ball)
	check("throwing a snowball", a.until(func() bool { return a.many("snowball") == 0 }))
	explosions := see(a, func() int { return a.level[packet.LevelEventParticlesExplosion] })
	stand(230.5, 20.5)
	a.place("tnt", protocol.BlockPos{234, floor, 20})
	flint = a.get("flint_and_steel", 1)
	a.click(protocol.BlockPos{234, floor, 20}, 1, flint, mgl32.Vec3{0.5, 1, 0.5})
	check("TNT is lit", a.until(func() bool { return len(a.shown("tnt")) == 1 }))
	stand(215.5, 20.5)
	check("and explodes", a.until(func() bool { return a.level[packet.LevelEventParticlesExplosion] > explosions }) || a.until(func() bool { return a.level[packet.LevelEventParticlesExplosion] > explosions }))
	check("with a crater", a.until(func() bool { return holes(225, 245) > 15 }), holes(225, 245))
	a.command("/summon lightning_bolt 215.5 -60 40.5")
	check("lightning", a.until(func() bool { return a.sounds["thunder"] > 0 }), a.sounds)

	// What stays after a restart.
	jump(60.5, 20.5)
	a.command("/xp -20000L")
	a.command("/xp 3L")
	a.command("/gamerule pvp false")
	a.command("/weather rain 10000")
	check("the animals are still there", a.until(func() bool { return len(a.shown("cow")) == 2 }), len(a.shown("cow")))
	out := a.command("/tps")
	check("the server is not busy", strings.Contains(out, "creatures"), out)
	fmt.Println("      " + out)
}

func lived(addr string) {
	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	defer a.conn.Close()
	check("experience is kept", a.until(func() bool { return a.stats["player.level"] == 3 }), a.stats)
	check("the weather is kept", a.until(func() bool { return a.level[packet.LevelEventStartRaining] == 1 }), a.level)
	out := a.command("/gamerule pvp")
	check("the rules are kept", out == "true pvp = false", out)
	cows := func() bool { return len(a.shown("cow")) == 2 && len(a.shown("sheep")) == 1 }
	check("the animals are kept", a.until(cows) || a.until(cows), len(a.shown("cow")), len(a.shown("sheep")))
}
