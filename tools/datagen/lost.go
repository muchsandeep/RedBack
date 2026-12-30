package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/df-mc/dragonfly/server/item"
	"github.com/df-mc/dragonfly/server/item/recipe"
	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/nbt"
)

// lostRecipes registers the recipes that Dragonfly has in its data but leaves out, because the names
// of some ingredients there end with a number, as in minecraft:stone:0.
func lostRecipes() {
	type stack struct {
		Name  string
		Meta  int32
		Count int32
		Tag   string
		Block struct {
			Name   string
			States map[string]any
		}
	}
	type entry struct {
		Input  []stack
		Output []stack
		Block  string
		Width  int32
		Height int32
	}
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/df-mc/dragonfly").Output()
	check(err)
	data, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), "server/item/recipe/crafting_data.nbt"))
	check(err)
	raw := map[string]any{}
	check(nbt.Unmarshal(data, &raw))
	list := func(key string) (out []entry) {
		for _, r := range raw[key].([]any) {
			m := r.(map[string]any)
			e := entry{Block: m["block"].(string)}
			e.Width, _ = m["width"].(int32)
			e.Height, _ = m["height"].(int32)
			stacks := func(key string) (out []stack) {
				l, _ := m[key].([]any)
				for _, i := range l {
					i := i.(map[string]any)
					s := stack{}
					s.Name, _ = i["name"].(string)
					s.Tag, _ = i["tag"].(string)
					s.Meta, _ = i["meta"].(int32)
					switch n := i["count"].(type) {
					case int32:
						s.Count = n
					case int16:
						s.Count = int32(n)
					}
					if b, ok := i["block"].(map[string]any); ok {
						s.Block.Name, _ = b["name"].(string)
						s.Block.States, _ = b["states"].(map[string]any)
					}
					out = append(out, s)
				}
				return out
			}
			e.Input, e.Output = stacks("input"), stacks("output")
			out = append(out, e)
		}
		return out
	}

	numbered := regexp.MustCompile(`^(minecraft:[a-z_]+):\d+$`)
	add := func(e entry, shaped bool) {
		if e.Block != "crafting_table" && e.Block != "stonecutter" || len(e.Output) != 1 {
			return
		}
		// Dyes also go by what they were made of long ago, which would only make the list longer.
		for _, i := range e.Input {
			if i.Meta == 32767 && slices.Contains([]string{"minecraft:ink_sac", "minecraft:bone_meal", "minecraft:cocoa_beans", "minecraft:lapis_lazuli"}, i.Name) {
				return
			}
		}
		lost := false
		var inputs []recipe.Item
		for _, i := range e.Input {
			if m := numbered.FindStringSubmatch(i.Name); m != nil {
				i.Name, lost = m[1], true
			}
			switch {
			case i.Tag != "":
				inputs = append(inputs, recipe.NewItemTag(i.Tag, int(i.Count)))
			case i.Name == "" || i.Count == 0:
				inputs = append(inputs, item.Stack{})
			default:
				it, ok := world.ItemByName(i.Name, int16(i.Meta))
				if !ok {
					return
				}
				s := item.NewStack(it, int(i.Count))
				if i.Meta == 32767 {
					s = s.WithValue("variants", true)
				}
				inputs = append(inputs, s)
			}
		}
		if !lost {
			return
		}
		o := e.Output[0]
		it, ok := world.ItemByName(o.Name, int16(o.Meta))
		if b, known := world.BlockByName(o.Block.Name, o.Block.States); known {
			if i, is := b.(world.Item); is {
				it, ok = i, true
			}
		}
		if !ok {
			return
		}
		out := item.NewStack(it, int(o.Count))
		if shaped {
			recipe.Register(recipe.NewShaped(inputs, out, recipe.NewShape(int(e.Width), int(e.Height)), e.Block))
		} else {
			recipe.Register(recipe.NewShapeless(inputs, out, e.Block))
		}
	}
	for _, e := range list("shaped") {
		add(e, true)
	}
	for _, e := range list("shapeless") {
		add(e, false)
	}
}
