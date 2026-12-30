package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
)

// visit goes to the next building of a kind and returns its block entities with an ID.
func (b *bot) visit(kind, id string, height int) map[protocol.BlockPos]map[string]any {
	answer := b.command("/locate " + kind)
	var x, z int
	_, err := fmt.Sscanf(answer, "true The next "+kind+" is at x %d, z %d", &x, &z)
	check("there is a "+kind, err == nil, answer)
	b.command(fmt.Sprintf("/tp %d %d %d", x, height, z))
	centre := protocol.ChunkPos{int32(x) >> 4, int32(z) >> 4}
	check("the "+kind+" arrives", b.arrive(centre), b.holes(), b.err)
	return see(b, func() map[protocol.BlockPos]map[string]any {
		found := map[protocol.BlockPos]map[string]any{}
		for p, e := range b.details {
			if e["id"] == id && distance(protocol.ChunkPos{p[0] >> 4, p[2] >> 4}, centre) < 9 {
				found[p] = e
			}
		}
		return found
	})
}

// arrive waits until all land around a chunk is there. After a jump the server may have to make it.
func (b *bot) arrive(centre protocol.ChunkPos) bool {
	for range 5 {
		if b.until(func() bool { return distance(b.centre, centre) < 2 && b.holes() == 0 }) {
			return true
		}
	}
	return false
}

// buildings looks at some of the buildings of a world and opens a chest twice.
func buildings(addr string) {
	b, err := join(addr, "Alice")
	if err != nil {
		check("joining", false, err)
		return
	}
	defer b.conn.Close()
	b.until(func() bool { return b.holes() == 0 })

	colours := map[any]bool{}
	for _, e := range b.visit("village", "Bed", 200) {
		colours[e["color"]] = true
	}
	check("beds in a village have colours", len(colours) > 0 && !colours[nil], colours)
	spawners := b.visit("stronghold", "MobSpawner", 200)
	silverfish := 0
	for _, e := range spawners {
		if e["EntityIdentifier"] == "minecraft:silverfish" {
			silverfish++
		}
	}
	check("a stronghold has a spawner of silverfish", silverfish == 1, spawners)

	treasure := 0
	for p := range b.visit("buried_treasure", "Chest", 200) {
		if distance(protocol.ChunkPos{p[0] >> 4, p[2] >> 4}, b.centre) == 0 && p[1] > 40 {
			treasure++
			check("a treasure has a heart of the sea", slices.ContainsFunc(b.look(p), func(s string) bool { return strings.Contains(s, "heart_of_the_sea") }), p)
		}
	}
	check("there is one treasure", treasure == 1, treasure)

	chests := b.visit("desert_pyramid", "Chest", 200)
	check("a pyramid has chests", len(chests) >= 4, len(chests))
	total := 0
	var full protocol.BlockPos
	for p := range chests {
		first := b.look(p)
		total += len(first)
		if second := b.look(p); !slices.Equal(first, second) {
			check("a chest keeps what is in it", false, first, second)
		}
		if len(first) > 1 {
			full = p
		}
	}
	check("there is loot in the chests", total > len(chests)*2, total)

	before := b.look(full)
	var from, count byte
	var name string
	_, _ = fmt.Sscan(before[0], &from, &name, &count)
	check("taking loot", b.items(move(count, slot(protocol.ContainerLevelEntity, from), slot(protocol.ContainerInventory, 9))))
	check("what was taken is gone", slices.Equal(b.look(full), before[1:]), before, b.look(full))
	check("no errors", b.err == nil, b.err)
	time.Sleep(200 * time.Millisecond)
	fmt.Println("chest", full[0], full[1], full[2], before[1:])
}

// chest prints what is in the chest at a place that the arguments give.
func chest(addr string) {
	b, err := join(addr, "Alice")
	if err != nil {
		check("joining", false, err)
		return
	}
	defer b.conn.Close()
	b.until(func() bool { return b.holes() == 0 })
	var p protocol.BlockPos
	for i := range p {
		n, _ := strconv.Atoi(arg(3+i, "0"))
		p[i] = int32(n)
	}
	fmt.Println("chest", p[0], p[1], p[2], b.look(p))
}

// look opens a chest and lists the slots that hold something.
func (b *bot) look(p protocol.BlockPos) []string {
	b.command(fmt.Sprintf("/tp %d %d %d", p[0], p[1]+1, p[2]))
	near := protocol.ChunkPos{p[0] >> 4, p[2] >> 4}
	b.arrive(near)
	b.input(nil)
	b.mu.Lock()
	b.window, b.content, b.contentOf = nil, nil, 0
	b.mu.Unlock()
	b.click(p, 1, 0, mgl32.Vec3{0.5, 1, 0.5})
	if !b.until(func() bool { return b.window != nil && len(b.content) == 27 }) {
		return []string{"does not open"}
	}
	return see(b, func() []string {
		var names []string
		for i, it := range b.content {
			if it.Stack.Count > 0 {
				names = append(names, fmt.Sprint(i, " ", itemName(it), " ", it.Stack.Count))
			}
		}
		return names
	})
}
