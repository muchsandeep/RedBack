package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// How creatures think. Keep these in step with src/life.blood.
const (
	passive uint8 = iota
	melee
	neutral // Only fights back.
	archer
	creeper
	hopper
	swimmer
	blaze
	ghast
	bat
	guard
	witch
)

const (
	monster uint8 = iota
	creature
	ambient
	water
	other
)

const (
	burns     uint16 = 1 << iota // In daylight.
	fireproof                    // Neither fire nor lava hurt.
	swims
	flies
	climbs
	breeds
	laysEggs
	teleports
	wool
	hatesWater
	light // Falls do not hurt.
	pack  // Its kind helps when one is hit.
)

type mob struct {
	name, java                           string // Its name in Bedrock and in Java.
	category, mind                       uint8
	width, height, health, speed, damage float32 // The speed is in blocks per tick, when it is in a hurry.
	xpMin, xpMax                         uint8
	flags                                uint16
	holds                                string
	food                                 []string
}

var mobs = []mob{
	{"zombie", "zombie", monster, melee, 0.6, 1.9, 20, 0.13, 3, 5, 5, burns, "", nil},
	{"husk", "husk", monster, melee, 0.6, 1.9, 20, 0.13, 3, 5, 5, 0, "", nil},
	{"drowned", "drowned", monster, melee, 0.6, 1.9, 20, 0.13, 3, 5, 5, burns | swims, "", nil},
	{"zombie_villager_v2", "zombie_villager", monster, melee, 0.6, 1.9, 20, 0.13, 3, 5, 5, burns, "", nil},
	{"skeleton", "skeleton", monster, archer, 0.6, 1.9, 20, 0.13, 3, 5, 5, burns, "bow", nil},
	{"stray", "stray", monster, archer, 0.6, 1.9, 20, 0.13, 3, 5, 5, burns, "bow", nil},
	{"bogged", "bogged", monster, archer, 0.6, 1.9, 16, 0.13, 3, 5, 5, burns, "bow", nil},
	{"parched", "parched", monster, archer, 0.6, 1.9, 16, 0.13, 3, 5, 5, 0, "bow", nil},
	{"creeper", "creeper", monster, creeper, 0.6, 1.8, 20, 0.12, 0, 5, 5, 0, "", nil},
	{"spider", "spider", monster, melee, 1.4, 0.9, 16, 0.16, 2, 5, 5, climbs, "", nil},
	{"cave_spider", "cave_spider", monster, melee, 0.7, 0.5, 12, 0.16, 2, 5, 5, climbs, "", nil},
	{"enderman", "enderman", monster, neutral, 0.6, 2.9, 40, 0.2, 7, 5, 5, teleports | hatesWater, "", nil},
	{"witch", "witch", monster, witch, 0.6, 1.9, 26, 0.11, 6, 5, 5, 0, "", nil},
	{"slime", "slime", monster, hopper, 2.04, 2.04, 16, 0.2, 4, 4, 4, 0, "", nil},
	{"magma_cube", "magma_cube", monster, hopper, 2.04, 2.04, 16, 0.2, 6, 4, 4, fireproof | light, "", nil},
	{"silverfish", "silverfish", monster, melee, 0.4, 0.3, 8, 0.13, 1, 5, 5, pack, "", nil},
	{"endermite", "endermite", monster, melee, 0.4, 0.3, 8, 0.13, 2, 3, 3, 0, "", nil},
	{"zombie_pigman", "zombified_piglin", monster, neutral, 0.6, 1.9, 20, 0.16, 5, 5, 5, fireproof | pack, "golden_sword", nil},
	{"piglin", "piglin", monster, melee, 0.6, 1.9, 16, 0.15, 5, 5, 5, 0, "golden_sword", nil},
	{"piglin_brute", "piglin_brute", monster, melee, 0.6, 1.9, 50, 0.15, 13, 20, 20, 0, "golden_axe", nil},
	{"hoglin", "hoglin", monster, melee, 1.4, 1.4, 40, 0.15, 6, 5, 5, 0, "", nil},
	{"zoglin", "zoglin", monster, melee, 1.4, 1.4, 40, 0.15, 6, 5, 5, fireproof, "", nil},
	{"blaze", "blaze", monster, blaze, 0.6, 1.8, 20, 0.12, 5, 10, 10, fireproof | flies | light | hatesWater, "", nil},
	{"ghast", "ghast", monster, ghast, 4, 4, 10, 0.1, 6, 5, 5, fireproof | flies | light, "", nil},
	{"wither_skeleton", "wither_skeleton", monster, melee, 0.7, 2.4, 20, 0.14, 8, 5, 5, fireproof, "stone_sword", nil},
	{"guardian", "guardian", monster, swimmer, 0.85, 0.85, 30, 0.1, 5, 10, 10, swims, "", nil},
	{"elder_guardian", "elder_guardian", monster, swimmer, 1.99, 1.99, 80, 0.06, 5, 10, 10, swims, "", nil},
	{"vindicator", "vindicator", monster, melee, 0.6, 1.9, 24, 0.15, 13, 5, 5, 0, "iron_axe", nil},
	{"evocation_illager", "evoker", monster, melee, 0.6, 1.9, 24, 0.12, 6, 10, 10, 0, "", nil},
	{"pillager", "pillager", monster, archer, 0.6, 1.9, 24, 0.13, 4, 5, 5, 0, "crossbow", nil},
	{"shulker", "shulker", monster, neutral, 1, 1, 30, 0, 4, 5, 5, light, "", nil},

	{"cow", "cow", creature, passive, 0.9, 1.3, 10, 0.17, 0, 1, 3, breeds, "", []string{"wheat"}},
	{"mooshroom", "mooshroom", creature, passive, 0.9, 1.3, 10, 0.17, 0, 1, 3, breeds, "", []string{"wheat"}},
	{"pig", "pig", creature, passive, 0.9, 0.9, 10, 0.17, 0, 1, 3, breeds, "", []string{"carrot", "potato", "beetroot"}},
	{"sheep", "sheep", creature, passive, 0.9, 1.3, 8, 0.17, 0, 1, 3, breeds | wool, "", []string{"wheat"}},
	{"chicken", "chicken", creature, passive, 0.6, 0.8, 4, 0.17, 0, 1, 3, breeds | laysEggs | light, "", []string{"wheat_seeds", "melon_seeds", "pumpkin_seeds"}},
	{"rabbit", "rabbit", creature, passive, 0.4, 0.5, 3, 0.2, 0, 1, 3, breeds, "", []string{"carrot", "golden_carrot", "dandelion"}},
	{"horse", "horse", creature, passive, 1.4, 1.6, 22, 0.2, 0, 1, 3, breeds, "", []string{"golden_carrot", "golden_apple"}},
	{"donkey", "donkey", creature, passive, 1.4, 1.6, 22, 0.17, 0, 1, 3, breeds, "", []string{"golden_carrot", "golden_apple"}},
	{"llama", "llama", creature, passive, 0.9, 1.87, 22, 0.17, 0, 1, 3, breeds, "", []string{"hay_block"}},
	{"goat", "goat", creature, passive, 0.9, 1.3, 10, 0.17, 0, 1, 3, breeds, "", []string{"wheat"}},
	{"camel", "camel", creature, passive, 1.7, 2.375, 32, 0.1, 0, 1, 3, breeds, "", []string{"cactus"}},
	{"armadillo", "armadillo", creature, passive, 0.7, 0.65, 12, 0.12, 0, 1, 3, breeds, "", []string{"spider_eye"}},
	{"frog", "frog", creature, passive, 0.5, 0.5, 10, 0.15, 0, 1, 3, breeds | swims, "", []string{"slime_ball"}},
	{"turtle", "turtle", creature, passive, 1.2, 0.4, 30, 0.06, 0, 1, 3, breeds | swims, "", []string{"seagrass"}},
	{"fox", "fox", creature, passive, 0.6, 0.7, 10, 0.2, 0, 1, 3, breeds, "", []string{"sweet_berries", "glow_berries"}},
	{"wolf", "wolf", creature, neutral, 0.6, 0.8, 8, 0.2, 3, 1, 3, breeds | pack, "", []string{"beef", "chicken", "mutton"}},
	{"ocelot", "ocelot", creature, passive, 0.6, 0.7, 10, 0.2, 0, 1, 3, breeds, "", []string{"cod", "salmon"}},
	{"cat", "cat", creature, passive, 0.6, 0.7, 10, 0.17, 0, 1, 3, breeds, "", []string{"cod", "salmon"}},
	{"panda", "panda", creature, neutral, 1.7, 1.5, 20, 0.1, 6, 1, 3, breeds, "", []string{"bamboo"}},
	{"polar_bear", "polar_bear", creature, neutral, 1.3, 1.4, 30, 0.17, 6, 1, 3, 0, "", nil},
	{"parrot", "parrot", creature, bat, 0.5, 1, 6, 0.1, 0, 1, 3, flies | light, "", nil},
	{"strider", "strider", creature, passive, 0.9, 1.7, 20, 0.1, 0, 1, 2, breeds | fireproof | hatesWater, "", []string{"warped_fungus"}},

	{"bat", "bat", ambient, bat, 0.5, 0.9, 6, 0.1, 0, 0, 0, flies | light, "", nil},
	{"squid", "squid", water, swimmer, 0.95, 0.95, 10, 0.06, 0, 1, 3, swims, "", nil},
	{"glow_squid", "glow_squid", water, swimmer, 0.95, 0.95, 10, 0.06, 0, 1, 3, swims, "", nil},
	{"dolphin", "dolphin", water, swimmer, 0.9, 0.6, 10, 0.15, 0, 0, 0, swims, "", nil},
	{"axolotl", "axolotl", water, swimmer, 0.75, 0.42, 14, 0.08, 0, 1, 3, swims, "", nil},
	{"cod", "cod", water, swimmer, 0.6, 0.3, 3, 0.08, 0, 1, 3, swims, "", nil},
	{"salmon", "salmon", water, swimmer, 0.5, 0.5, 3, 0.1, 0, 1, 3, swims, "", nil},
	{"pufferfish", "pufferfish", water, swimmer, 0.8, 0.8, 3, 0.06, 0, 1, 3, swims, "", nil},
	{"tropicalfish", "tropical_fish", water, swimmer, 0.4, 0.4, 3, 0.08, 0, 1, 3, swims, "", nil},

	{"villager_v2", "villager", other, passive, 0.6, 1.9, 20, 0.12, 0, 0, 0, 0, "", nil},
	{"wandering_trader", "wandering_trader", other, passive, 0.6, 1.9, 20, 0.12, 0, 0, 0, 0, "", nil},
	{"iron_golem", "iron_golem", other, guard, 1.4, 2.9, 100, 0.12, 15, 0, 0, light, "", nil},
	{"allay", "allay", other, bat, 0.35, 0.6, 20, 0.1, 0, 0, 0, flies | light, "", nil},
}

type drop struct {
	item, cooked            string
	min, max, chance, flags uint8 // The flag 1: only when a player killed it.
}

// lootOf reads what a creature drops. What needs more than a kill, such as music discs, is left out.
func lootOf(java string, m mob) (out []drop) {
	raw, err := os.ReadFile(filepath.Join(java, "loot_table/entities", m.java+".json"))
	if err != nil {
		return nil
	}
	type condition struct {
		Condition string
		Chance    any     `json:"unenchanted_chance"`
		Plain     float64 `json:"chance"`
	}
	type entry struct {
		Type, Name string
		Weight     int
		Functions  []struct {
			Function string
			Count    any
		}
		Conditions []condition
	}
	var table struct {
		Pools []struct {
			Rolls      any
			Entries    []entry
			Conditions []condition
		}
	}
	check(json.Unmarshal(raw, &table))
	number := func(v any) (low, high float64) {
		switch v := v.(type) {
		case float64:
			return v, v
		case map[string]any:
			low, _ = v["min"].(float64)
			high, _ = v["max"].(float64)
		}
		return
	}
	apply := func(d *drop, chance *float64, list []condition) bool {
		for _, c := range list {
			switch short(c.Condition) {
			case "killed_by_player":
				d.flags |= 1
			case "random_chance_with_enchanted_bonus":
				v, _ := c.Chance.(float64)
				*chance *= v
			case "random_chance":
				*chance *= c.Plain
			default:
				return false
			}
		}
		return true
	}
	for _, p := range table.Pools {
		base, chance := drop{}, 1.0
		if !apply(&base, &chance, p.Conditions) && m.java != "slime" && m.java != "magma_cube" {
			continue
		}
		weights := 0
		for _, e := range p.Entries {
			weights += max(e.Weight, 1)
		}
		_, rolls := number(p.Rolls)
		for _, e := range p.Entries {
			if short(e.Type) != "item" {
				continue
			}
			d, c := base, chance*float64(max(e.Weight, 1))/float64(weights)*max(rolls, 1)
			d.item, d.min, d.max = short(e.Name), 1, 1
			if !apply(&d, &c, e.Conditions) && !(m.java == "slime" && len(out) == 0) {
				continue
			}
			for _, f := range e.Functions {
				switch short(f.Function) {
				case "set_count":
					low, high := number(f.Count)
					d.min, d.max = uint8(max(low, 0)), uint8(max(high, 0))
				case "furnace_smelt":
					d.cooked = "cooked_" + d.item
					if d.item == "potato" {
						d.cooked = "baked_potato"
					}
				}
			}
			d.chance = uint8(max(1, min(255, c*255)))
			out = append(out, d)
		}
	}
	return out
}
