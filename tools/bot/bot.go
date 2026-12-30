package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/df-mc/dragonfly/server/block/cube"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/df-mc/dragonfly/server/world/chunk"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// bot is a client that remembers what the server told it.
type bot struct {
	conn       *minecraft.Conn
	name       string
	tick       uint64
	pos        mgl32.Vec3
	yaw, pitch float32
	// realm is the dimension: 0 is the overworld, 1 the Nether.
	realm int32

	mu        sync.Mutex
	chunks    map[protocol.ChunkPos]*chunk.Chunk
	names     map[uint64]string // Entities that are shown, by runtime ID.
	at        map[uint64]mgl32.Vec3
	listed    map[uuid.UUID]string
	ownID     int64
	held      map[uint64]int32
	flags     map[uint64]int64
	blocks    map[protocol.BlockPos]uint32
	chat      []string
	output    []*packet.CommandOutput
	slots     map[uint32]protocol.ItemInstance
	centre    protocol.ChunkPos
	centred   bool
	loading   map[protocol.ChunkPos][]*loadingChunk
	creative  []protocol.CreativeItem
	stacks    []protocol.ItemStackResponse
	swings    int
	entities  int
	details   map[protocol.BlockPos]map[string]any // Block entities by place.
	things    map[uint64]*packet.AddItemActor
	actors    map[uint64]*packet.AddActor
	level     map[int32]int // How often each level event came.
	sounds    map[string]int
	rules     map[string]any
	stats     map[string]float32
	events    map[uint64][]byte
	motion    mgl32.Vec3
	window    *packet.ContainerOpen
	content   []protocol.ItemInstance // Of the window contentOf.
	contentOf uint32
	data      map[int32]int32
	armour    map[uint64]int32
	under     map[int32]int32 // Strength of effects.
	charms    []protocol.EnchantmentOption
	signs     int
	titles    map[uint64]string // Names of creatures.
	seats     map[int64]int64   // What riders sit on.
	trades    *packet.UpdateTrade
	bed       byte
	respawns  int
	time      int32
	deaths    []string
	mode      int32
	tp        int
	effects   int
	packets   int
	bytes     int
	err       error
}

// join connects a client and waits until it has spawned.
func join(addr, name string) (*bot, error) { return joinWith(addr, name, papers{}) }

// joinWith does the same with other papers, which only matter when there is a key to sign them.
func joinWith(addr, name string, p papers) (*bot, error) {
	b := &bot{
		name: name, chunks: map[protocol.ChunkPos]*chunk.Chunk{}, loading: map[protocol.ChunkPos][]*loadingChunk{}, names: map[uint64]string{}, at: map[uint64]mgl32.Vec3{},
		listed: map[uuid.UUID]string{}, held: map[uint64]int32{}, flags: map[uint64]int64{},
		blocks: map[protocol.BlockPos]uint32{}, slots: map[uint32]protocol.ItemInstance{}, mode: -1,
		things: map[uint64]*packet.AddItemActor{}, actors: map[uint64]*packet.AddActor{}, level: map[int32]int{}, sounds: map[string]int{}, rules: map[string]any{}, stats: map[string]float32{}, events: map[uint64][]byte{}, data: map[int32]int32{}, armour: map[uint64]int32{}, under: map[int32]int32{}, titles: map[uint64]string{}, seats: map[int64]int64{},
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	dialer := minecraft.Dialer{
		ErrorLog:     log,
		IdentityData: login.IdentityData{DisplayName: name, Identity: uuid.NewSHA1(uuid.NameSpaceDNS, []byte(name)).String()},
		PacketFunc: func(h packet.Header, payload []byte, _, _ net.Addr) {
			strict(h.PacketID, payload)
			if h.PacketID == packet.IDCreativeContent { // The library keeps this one to itself.
				pk := &packet.CreativeContent{}
				pk.Marshal(protocol.NewReader(bytes.NewReader(payload), 0, false))
				b.creative = pk.Items
			}
			if h.PacketID == packet.IDCraftingData {
				learned.Do(func() {
					pk := &packet.CraftingData{}
					pk.Marshal(protocol.NewReader(bytes.NewReader(payload), 0, false))
					learn(pk)
				})
			}
		},
		DisconnectOnInvalidPackets: true,
		DisconnectOnUnknownPackets: true,
		FlushRate:                  5 * time.Millisecond,
	}
	if name != "Bob Smith" { // One of them keeps the plain skin.
		persona(&dialer.ClientData)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var network minecraft.Network = minecraft.NetherNet{Log: log}
	if issuerKey != nil {
		signed := &signedNetwork{NetherNet: minecraft.NetherNet{Log: log}, papers: p, name: name}
		network, dialer.Protocol = signed, signedProtocol{minecraft.DefaultProtocol, signed}
	}
	conn, err := dialer.DialContextNetwork(ctx, network, "http://"+addr)
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}
	if err := conn.DoSpawnContext(ctx); err != nil {
		return nil, fmt.Errorf("spawn: %w", err)
	}
	for _, it := range conn.GameData().Items {
		itemNames.Store(int32(it.RuntimeID), it.Name)
	}
	b.conn, b.pos, b.realm = conn, conn.GameData().PlayerPosition, conn.GameData().Dimension
	go b.read()
	return b, nil
}

func (b *bot) read() {
	for {
		pk, err := b.conn.ReadPacket()
		b.mu.Lock()
		if err != nil {
			b.err = err
			b.mu.Unlock()
			return
		}
		b.packets++
		b.handle(pk)
		b.mu.Unlock()
	}
}

func (b *bot) handle(pk packet.Packet) {
	switch pk := pk.(type) {
	case *packet.ChangeDimension:
		// Nothing of the old dimension is left.
		b.realm, b.pos, b.centred = pk.Dimension, pk.Position, false
		clear(b.chunks)
		clear(b.loading)
		clear(b.blocks)
		clear(b.names)
		clear(b.things)
		clear(b.actors)
		clear(b.details)
		b.send(&packet.PlayerAction{EntityRuntimeID: 1, ActionType: protocol.PlayerActionDimensionChangeDone})
	case *packet.LevelChunk:
		if pk.Dimension != b.realm {
			b.err = fmt.Errorf("chunk %v is of dimension %v, not %v", pk.Position, pk.Dimension, b.realm)
			return
		}
		if !b.centred {
			b.err = fmt.Errorf("chunk %v arrived before the server said where the view is", pk.Position)
			return
		}
		c, err := chunk.NetworkDecode(world.DefaultBlockRegistry, pk.RawPayload, int(pk.SubChunkCount), b.heights())
		if err != nil {
			b.err = fmt.Errorf("chunk %v: %w", pk.Position, err)
			return
		}
		b.bytes += len(pk.RawPayload)
		if limit, ok := pk.SubChunkLimit.Value(); ok {
			b.request(pk.Position, int(limit), c)
			return
		}
		b.chunks[pk.Position] = c
	case *packet.SubChunk:
		b.sections(pk)
	case *packet.NetworkChunkPublisherUpdate:
		// The client forgets what is out of view.
		b.centre, b.centred = protocol.ChunkPos{pk.Position[0] >> 4, pk.Position[2] >> 4}, true
		for pos := range b.chunks {
			if distance(pos, b.centre) > viewDistance {
				delete(b.chunks, pos)
			}
		}
	case *packet.PlayerList:
		for _, e := range pk.Entries {
			if e.ActionType == protocol.PlayerListActionAdd {
				b.listed[e.UUID] = e.Username
				if e.Username == b.name {
					b.ownID = e.EntityUniqueID
				}
			} else {
				delete(b.listed, e.UUID)
			}
		}
	case *packet.AddPlayer:
		b.names[pk.EntityRuntimeID], b.at[pk.EntityRuntimeID] = pk.Username, pk.Position
		b.held[pk.EntityRuntimeID] = pk.HeldItem.Stack.NetworkID
	case *packet.AddItemActor:
		b.things[pk.EntityRuntimeID] = pk
	case *packet.AddActor:
		b.actors[pk.EntityRuntimeID] = pk
		b.entitled(pk.EntityRuntimeID, pk.EntityMetadata)
		if f, ok := pk.EntityMetadata[protocol.EntityDataKeyFlags].(int64); ok {
			b.flags[pk.EntityRuntimeID] = f
		}
	case *packet.LevelSoundEvent:
		b.sounds[pk.SoundType]++
	case *packet.GameRulesChanged:
		for _, r := range pk.GameRules {
			b.rules[r.Name] = r.Value
		}
	case *packet.MoveActorAbsolute:
		if a := b.actors[pk.EntityRuntimeID]; a != nil {
			a.Position = pk.Position
		}
		if t := b.things[pk.EntityRuntimeID]; t != nil {
			t.Position = pk.Position
		}
	case *packet.UpdateAttributes:
		for _, a := range pk.Attributes {
			b.stats[strings.TrimPrefix(a.Name, "minecraft:")] = a.Value
		}
	case *packet.ActorEvent:
		b.events[pk.EntityRuntimeID] = append(b.events[pk.EntityRuntimeID], pk.EventType)
	case *packet.SetActorMotion:
		b.motion = pk.Velocity
	case *packet.ContainerOpen:
		// gophertunnel sometimes swaps two packets that arrive together, so the content may be here.
		if b.window = pk; b.contentOf != uint32(pk.WindowID) {
			b.content = nil
		}
	case *packet.ContainerClose:
		b.window = nil
	case *packet.ContainerSetData:
		b.data[pk.Key] = pk.Value
	case *packet.MobEffect:
		if pk.Operation == packet.MobEffectRemove {
			delete(b.under, pk.EffectType)
		} else {
			b.under[pk.EffectType] = pk.Amplifier
		}
	case *packet.PlayerEnchantOptions:
		b.charms = pk.Options
	case *packet.OpenSign:
		b.signs++
	case *packet.BlockActorData:
		if b.details == nil {
			b.details = map[protocol.BlockPos]map[string]any{}
		}
		b.details[pk.Position] = pk.NBTData
	case *packet.MobArmourEquipment:
		b.armour[pk.EntityRuntimeID] = pk.Chestplate.Stack.NetworkID
	case *packet.Respawn:
		b.respawns++
	case *packet.SetTime:
		b.time = pk.Time
	case *packet.DeathInfo:
		b.deaths = append(b.deaths, pk.Cause)
	case *packet.RemoveActor:
		delete(b.things, uint64(pk.EntityUniqueID))
		delete(b.actors, uint64(pk.EntityUniqueID))
		delete(b.names, uint64(pk.EntityUniqueID))
	case *packet.MovePlayer:
		if pk.EntityRuntimeID == 1 {
			b.pos = pk.Position
			b.tp++
		}
		b.at[pk.EntityRuntimeID] = pk.Position
	case *packet.SetActorLink:
		if l := pk.EntityLink; l.Type == protocol.EntityLinkRemove {
			delete(b.seats, l.RiderEntityUniqueID)
		} else {
			b.seats[l.RiderEntityUniqueID] = l.RiddenEntityUniqueID
		}
	case *packet.UpdateTrade:
		b.trades = pk
	case *packet.SetActorData:
		b.entitled(pk.EntityRuntimeID, pk.EntityMetadata)
		if f, ok := pk.EntityMetadata[protocol.EntityDataKeyPlayerFlags].(byte); ok && pk.EntityRuntimeID == 1 {
			b.bed = f
		}
		if f, ok := pk.EntityMetadata[protocol.EntityDataKeyFlags].(int64); ok {
			b.flags[pk.EntityRuntimeID] = f
		}
	case *packet.Text:
		b.chat = append(b.chat, pk.Message)
	case *packet.CommandOutput:
		b.output = append(b.output, pk)
	case *packet.UpdateBlock:
		b.blocks[pk.Position] = pk.NewBlockRuntimeID
	case *packet.InventoryContent:
		if pk.WindowID == 0 {
			for i, it := range pk.Content {
				b.slots[uint32(i)] = it
			}
		} else {
			b.content, b.contentOf = pk.Content, pk.WindowID
		}
	case *packet.InventorySlot:
		if pk.WindowID == 0 {
			b.slots[pk.Slot] = pk.NewItem
		}
	case *packet.ItemStackResponse:
		b.stacks = append(b.stacks, pk.Responses...)
	case *packet.MobEquipment:
		b.held[pk.EntityRuntimeID] = pk.NewItem.Stack.NetworkID
	case *packet.Animate:
		b.swings++
	case *packet.LevelEvent:
		b.effects++
		b.level[pk.EventType]++
	case *packet.SetPlayerGameType:
		b.mode = pk.GameType
	}
}

const viewDistance = 8

// verify turns on slow checks of every chunk.
var verify = true

// loadingChunk is a chunk whose sections have been requested.
type loadingChunk struct {
	c       *chunk.Chunk
	left    int
	entries map[int16]protocol.SubChunkEntry
}

// opaque returns whether a block stops all light. Dragonfly believes that of plants it does not know.
func opaque(id uint32) bool {
	name, _, _ := world.DefaultBlockRegistry.RuntimeIDToState(id)
	switch strings.TrimPrefix(name, "minecraft:") {
	case "seagrass", "brown_mushroom", "red_mushroom", "short_dry_grass", "tall_dry_grass", "leaf_litter", "bush", "firefly_bush", "wildflowers", "kelp":
		return false
	}
	// The library does not know how these look and takes them for whole blocks.
	for _, part := range []string{"button", "piston", "door", "pressure_plate", "repeater", "comparator", "daylight_detector", "rail", "stonecutter_block", "grindstone", "anvil"} {
		if strings.Contains(name, part) {
			return false
		}
	}
	return world.DefaultBlockRegistry.FilteringBlock(id) == 15
}

// checkHeights compares the height maps sent with those Dragonfly calculates.
func (l *loadingChunk) checkHeights(limits cube.Range) error {
	low := int16(limits.Min())
	var heights [16][16]int16
	for x := range uint8(16) {
		for z := range uint8(16) {
			y := int16(limits.Max())
			for y >= low && !opaque(l.c.Block(x, y, z, 0)) {
				y--
			}
			heights[z][x] = y + 1
		}
	}
	for index, e := range l.entries {
		want, above, below := protocol.HeightMap{}, true, true
		for z := range 16 {
			for x := range 16 {
				switch at := (heights[z][x] - low) >> 4; {
				case at > index:
					want[z][x], below = 16, false
				case at < index:
					want[z][x], above = -1, false
				default:
					want[z][x], above, below = int8((heights[z][x]-low)&15), false, false
				}
			}
		}
		kind := byte(protocol.HeightMapDataHasData)
		if above {
			kind = protocol.HeightMapDataTooHigh
		} else if below {
			kind = protocol.HeightMapDataTooLow
		}
		got, ok := e.HeightMapData.Value()
		render, _ := e.RenderHeightMapData.Value()
		if e.HeightMapType != kind || e.RenderHeightMapType != kind || ok != (kind == protocol.HeightMapDataHasData) || (ok && (got != want || render != want)) {
			for z := range 16 {
				for x := range 16 {
					if ok && got[z][x] != want[z][x] {
						name, _, _ := world.DefaultBlockRegistry.RuntimeIDToState(l.c.Block(uint8(x), heights[z][x]-1, uint8(z), 0))
						return fmt.Errorf("wrong height in section %v: %v, want %v because of %v", index, got[z][x], want[z][x], name)
					}
				}
			}
			return fmt.Errorf("wrong heights in section %v: kind %v, want %v", index, e.HeightMapType, kind)
		}
	}
	return nil
}

func distance(a, b protocol.ChunkPos) int {
	return int(math.Round(math.Hypot(float64(a[0]-b[0]), float64(a[1]-b[1]))))
}

// heights returns the heights there are blocks at.
func (b *bot) heights() cube.Range {
	if b.realm == 1 {
		return cube.Range{0, 127}
	}
	return cube.Range{-64, 319}
}

// request asks for the sections of a chunk, as clients do when a chunk arrives without them.
func (b *bot) request(pos protocol.ChunkPos, limit int, c *chunk.Chunk) {
	pk := &packet.SubChunkRequest{Dimension: b.realm, Position: protocol.SubChunkPos{pos[0], int32(b.heights().Min() >> 4), pos[1]}}
	for y := range min(limit+1, (b.heights().Height()+1)>>4) {
		pk.Offsets = append(pk.Offsets, protocol.SubChunkOffset{0, int8(y), 0})
	}
	b.loading[pos] = append(b.loading[pos], &loadingChunk{c, len(pk.Offsets), map[int16]protocol.SubChunkEntry{}})
	b.send(pk)
}

// sectionEnd returns where the blocks of a section end and its block entities begin.
func sectionEnd(data []byte) int {
	at := 3
	varint := func() uint64 {
		v, n := binary.Uvarint(data[at:])
		at += max(n, 1)
		return v
	}
	for range data[1] { // Layers
		bits, count := int(data[at]>>1), uint64(1)
		at++
		if bits > 0 {
			perWord := 32 / bits
			at += (4096 + perWord - 1) / perWord * 4
			count = varint() / 2
		}
		for range count {
			varint()
		}
	}
	return at
}

func (b *bot) sections(pk *packet.SubChunk) {
	for _, e := range pk.SubChunkEntries {
		pos := protocol.ChunkPos{pk.Position[0] + int32(e.Offset[0]), pk.Position[2] + int32(e.Offset[2])}
		// A chunk that leaves the view and comes back is asked for twice. Answers come in order.
		var l *loadingChunk
		if waiting := b.loading[pos]; len(waiting) > 0 {
			l = waiting[0]
		}
		data, _ := e.RawPayload.Value()
		away := distance(pos, b.centre) > viewDistance
		if l == nil || (e.Result != protocol.SubChunkResultSuccess && e.Result != protocol.SubChunkResultSuccessAllAir && !(away && e.Result == protocol.SubChunkResultChunkNotFound)) {
			b.err = fmt.Errorf("section %v of %v: result %v", e.Offset, pk.Position, e.Result)
			return
		}
		if e.Result == protocol.SubChunkResultSuccess {
			index := byte(pk.Position[1] + int32(e.Offset[1]) - int32(b.heights().Min()>>4))
			end := sectionEnd(data)
			for rest := bytes.NewBuffer(data[end:]); rest.Len() > 0; {
				var entity map[string]any
				if err := nbt.NewDecoderWithEncoding(rest, nbt.NetworkLittleEndian).Decode(&entity); err != nil || entity["id"] == nil {
					b.err = fmt.Errorf("block entity in section %v of %v: %w", e.Offset, pk.Position, err)
					return
				}
				b.entities++
				if b.details == nil {
					b.details = map[protocol.BlockPos]map[string]any{}
				}
				x, _ := entity["x"].(int32)
				y, _ := entity["y"].(int32)
				z, _ := entity["z"].(int32)
				b.details[protocol.BlockPos{x, y, z}] = entity
			}
			payload := append(bytes.Clone(data[:end]), 1, 2) // Sections, then biomes that repeat.
			payload = append(payload, bytes.Repeat([]byte{255}, b.heights().Height()>>4)...)
			full, err := chunk.NetworkDecode(world.DefaultBlockRegistry, payload, 1, b.heights())
			if err != nil {
				b.err = fmt.Errorf("section %v of %v: %w", e.Offset, pk.Position, err)
				return
			}
			l.c.Sub()[index] = full.Sub()[index]
			b.bytes += len(data)
		}
		l.entries[int16(pk.Position[1])+int16(e.Offset[1])-int16(b.heights().Min()>>4)] = e
		if l.left--; l.left == 0 {
			if verify && !away {
				if err := l.checkHeights(b.heights()); err != nil {
					b.err = fmt.Errorf("chunk %v: %w", pos, err)
				}
			}
			if b.loading[pos] = b.loading[pos][1:]; len(b.loading[pos]) == 0 {
				delete(b.loading, pos)
			}
			if !away {
				b.chunks[pos] = l.c
			}
		}
	}
}

// holes counts the chunks in view that the client does not have or that have no ground.
func (b *bot) holes() int {
	n := 0
	me := protocol.ChunkPos{int32(math.Floor(float64(b.pos[0]))) >> 4, int32(math.Floor(float64(b.pos[2]))) >> 4}
	for x := me[0] - viewDistance; x <= me[0]+viewDistance; x++ {
		for z := me[1] - viewDistance; z <= me[1]+viewDistance; z++ {
			pos := protocol.ChunkPos{x, z}
			if distance(pos, me) > viewDistance {
				continue
			}
			if c := b.chunks[pos]; c == nil || c.Block(9, int16(b.heights().Min()), 9, 0) == world.DefaultBlockRegistry.AirRuntimeID() {
				n++
			}
		}
	}
	return n
}

// see returns what f says about the state of the bot.
func see[T any](b *bot, f func() T) T {
	b.mu.Lock()
	defer b.mu.Unlock()
	return f()
}

// until waits for f to become true.
func (b *bot) until(f func() bool) bool {
	for range 300 {
		if see(b, f) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func (b *bot) entitled(id uint64, data map[uint32]any) {
	if n, ok := data[protocol.EntityDataKeyName].(string); ok {
		b.titles[id] = n
	}
}

func (b *bot) entity(name string) uint64 {
	for id, n := range b.names {
		if n == name {
			return id
		}
	}
	return 0
}

func (b *bot) heard(text string) bool {
	for _, line := range b.chat {
		if strings.Contains(line, text) {
			return true
		}
	}
	return false
}

func (b *bot) send(pk packet.Packet) { _ = b.conn.WritePacket(pk) }

// input sends one client tick, changed by the functions passed.
func (b *bot) input(flags []int32, change ...func(*packet.PlayerAuthInput)) {
	b.tick++
	pk := &packet.PlayerAuthInput{
		Position: see(b, func() mgl32.Vec3 { return b.pos }), Pitch: b.pitch, Yaw: b.yaw, HeadYaw: b.yaw, Tick: b.tick,
		InputData: protocol.NewInputFlagsFromIDs(packet.InputFlagCount, flags),
		InputMode: packet.InputModeMouse, PlayMode: packet.PlayModeNormal, InteractionModel: packet.InteractionModelCrosshair,
	}
	for _, f := range change {
		f(pk)
	}
	b.send(pk)
}

func (b *bot) walk(to mgl32.Vec3) {
	b.mu.Lock()
	b.pos = to
	b.mu.Unlock()
	b.input(nil)
}

func (b *bot) act(action int32, pos protocol.BlockPos) {
	b.input([]int32{packet.InputFlagPerformBlockActions}, func(pk *packet.PlayerAuthInput) {
		pk.BlockActions = protocol.Option([]protocol.PlayerBlockAction{{Action: action, BlockPos: pos, Face: 1}})
	})
}

func (b *bot) click(pos protocol.BlockPos, face, slot int32, clicked mgl32.Vec3) {
	b.send(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{
		ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput, BlockPosition: pos, BlockFace: face,
		HotBarSlot: slot, HeldItem: see(b, func() protocol.ItemInstance { return b.slots[uint32(slot)] }), Position: b.pos, ClickedPosition: clicked,
	}})
}

func (b *bot) command(line string) string {
	n := see(b, func() int { return len(b.output) })
	b.send(&packet.CommandRequest{CommandLine: line, CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer, UUID: uuid.New()}, Version: "latest"})
	if !b.until(func() bool { return len(b.output) > n }) {
		return "(no answer)"
	}
	return see(b, func() string {
		out := b.output[n]
		if len(out.OutputMessages) != 1 {
			return "(wrong number of messages)"
		}
		return fmt.Sprint(out.OutputMessages[0].Success, " ", out.OutputMessages[0].Message)
	})
}
