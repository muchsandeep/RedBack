package main

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const (
	overworld = 0
	below     = 1
)

// crossed waits until the bot is in a dimension and has all of the land around it there.
func (b *bot) crossed(realm int32) bool {
	if !b.until(func() bool { return b.realm == realm }) {
		return false
	}
	b.input(nil) // The server waits for this before it believes any other position.
	return b.until(func() bool { return b.holes() == 0 }) || b.until(func() bool { return b.holes() == 0 })
}

// feet returns the block the bot stands in.
func (b *bot) feet() protocol.BlockPos {
	return see(b, func() protocol.BlockPos {
		return protocol.BlockPos{int32(math.Floor(float64(b.pos[0]))), int32(math.Floor(float64(b.pos[1] - eyes + 0.1))), int32(math.Floor(float64(b.pos[2])))}
	})
}

func (b *bot) is(pos protocol.BlockPos, name string) bool {
	return b.until(func() bool {
		n, _, _ := world.DefaultBlockRegistry.RuntimeIDToState(b.block(pos))
		return n == "minecraft:"+name
	})
}

// wait stays where it is for a while, as clients do that send their position all the time.
func (b *bot) wait(limit time.Duration, f func() bool) time.Duration {
	start := time.Now()
	for time.Since(start) < limit && !see(b, f) {
		b.input([]int32{packet.InputFlagVerticalCollision})
		time.Sleep(50 * time.Millisecond)
	}
	return time.Since(start)
}

func (b *bot) step(dx, dz float32) {
	at := see(b, func() mgl32.Vec3 { return b.pos })
	b.walk(at.Add(mgl32.Vec3{dx, 0, dz}))
}

var middle = mgl32.Vec3{0.5, 0.5, 0.5}

// nether needs a flat overworld, creative mode, and Alice as an operator.
func nether(addr string) {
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
	place := func(on protocol.BlockPos, face int32, item string) { a.click(on, face, a.find(item), middle) }
	give := func(item string, n int) {
		out := a.command(fmt.Sprintf("/give Alice %s %d", item, n))
		check("giving "+item, strings.HasPrefix(out, "true") && a.until(func() bool { return true }) && a.has(item, n), out)
	}
	a.until(func() bool { return a.holes() == 0 })
	a.walk(mgl32.Vec3{20.5, -60 + eyes, 21.5})
	b.walk(mgl32.Vec3{24.5, -60 + eyes, 21.5})
	check("they see each other", a.until(func() bool { return a.entity("Bob") != 0 }) && b.until(func() bool { return b.entity("Alice") != 0 }))

	// A frame without two of its corners, two blocks wide and three high.
	give("obsidian", 20)
	give("flint_and_steel", 1)
	place(protocol.BlockPos{20, -61, 24}, 1, "flint_and_steel")
	check("lighting a fire", a.is(protocol.BlockPos{20, -60, 24}, "fire"))
	a.act(protocol.PlayerActionStartBreak, protocol.BlockPos{20, -61, 24})
	check("putting it out", a.is(protocol.BlockPos{20, -60, 24}, "air") && a.is(protocol.BlockPos{20, -61, 24}, "grass_block"))
	for x := int32(19); x <= 22; x++ {
		place(protocol.BlockPos{x, -61, 24}, 1, "obsidian")
	}
	for y := int32(-60); y < -56; y++ {
		place(protocol.BlockPos{19, y, 24}, 1, "obsidian")
		place(protocol.BlockPos{22, y, 24}, 1, "obsidian")
	}
	place(protocol.BlockPos{19, -56, 24}, 5, "obsidian")
	light := func() { place(protocol.BlockPos{20, -60, 24}, 1, "flint_and_steel") }
	inside := protocol.BlockPos{21, -57, 24}
	light()
	check("an open frame only burns", a.is(protocol.BlockPos{20, -59, 24}, "fire") && a.is(inside, "air"))
	place(protocol.BlockPos{22, -56, 24}, 4, "obsidian")
	check("the frame is complete", a.is(protocol.BlockPos{21, -56, 24}, "obsidian"))
	a.act(protocol.PlayerActionStartBreak, protocol.BlockPos{20, -60, 24})
	check("the fire is out", a.is(protocol.BlockPos{20, -59, 24}, "air"))
	light()
	check("lighting a portal", a.becomes(inside, "minecraft:portal", map[string]any{"portal_axis": "x"}) && b.is(protocol.BlockPos{20, -59, 24}, "portal"))
	a.act(protocol.PlayerActionStartBreak, protocol.BlockPos{22, -58, 24})
	check("without its frame it goes out", a.is(inside, "air") && a.is(protocol.BlockPos{20, -59, 24}, "air"))
	place(protocol.BlockPos{22, -59, 24}, 1, "obsidian")
	light()
	check("lighting it again", a.is(inside, "portal"))

	// Creative players travel at once.
	door := mgl32.Vec3{20.5, -59 + eyes, 24.5}
	quit, slowest := make(chan bool), make(chan time.Duration)
	go func() {
		var most time.Duration
		for {
			select {
			case <-quit:
				slowest <- most
				return
			default:
				start := time.Now()
				b.command("/tps")
				most = max(most, time.Since(start))
			}
		}
	}()
	a.walk(door)
	a.wait(4*time.Second, func() bool { return a.realm == below })
	close(quit)
	pause := <-slowest
	check("the game goes on while a portal is built", pause < 300*time.Millisecond, pause)
	if os.Getenv("BOT_TIMES") != "" {
		fmt.Println("ok    the longest answer took", pause)
	}
	check("the Nether arrives", a.crossed(below), a.realm, a.holes(), a.err)
	check("the other player does not see her", b.until(func() bool { return b.entity("Alice") == 0 }))
	at := a.feet()
	floor := at
	floor[1]--
	check("there is a portal on the other side", a.is(at, "portal") && a.is(floor, "obsidian"), at)
	check("near the matching place", max(at[0]-2, 2-at[0]) <= 18 && max(at[2]-3, 3-at[2]) <= 18, at)
	name := map[string]int{}
	see(a, func() bool {
		for _, c := range a.chunks {
			for i := range 32768 {
				n, _, _ := world.DefaultBlockRegistry.RuntimeIDToState(c.Block(uint8(i>>4&15), int16(i>>8), uint8(i&15), 0))
				name[strings.TrimPrefix(n, "minecraft:")]++
			}
		}
		return true
	})
	check("it is the Nether", name["netherrack"] > 100000 && name["lava"] > 1000 && name["grass_block"] == 0 && name["water"] == 0, name["netherrack"], name["lava"])
	a.wait(time.Second, func() bool { return a.realm != below })
	check("she stays there", a.realm == below)
	b.chat = nil
	b.command("/msg Alice hello")
	check("they can still talk", a.until(func() bool { return a.heard("hello") }))

	// Some room beside the portal. Its frame goes along x or z.
	axis := func() any {
		_, p, _ := world.DefaultBlockRegistry.RuntimeIDToState(see(a, func() uint32 { return a.block(at) }))
		return p["portal_axis"]
	}()
	var dx, dz int32 = 0, 1
	if axis == "z" {
		dx, dz = 1, 0
	}
	side := func(n, up int32) protocol.BlockPos { return protocol.BlockPos{at[0] + n*dx, at[1] + up, at[2] + n*dz} }
	for n := int32(1); n <= 3; n++ {
		for up := int32(0); up <= 2; up++ {
			if !a.is(side(n, up), "air") {
				a.act(protocol.PlayerActionStartBreak, side(n, up))
			}
		}
	}
	back := func() { a.step(-float32(dx)*2, -float32(dz)*2) }
	a.step(float32(dx)*2, float32(dz)*2)
	a.wait(300*time.Millisecond, func() bool { return false })

	// What is different there.
	a.command("/clear")
	give("water_bucket", 1)
	give("obsidian", 5)
	give("magma", 1)
	give("flint_and_steel", 1)
	give("chest", 1)
	below2 := side(2, -1)
	if !a.is(below2, "netherrack") {
		a.act(protocol.PlayerActionStartBreak, below2)
	}
	place(side(1, -1), 1, "water_bucket")
	time.Sleep(200 * time.Millisecond)
	check("water does not stay", a.is(side(1, 0), "air"))
	b.blocks = map[protocol.BlockPos]uint32{}
	place(side(1, -1), 1, "chest")
	check("a chest", a.is(side(1, 0), "chest"), side(1, 0))
	a.until(func() bool { return true })
	check("the overworld hears nothing of it", len(see(b, func() map[protocol.BlockPos]uint32 { return b.blocks })) == 0, b.blocks)
	a.click(side(1, 0), 1, 8, middle)
	check("opening the chest", a.until(func() bool { return a.window != nil && len(a.content) == 27 }))
	check("filling the chest", a.items(move(3, slot(hotbar, byte(a.find("obsidian"))), slot(protocol.ContainerLevelEntity, 4))))
	a.send(&packet.ContainerClose{WindowID: a.window.WindowID, ContainerType: a.window.ContainerType})
	a.until(func() bool { return a.window == nil })

	// Fire and hot stone.
	a.act(protocol.PlayerActionStartBreak, below2)
	place(side(1, -1), map[bool]int32{true: 5, false: 3}[dx == 1], "magma")
	check("placing magma", a.is(below2, "magma"), below2)
	a.command("/gamemode survival")
	a.wait(3*time.Second, func() bool { return a.stats["health"] < 20 })
	check("magma hurts", a.stats["health"] < 20, a.stats["health"])
	place(below2, 1, "flint_and_steel")
	check("fire on magma", a.is(side(2, 0), "fire"))
	a.wait(3*time.Second, func() bool { return a.flags[1]&1 != 0 && a.stats["health"] < 17 })
	check("fire burns her", a.flags[1]&1 != 0 && a.stats["health"] < 17, a.flags[1], a.stats["health"])
	a.act(protocol.PlayerActionStartBreak, below2)
	a.command("/heal")

	// Survival players have to wait.
	back()
	took := a.wait(8*time.Second, func() bool { return a.realm == overworld })
	check("the way back takes four seconds", a.crossed(overworld) && took > 3500*time.Millisecond && took < 6*time.Second, took)
	home := a.feet()
	check("it leads to the first portal", home == protocol.BlockPos{20, -59, 24}, home)
	check("they see each other again", b.until(func() bool { return b.entity("Alice") != 0 }) && a.until(func() bool { return a.entity("Bob") != 0 }))

	// Items go through it as well.
	a.walk(mgl32.Vec3{20.5, -59 + eyes, 22})
	a.yaw = 0
	a.input(nil)
	at0 := uint32(a.find("obsidian"))
	old := a.slots[at0]
	one := old
	one.Stack.Count = 1
	a.hold(int32(at0))
	a.send(&packet.InventoryTransaction{TransactionData: &protocol.NormalTransactionData{}, Actions: []protocol.InventoryAction{
		{SourceType: protocol.InventoryActionSourceWorld, NewItem: one},
		{SourceType: protocol.InventoryActionSourceContainer, WindowID: protocol.Option(int8(0)), InventorySlot: at0, OldItem: old},
	}})
	check("an item appears", b.until(func() bool { return len(b.things) == 1 }))
	check("the portal takes it away", b.until(func() bool { return len(b.things) == 0 }), len(b.things))

	// Commands.
	out := a.command("/dimension nether")
	check("/dimension", out == "true Alice is in the nether now" && a.crossed(below), out, a.err)
	check("the item is there", a.until(func() bool { return len(a.things) == 1 }), len(a.things))
	out = a.command("/tp ~ 64 ~")
	check("/tp counts from the bottom of the Nether", strings.Contains(out, " 64.0 ") && a.until(func() bool { return math.Abs(float64(a.pos[1]-64-eyes)) < 0.1 }) && a.realm == below, out, a.pos)
	out = a.command("/setworldspawn")
	check("nobody starts in the Nether", strings.HasPrefix(out, "false"), out)
	out = a.command("/locate village")
	check("no villages there", strings.HasPrefix(out, "false There are none"), out)
	a.command("/gamemode creative")
	for _, kind := range []string{"fortress", "bastion_remnant"} {
		id := map[string]string{"fortress": "MobSpawner", "bastion_remnant": "Chest"}[kind]
		found := a.visit(kind, id, 100)
		check("what is in a "+kind, len(found) > 0, len(found))
	}
	a.command("/gamemode survival")
	n := a.respawns
	a.command("/kill")
	check("dying there", a.until(func() bool { return a.stats["health"] == 0 }))
	a.send(&packet.PlayerAction{EntityRuntimeID: 1, ActionType: protocol.PlayerActionRespawn})
	a.send(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: 1})
	check("coming back in the overworld", a.crossed(overworld) && a.until(func() bool { return a.respawns > n && a.stats["health"] == 20 }), a.realm, a.respawns, a.stats)
	a.command("/gamemode creative")
	a.command("/dimension nether")
	a.crossed(below)
	a.command(fmt.Sprintf("/tp %d %d %d", side(3, 0)[0], side(3, 0)[1], side(3, 0)[2]))
	check("no errors", a.err == nil && b.err == nil, a.err, b.err)
	fmt.Println("ok    nether", at[0], at[1], at[2], dx, dz)
	time.Sleep(300 * time.Millisecond)
	a.conn.Close()
	b.conn.Close()
	time.Sleep(300 * time.Millisecond)
}

// stayed runs after nether and a restart.
func stayed(addr string) {
	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	check("she is still in the Nether", a.realm == below && a.crossed(below), a.realm, a.holes(), a.err)
	var chest, portal protocol.BlockPos
	see(a, func() bool {
		f := protocol.BlockPos{int32(math.Floor(float64(a.pos[0]))), int32(math.Floor(float64(a.pos[1] - eyes + 0.1))), int32(math.Floor(float64(a.pos[2])))}
		for dx := int32(-4); dx <= 4; dx++ {
			for dz := int32(-4); dz <= 4; dz++ {
				p := protocol.BlockPos{f[0] + dx, f[1], f[2] + dz}
				switch n, _, _ := world.DefaultBlockRegistry.RuntimeIDToState(a.block(p)); n {
				case "minecraft:chest":
					chest = p
				case "minecraft:portal":
					portal = p
				}
			}
		}
		return true
	})
	in := a.look(chest)
	check("the chest has what it had", slices.Equal(in, []string{"4 obsidian 3"}), in, chest)
	a.walk(mgl32.Vec3{float32(portal[0]) + 0.5, float32(portal[1]) + eyes, float32(portal[2]) + 0.5})
	a.wait(4*time.Second, func() bool { return a.realm == overworld })
	check("the portal still leads to the first one", a.crossed(overworld) && a.feet() == protocol.BlockPos{20, -59, 24}, a.feet(), portal)
	check("no errors", a.err == nil, a.err)
}
