// Command bot tests a running RedBack server with simulated players.
//
//	bot test [addr]           checks every feature of the server
//	bot kept [addr]           checks that a restarted server still has the changes of the test
//	bot view [addr]           checks that a flying player never misses a part of the world
//	bot race [addr]           checks that players who join while blocks change see the changes
//	bot keys [file]           makes keys that stand in for Microsoft's; see login.go
//	bot login [addr]          checks that forged logins are refused
//	bot survive [addr]        checks mining, crafting, chests, furnaces, health, fights and liquids
//	bot life [addr]           checks farming, fire, weather, experience, creatures, arrows and explosions
//	bot machines [addr]       checks redstone, pistons, hoppers and dispensers
//	bot machined [addr]       checks what a restarted server still knows of the machines test
//	bot mash [addr] [n] [s]   lets n players misuse machines for s seconds
//	bot comforts [addr]       checks signs, double chests, beds, enchanting, brewing and effects
//	bot comforted [addr]      checks what a restarted server still knows of the comforts test
//	bot work [addr]           checks anvils and other stations, name tags and trades
//	bot worked [addr]         checks what a restarted server still knows of the work test
//	bot ride [addr]           checks boats, rails and minecarts
//	bot rode [addr]           checks that rides are still there after a restart
//	bot lived [addr]          checks what a restarted server still knows of the life test
//	bot survived [addr]       checks what a restarted server still knows of the survival test
//	bot terrain [addr]        checks generated chunks and prints a number that stands for all of them
//	bot load [addr] [n] [s]   lets n players walk around for s seconds
//	bot latency [addr] [n]    measures how long n answers take, best while a load test runs elsewhere
//	bot churn [addr] [n] [r]  lets n players join and leave r times
//	bot fuzz [addr] [n] [r]   lets n players send r broken packets each
//
// See tests/run.sh for the settings that each of them expects.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/df-mc/dragonfly/server/block"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const eyes = 1.62

var failed int

func check(what string, ok bool, detail ...any) {
	if ok {
		fmt.Println("ok    " + what)
		return
	}
	failed++
	fmt.Println("FAIL  "+what, fmt.Sprint(detail...))
}

func arg(i int, def string) string {
	if len(os.Args) > i {
		return os.Args[i]
	}
	return def
}

func main() {
	world.DefaultBlockRegistry.Finalize()
	if arg(1, "") == "keys" {
		if err := makeKeys(arg(2, "keys.json")); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		return
	}
	if err := useKey(); err != nil {
		fmt.Println("BOT_KEY:", err)
		os.Exit(1)
	}
	addr := arg(2, "127.0.0.1:19132")
	switch arg(1, "") {
	case "machines":
		machines(addr)
	case "machined":
		machined(addr)
	case "mash":
		n, _ := strconv.Atoi(arg(3, "4"))
		seconds, _ := strconv.Atoi(arg(4, "20"))
		mash(addr, n, seconds)
	case "work":
		work(addr)
	case "worked":
		worked(addr)
	case "ride":
		ride(addr)
	case "rode":
		rode(addr)
	case "comforts":
		comforts(addr)
	case "comforted":
		comforted(addr)
	case "test":
		test(addr)
	case "kept":
		kept(addr)
	case "view":
		view(addr)
	case "race":
		race(addr)
	case "login":
		logins(addr)
	case "survive":
		survive(addr)
	case "survived":
		survived(addr)
	case "terrain":
		terrain(addr)
	case "buildings":
		buildings(addr)
	case "life":
		life(addr)
	case "lived":
		lived(addr)
	case "nether":
		nether(addr)
	case "stayed":
		stayed(addr)
	case "chest":
		chest(addr)
	case "load":
		n, _ := strconv.Atoi(arg(3, "50"))
		s, _ := strconv.Atoi(arg(4, "20"))
		load(addr, n, s)
	case "latency":
		n, _ := strconv.Atoi(arg(3, "50"))
		latency(addr, n)
	case "churn":
		n, _ := strconv.Atoi(arg(3, "10"))
		rounds, _ := strconv.Atoi(arg(4, "10"))
		churn(addr, n, rounds)
	case "fuzz":
		n, _ := strconv.Atoi(arg(3, "10"))
		count, _ := strconv.Atoi(arg(4, "2000"))
		fuzz(addr, n, count)
	default:
		fmt.Println("usage: bot test|kept|view|race|keys|login|survive|survived|terrain|buildings|chest|work|worked|ride|rode|life|lived|nether|stayed|load|latency|churn|fuzz [addr] [players] [seconds|rounds|packets]")
		os.Exit(2)
	}
	if failed > 0 {
		fmt.Println(failed, "failed")
		os.Exit(1)
	}
}

func status(addr string) string {
	resp, err := http.Get("http://" + addr + "/v1/join")
	if err != nil {
		return err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func block(name string, properties map[string]any) uint32 {
	id, ok := world.DefaultBlockRegistry.StateToRuntimeID(name, properties)
	if !ok {
		panic("unknown block " + name)
	}
	return id
}

func test(addr string) {
	s := status(addr)
	check("server list entry", strings.Contains(s, `"name":"RedBack Server"`) && strings.Contains(s, `"players":0`), s)

	a, err := join(addr, "Alice")
	if err != nil {
		check("Alice joins", false, err)
		return
	}
	check("Alice joins", true)
	described := map[string]bool{}
	for _, d := range a.conn.GameData().CustomBlocks {
		described[d.Name] = true
	}
	missing := 0
	for _, d := range world.DataDrivenBlocks() {
		if !described[d.Name] {
			missing++
		}
	}
	// A client that lacks one of these numbers all block states differently.
	check("the server describes the blocks that clients do not know", missing == 0 && len(described) > 0, missing, "missing of", len(world.DataDrivenBlocks()))
	check("the player has one number everywhere", a.until(func() bool { return len(a.listed) == 1 }) && a.ownID == a.conn.GameData().EntityUniqueID, a.ownID)
	// What the real game says about a packet it cannot read has to end up in the log.
	_ = a.conn.WritePacket(&packet.PacketViolationWarning{Severity: 2, PacketID: 77, ViolationContext: "test\nline"})
	air := world.DefaultBlockRegistry.AirRuntimeID()
	check("all chunks in view arrive", a.until(func() bool { return len(a.chunks) == 225 }), len(a.chunks), a.err)
	check("the flat world is right", see(a, func() bool {
		c := a.chunks[protocol.ChunkPos{0, 0}]
		return c != nil && c.Block(3, -64, 5, 0) == block("minecraft:bedrock", map[string]any{"infiniburn_bit": false}) &&
			c.Block(3, -63, 5, 0) == block("minecraft:dirt", nil) && c.Block(3, -61, 5, 0) == block("minecraft:grass_block", nil) &&
			c.Block(3, -60, 5, 0) == air && c.Block(3, 200, 5, 0) == air
	}))
	check("Alice is in the player list", a.until(func() bool { return len(a.listed) == 1 }))

	b, err := join(addr, "Bob Smith")
	if err != nil {
		check("Bob joins", false, err)
		return
	}
	check("join message", a.until(func() bool { return a.heard("Bob Smith joined the game") }), a.chat)
	check("player count", strings.Contains(status(addr), `"players":2`), status(addr))
	check("both are in both lists", a.until(func() bool { return len(a.listed) == 2 }) && b.until(func() bool { return len(b.listed) == 2 }))
	check("Alice sees Bob", a.until(func() bool { return a.entity("Bob Smith") != 0 }))
	check("Bob sees Alice", b.until(func() bool { return b.entity("Alice") != 0 }))
	alice, bob := b.entity("Alice"), a.entity("Bob Smith")

	// Movement.
	a.walk(mgl32.Vec3{3, -60 + eyes, 4})
	check("movement", b.until(func() bool { return b.at[alice] == mgl32.Vec3{3, -60 + eyes, 4} }), b.at[alice])
	a.input([]int32{packet.InputFlagSneaking})
	check("sneaking", b.until(func() bool { return b.flags[alice]&(1<<protocol.EntityDataFlagSneaking) != 0 }))
	a.input(nil)
	check("standing up", b.until(func() bool { return b.flags[alice]&(1<<protocol.EntityDataFlagSneaking) == 0 }))
	a.send(&packet.Animate{ActionType: packet.AnimateActionSwingArm, EntityRuntimeID: 1})
	check("arm swing", b.until(func() bool { return b.swings > 0 }))

	// Chat.
	a.send(&packet.Text{TextType: packet.TextTypeChat, SourceName: "Alice", Message: "héllo"})
	check("chat", b.until(func() bool { return b.heard("<Alice> héllo") }) && a.until(func() bool { return a.heard("<Alice> héllo") }), b.chat)

	// Blocks.
	ground := protocol.BlockPos{5, -61, 5}
	a.act(protocol.PlayerActionStartBreak, ground)
	check("breaking a block", b.until(func() bool { id, ok := b.blocks[ground]; return ok && id == air }))
	check("break particles", b.until(func() bool { return b.effects > 0 }))
	far := protocol.BlockPos{60, -61, 5}
	a.act(protocol.PlayerActionStartBreak, far)
	check("too far away to break", a.until(func() bool { return a.blocks[far] == block("minecraft:grass_block", nil) }) && see(b, func() bool { _, ok := b.blocks[far]; return !ok }))

	// Items. Creative item 1 is moved to the first hotbar slot.
	request(a, 1, 28, 0)
	check("taking a creative item", a.until(func() bool { return len(a.stacks) == 1 && a.stacks[0].Status == protocol.ItemStackResponseStatusOK }), a.stacks)
	a.send(&packet.MobEquipment{EntityRuntimeID: 1, HotBarSlot: 0, InventorySlot: 0})
	check("held item", b.until(func() bool { return b.held[alice] != 0 }))
	a.click(protocol.BlockPos{2, -61, 2}, 1, 0, mgl32.Vec3{0.5, 1, 0.5})
	placed := protocol.BlockPos{2, -60, 2}
	check("placing a block", b.until(func() bool { return b.blocks[placed] != 0 && b.blocks[placed] != air }))
	a.send(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -3, Actions: []protocol.StackRequestAction{
		&protocol.SwapStackRequestAction{Source: slot(28, 0), Destination: slot(7, 1)}}}}})
	check("a bad item request is refused", a.until(func() bool { return len(a.stacks) == 2 && a.stacks[1].Status != protocol.ItemStackResponseStatusOK }), a.stacks)
	a.send(&packet.Interact{ActionType: packet.InteractActionOpenInventory})
	a.send(&packet.BlockPickRequest{Position: protocol.BlockPos{1, -61, 1}, HotBarSlot: 0})
	check("picking a block", a.until(func() bool { return a.slots[0].Stack.BlockRuntimeID == int32(block("minecraft:grass_block", nil)) }), a.slots[0])

	// Blocks that depend on how they are placed.
	n := int32(0)
	oriented := func(name string, properties map[string]any, yaw float32, face int32, height float32) {
		want, item := block(name, properties), uint32(0)
		for _, c := range a.creative {
			if id, _, _ := world.DefaultBlockRegistry.RuntimeIDToState(uint32(c.Item.BlockRuntimeID)); id == name {
				item = c.CreativeItemNetworkID
			}
		}
		request(a, item, 28, byte(1+n%8))
		a.yaw = yaw
		a.input(nil)
		base := protocol.BlockPos{n - 1, -61, 8}
		target := protocol.BlockPos{n - 1, -60, 8}
		if face != 1 { // Beside the block placed before.
			base = protocol.BlockPos{n - 2, -60, 8}
		}
		a.click(base, face, 1+n%8, mgl32.Vec3{0.5, height, 0.5})
		check(fmt.Sprint("placing ", name, properties), b.until(func() bool { return b.blocks[target] == want }), b.blocks[target], want)
		n++
	}
	oriented("minecraft:oak_log", map[string]any{"pillar_axis": "y"}, 0, 1, 1)
	oriented("minecraft:oak_log", map[string]any{"pillar_axis": "x"}, 0, 5, 0.5)
	oriented("minecraft:oak_stairs", map[string]any{"weirdo_direction": int32(2), "upside_down_bit": false, "minecraft:corner": "none"}, 0, 1, 1)
	oriented("minecraft:oak_stairs", map[string]any{"weirdo_direction": int32(0), "upside_down_bit": true, "minecraft:corner": "none"}, 270, 5, 0.8)
	oriented("minecraft:oak_slab", map[string]any{"minecraft:vertical_half": "top"}, 0, 5, 0.8)
	oriented("minecraft:furnace", map[string]any{"minecraft:cardinal_direction": "north"}, 0, 1, 1)

	// Commands.
	out := a.command("/list")
	check("/list", strings.HasPrefix(out, "true 2/100 players online: Alice, Bob Smith"), out)
	out = a.command("/help")
	check("/help", strings.Contains(out, "/gamemode"), out)
	out = a.command("/tps")
	check("/tps", strings.HasPrefix(out, "true 20.") || strings.HasPrefix(out, "true 19.9"), out)
	out = a.command("/nonsense")
	check("unknown command", strings.HasPrefix(out, "false Unknown"), out)
	out = b.command("/stop")
	check("/stop needs an operator", strings.HasPrefix(out, "false Only"), out)
	out = a.command(`/op "Bob Smith"`)
	check("/op", out == "true Bob Smith is an operator now" && b.until(func() bool { return b.heard("You are an operator") }), out)
	out = a.command("/tp 1000.5 ~5 -1000.5")
	check("/tp to a position", out == "true Teleported to 1000.5 -55.0 -1000.5" && a.until(func() bool { return a.tp > 0 && a.pos[0] == 1000.5 }), out, a.pos)
	check("Bob no longer sees Alice", b.until(func() bool { return b.entity("Alice") == 0 }))
	a.walk(a.pos)
	check("chunks at the new place", a.until(func() bool {
		return a.chunks[protocol.ChunkPos{62, -63}] != nil && a.chunks[protocol.ChunkPos{62, -55}] != nil
	}))
	out = b.command(`/tp "Alice"`)
	check("/tp to a player", out == "true Teleported to Alice" && b.until(func() bool { return b.pos[0] == 1000.5 && b.entity("Alice") != 0 }), out, b.pos)
	out = b.command("/tp Bobby")
	check("/tp to nobody", strings.HasPrefix(out, "false There is no player"), out)
	b.walk(b.pos)
	out = b.command("/gamemode survival")
	check("/gamemode", out == "true Your game mode is now Survival" && b.until(func() bool { return b.mode == 0 }), out)
	request(b, 1, 28, 0)
	check("no creative items in survival", b.until(func() bool { return len(b.stacks) == 1 && b.stacks[0].Status != protocol.ItemStackResponseStatusOK }))
	b.command("/gamemode creative")
	b.walk(mgl32.Vec3{1000.5, -200, -1000.5})
	check("falling out of the world", b.until(func() bool { return b.pos[0] == 8.5 && b.pos[1] > -60 }), b.pos)

	// Leaving, joining again and seeing what changed.
	_ = b.conn.Close()
	check("leave message", a.until(func() bool { return a.heard("Bob Smith left the game") }))
	check("Bob leaves the list", a.until(func() bool { return len(a.listed) == 1 }))
	check("Bob disappears", see(a, func() bool { return a.names[bob] == "" }))
	c, err := join(addr, "Carol")
	if err != nil {
		check("Carol joins", false, err)
		return
	}
	check("changed blocks are kept", c.until(func() bool {
		ch := c.chunks[protocol.ChunkPos{0, 0}]
		return ch != nil && ch.Block(5, -61, 5, 0) == air && ch.Block(2, -60, 2, 0) == b.blocks[placed] && ch.Block(4, -61, 5, 0) == block("minecraft:grass_block", nil)
	}), c.block(protocol.BlockPos{5, -61, 5}), " ", c.block(protocol.BlockPos{2, -60, 2}), " ", b.blocks[placed], " ", c.block(protocol.BlockPos{4, -61, 5}), " ", len(c.chunks), " ", c.pos, c.err)
	check("block entities come with their chunks", c.until(func() bool { return c.entities > 0 }), c.entities)
	again, err := join(addr, "Carol")
	check("joining twice replaces the first", err == nil && c.until(func() bool { return c.err != nil }), err)
	for range 20 {
		again.send(&packet.Text{TextType: packet.TextTypeChat, SourceName: "Carol", Message: "spam"})
	}
	check("chat is limited", again.until(func() bool { return again.heard("too quickly") }))
	check("nobody was disconnected by an error", a.err == nil && again.err == nil, a.err, again.err)
	_ = a.conn.Close()
	_ = again.conn.Close()
	time.Sleep(300 * time.Millisecond)
	check("everybody left", strings.Contains(status(addr), `"players":0`), status(addr))
}

func kept(addr string) {
	b, err := join(addr, "Dave")
	check("the changes are still there", err == nil && b.until(func() bool {
		c := b.chunks[protocol.ChunkPos{0, 0}]
		return c != nil && c.Block(5, -61, 5, 0) == world.DefaultBlockRegistry.AirRuntimeID() && c.Block(4, -60, 8, 0) == block("minecraft:furnace", map[string]any{"minecraft:cardinal_direction": "north"})
	}), err)
}

// view flies around at the speed of a sprinting creative player, and faster.
func view(addr string) {
	b, err := join(addr, "Viewer")
	if err != nil {
		check("joining", false, err)
		return
	}
	complete := func() bool { return b.holes() == 0 }
	check("no holes at the start", b.until(complete), see(b, b.holes))
	for _, leg := range []struct {
		name   string
		dx, dz float32
	}{{"along x", 1.1, 0}, {"diagonally", 0.8, 0.8}, {"back", -1.1, -0.6}, {"across the origin", -0.7, -1.1}, {"fast", 3, 1}} {
		near := 0
		for range 200 {
			b.walk(see(b, func() mgl32.Vec3 { return b.pos }).Add(mgl32.Vec3{leg.dx, 0, leg.dz}))
			time.Sleep(20 * time.Millisecond)
			if see(b, func() bool {
				return b.chunks[protocol.ChunkPos{int32(math.Floor(float64(b.pos[0]))) >> 4, int32(math.Floor(float64(b.pos[2]))) >> 4}] == nil
			}) {
				near++
			}
		}
		check("the ground is always there flying "+leg.name, near == 0, near)
		check("no holes after flying "+leg.name, b.until(complete), see(b, b.holes))
	}
	check("no errors", b.err == nil, b.err)
}

// race lets players join while blocks change. It needs a flat world and creative mode.
func race(addr string) {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	builder, err := join(addr, "Builder")
	check("a builder joins", err == nil, err)
	air := world.DefaultBlockRegistry.AirRuntimeID()
	broken := 0
	wg.Go(func() {
		for i := 0; i < 100; i++ {
			select {
			case <-stop:
				return
			default:
			}
			builder.act(protocol.PlayerActionStartBreak, protocol.BlockPos{int32(i%10) + 4, -61 - int32(i/50), int32(i/10%5) + 6})
			broken++
			time.Sleep(4 * time.Millisecond)
		}
	})
	var late []*bot
	for i := range 8 {
		if l, err := join(addr, fmt.Sprint("Late", i)); err == nil {
			late = append(late, l)
		}
	}
	close(stop)
	wg.Wait()
	var wrong []string
	for _, l := range late {
		l.until(func() bool { return l.holes() == 0 })
		for i := range broken {
			pos := protocol.BlockPos{int32(i%10) + 4, -61 - int32(i/50), int32(i/10%5) + 6}
			if !l.until(func() bool { return l.block(pos) == air }) {
				_, told := l.blocks[pos]
				wrong = append(wrong, fmt.Sprint(l.name, pos, " told of it: ", told))
			}
		}
	}
	check(fmt.Sprint("players who join while ", broken, " blocks change see all changes"), len(late) == 8 && len(wrong) == 0, len(late), " joined, wrong: ", wrong)
}

func slot(container, n byte) protocol.StackRequestSlotInfo {
	return protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: container}, Slot: n}
}

// request asks for a creative item in an inventory slot.
func request(b *bot, item uint32, container, n byte) {
	place := &protocol.PlaceStackRequestAction{}
	place.Count, place.Source, place.Destination = 64, slot(protocol.ContainerCreatedOutput, 50), slot(container, n)
	b.send(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -1, Actions: []protocol.StackRequestAction{
		&protocol.CraftCreativeStackRequestAction{CreativeItemNetworkID: item, NumberOfCrafts: 1}, place,
	}}}})
}

func load(addr string, n, seconds int) {
	verify = false
	bots := make([]*bot, n)
	var wg sync.WaitGroup
	limit := make(chan struct{}, 16)
	start := time.Now()
	for i := range bots {
		wg.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()
			b, err := join(addr, fmt.Sprint("Bot", i))
			if err != nil {
				fmt.Println("Bot", i, err)
				return
			}
			bots[i] = b
		})
	}
	wg.Wait()
	joined := 0
	for _, b := range bots {
		if b != nil {
			joined++
		}
	}
	fmt.Printf("%d of %d joined in %.1f s\n", joined, n, time.Since(start).Seconds())
	end := time.Now().Add(time.Duration(seconds) * time.Second)
	for i, b := range bots {
		if b == nil {
			continue
		}
		wg.Go(func() {
			// Everyone walks a square with another start and turns each four seconds.
			for t := 0; time.Now().Before(end); t++ {
				p := see(b, func() mgl32.Vec3 { return b.pos })
				step := [4]mgl32.Vec3{{0.28, 0, 0}, {0, 0, 0.28}, {-0.28, 0, 0}, {0, 0, -0.28}}[(t/80+i)%4]
				b.walk(p.Add(step))
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
	wg.Wait()
	packets, dropped := 0, 0
	for _, b := range bots {
		if b != nil {
			packets += see(b, func() int { return b.packets })
			if err := see(b, func() error { return b.err }); err != nil {
				if dropped == 0 {
					fmt.Println("the first loss:", err)
				}
				dropped++
			}
		}
	}
	for _, b := range bots {
		if b != nil && b.err == nil {
			out := b.command("/tps")
			for range 5 {
				if out != "(no answer)" {
					break
				}
				out = b.command("/tps")
			}
			fmt.Println(out)
			break
		}
	}
	fmt.Printf("%d packets received, %d players lost\n", packets, dropped)
	check("everybody stayed", joined == n && dropped == 0)
}

func latency(addr string, n int) {
	verify = false
	b, err := join(addr, "Probe")
	if err != nil {
		check("joining", false, err)
		return
	}
	b.until(func() bool { return b.holes() == 0 })
	var times []time.Duration
	for range n {
		start := time.Now()
		if strings.HasPrefix(b.command("/tps"), "true") {
			times = append(times, time.Since(start))
		}
		time.Sleep(50 * time.Millisecond)
	}
	check("every answer came", len(times) == n && b.err == nil, len(times), b.err)
	if len(times) > 0 {
		slices.Sort(times)
		fmt.Println("median", times[len(times)/2], "slowest", times[len(times)-1])
	}
}

func churn(addr string, n, rounds int) {
	for range rounds {
		var wg sync.WaitGroup
		for i := range n {
			wg.Go(func() {
				b, err := join(addr, fmt.Sprint("Bot", i))
				if err != nil {
					check("join", false, err)
					return
				}
				b.until(func() bool { return len(b.chunks) == 225 })
				_ = b.conn.Close()
			})
		}
		wg.Wait()
	}
	check("everybody could join and leave", failed == 0)
}

// fuzz sends packets with random contents and valid packets with random changes.
func fuzz(addr string, n, count int) {
	ids := []uint32{packet.IDPlayerAuthInput, packet.IDText, packet.IDCommandRequest, packet.IDInventoryTransaction, packet.IDItemStackRequest,
		packet.IDMobEquipment, packet.IDInteract, packet.IDContainerClose, packet.IDBlockPickRequest, packet.IDRequestChunkRadius,
		packet.IDRequestAbility, packet.IDAnimate, packet.IDLogin, packet.IDResourcePackClientResponse, packet.IDSubChunkRequest,
		packet.IDRespawn, packet.IDPlayerAction, packet.IDActorEvent, packet.IDMovePlayer}
	valid := [][]byte{
		encode(&packet.PlayerAuthInput{Position: mgl32.Vec3{1, -58, 1}, InputData: protocol.NewInputFlagsFromIDs(packet.InputFlagCount, []int32{packet.InputFlagPerformBlockActions, 8, 25}),
			BlockActions: protocol.Option([]protocol.PlayerBlockAction{{Action: 0, BlockPos: protocol.BlockPos{1, -61, 1}}, {Action: 26, BlockPos: protocol.BlockPos{2, -61, 1}}})}),
		encode(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -1, Actions: []protocol.StackRequestAction{
			&protocol.CraftCreativeStackRequestAction{CreativeItemNetworkID: 5}, &protocol.SwapStackRequestAction{Source: slot(28, 0), Destination: slot(28, 1)}}}}}),
		encode(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{BlockPosition: protocol.BlockPos{1, -61, 1}, BlockFace: 1, TriggerType: 1}}),
		encode(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -1, Actions: []protocol.StackRequestAction{
			&protocol.CraftRecipeStackRequestAction{RecipeNetworkID: 1109, NumberOfCrafts: 1}, take(slot(grid, 28), 1), move(4, slot(protocol.ContainerCreatedOutput, 50), slot(inventory, 20))}}}}),
		encode(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -1, Actions: []protocol.StackRequestAction{
			move(1, slot(hotbar, 0), slot(protocol.ContainerLevelEntity, 5)), move(1, slot(protocol.ContainerLevelEntity, 5), slot(protocol.ContainerCursor, 0))}}}}),
		encode(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{ActionType: protocol.UseItemActionClickAir}}),
		encode(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{TargetEntityRuntimeID: 2, ActionType: protocol.UseItemOnEntityActionAttack}}),
		encode(&packet.InventoryTransaction{TransactionData: &protocol.NormalTransactionData{}, Actions: []protocol.InventoryAction{
			{SourceType: protocol.InventoryActionSourceWorld}, {SourceType: protocol.InventoryActionSourceContainer, WindowID: protocol.Option(int8(0))}}}),
		encode(&packet.Respawn{State: packet.RespawnStateClientReadyToSpawn}),
		encode(&packet.ContainerClose{WindowID: 1}),
		encode(&packet.CommandRequest{CommandLine: "/give Fuzz1 chest 5", CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}, Version: "latest"}),
		encode(&packet.CommandRequest{CommandLine: "/give Fuzz0 lava_bucket 1", CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}, Version: "latest"}),
		encode(&packet.CommandRequest{CommandLine: "/kill Fuzz2", CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}, Version: "latest"}),
		encode(&packet.CommandRequest{CommandLine: "/tp 5 -50 ~7.25", CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}, Version: "latest"}),
		encode(&packet.Text{TextType: packet.TextTypeChat, SourceName: "x", Message: "hello"}),
	}
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			r := rand.New(rand.NewPCG(uint64(i), 7))
			var b *bot
			for sent := range count {
				if b == nil || see(b, func() bool { return b.err != nil }) {
					var err error
					if b, err = join(addr, fmt.Sprint("Fuzz", i)); err != nil {
						check("the server still accepts players", false, err)
						return
					}
				}
				var data []byte
				if r.IntN(2) == 0 {
					data = binary.AppendUvarint(nil, uint64(ids[r.IntN(len(ids))]))
					for range r.IntN(80) {
						data = append(data, byte(r.Uint32()>>r.IntN(8)))
					}
				} else {
					data = bytes.Clone(valid[r.IntN(len(valid))])
					for range 1 + r.IntN(3) {
						data[2+r.IntN(len(data)-2)] = byte(r.Uint32())
					}
					data = data[:len(data)-r.IntN(2)*r.IntN(len(data)-2)]
				}
				_, _ = b.conn.Write(data)
				if sent%10 == 0 {
					time.Sleep(6 * time.Millisecond)
				}
			}
			_ = b.conn.Close()
		})
	}
	wg.Wait()
	last, err := join(addr, "Last")
	check("the server survived", err == nil && last.until(func() bool { return len(last.chunks) > 100 }), err)
}

func encode(pk packet.Packet) []byte {
	buf := bytes.NewBuffer(binary.AppendUvarint(nil, uint64(pk.ID())))
	pk.Marshal(protocol.NewWriter(buf, 0))
	return buf.Bytes()
}
