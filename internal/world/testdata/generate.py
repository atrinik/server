"""Write the made-up world of the tests, which has no game content in it.

    python3 internal/world/testdata/generate.py DIRECTORY/town
    tilewright compile DIRECTORY/town DIRECTORY/pack
    cp DIRECTORY/pack/*.twpack internal/world/testdata/town.twpack

With `creatures` after the directory it writes the same world with creatures in
it, for `creatures.twpack`, and with `items` the same with items, chests and
treasure lists, for `items.twpack`. With `creatures items fights` it has both, and
all that a fight needs, for `fights.twpack`. With `talks` after these three there
are people to talk to, and quests, for `talks.twpack`. With `shots` after these four
there are bows, wands and spells, for `shots.twpack`. With `looks` after these five
others see what somebody wears, for `looks.twpack`. With `triggers` after the first
four something happens to whoever gets to a place, uses an item or picks one up, for
`triggers.twpack`. With `dyes` after the six of `looks.twpack` there are pots of dye, and
somebody who makes them and washes, for `dyes.twpack`. With `choices` after these seven
there is a list of what players can choose for their looks, and a barber, for `choices.twpack`. With `weather` after `creatures`
there are a calendar, climates and areas, and a creature of the night, for `weather.twpack`.
With `weather` after the five of `shots.twpack` the field in the east is in the mountains, with
each kind of ground, a hut, fires, and an island beyond where the weather does nothing, for `winter.twpack`.
With `younger` after the five of `shots.twpack` there are a child and a teen who are made just like a rat that
bites, and a grown one, for `younger.twpack`.
With `jewels` after the six of `looks.twpack` there is jewellery, and somebody who sells it and
pierces, for `jewels.twpack`.

`tilewright` is the command of a tilewright-world release; 0.41.0 wrote the
pack. Players start at tile 36,1651 of `overworld`, as rules.json says.
Everything lies in chunk 1,51 and its neighbours:

- A meadow with a pond, a hut with a door, a tree and a ladder into the cellar.
- South of the start a wall with a door, a locked door, a closed gate, an open
  gate, and a barrier that wants a key.
- East of the start a pad that takes along whoever steps on it, and a hidden one
  that leads into the hidden room.
- A ledge that is too high to climb, and a slope beside it.
- The cellar, on level -1. What looks like its eastern wall lets people pass:
  behind it is a hidden room, of which a part is in chunk 2,51, where the level
  has nothing else. In the room is a door. A barrier in the wall's next tile must
  not be told of. A corridor leads round to a tree that stands beside the room:
  nobody can pass it, but one can look past it, and squeeze into its corner.
- A pad that leads into the hut's wall, and so does nothing.
- A field five chunks further east, out of a player's reach.
- `hall`, another plane, which a second ladder and the pad lead to. Whoever
  arrives by the pad stands on the one that leads back.
"""

import json
import pathlib
import sys

SIZE = 32
CX, CY = 1, 51

FIXED = {"cannot_be_picked_up": True}
DEFINITIONS = {
    # Every field that the rules name must be somewhere.
    "thing": {"layer": "item", "kind": "misc", "is_invisible": False, "is_secret": False,
              "is_hidden_from_players": False, "blocks_movement": False, "blocks_view": False, "is_roof": False,
              "is_drawn_double": False, "is_animated": False, "shows_only_from_its_side": False, "animation": "NONE",
              "animation_step_seconds": 1.5, "offset_x": 0, "rotation_degrees": 0, "scale": 100,
              "light": {"strength": 0, "color": "ffffff"}, "direction": "none", "has_directions": True,
              "part": {"shape": 1, "number": 1}, "terrain": ["ground"], **FIXED},
    "grass": {"layer": "floor", "kind": "floor", "image": "grass.111", "terrain": ["ground"], **FIXED},
    "stone": {"layer": "floor", "kind": "floor", "image": "stone.111", "terrain": ["ground"], **FIXED},
    "water": {"layer": "floor", "kind": "floor", "image": "water.111", "terrain": ["water"], **FIXED},
    "planks": {"layer": "item", "kind": "floor", "image": "planks.111", "terrain": ["ground"], **FIXED},
    "wall": {"layer": "wall", "kind": "wall", "image": "wall.111", "blocks_movement": True, "blocks_view": True, **FIXED},
    "false_wall": {"base": "wall", "layer": "wall", "blocks_movement": False},
    "door": {"layer": "wall", "kind": "door", "image": "door.111", "blocks_view": True,
             "door": {"stays_open_seconds": 0.5}, **FIXED},
    "locked": {"base": "door", "layer": "wall", "key": "nobody has it", "door": {"stays_open_seconds": 0.5}},
    "closed_gate": {"layer": "wall", "kind": "gate", "image": "gate.111", "blocks_movement": True, "blocks_view": True, **FIXED},
    "open_gate": {"base": "closed_gate", "layer": "wall", "blocks_movement": False, "blocks_view": False},
    "barrier": {"layer": "sys", "kind": "inventory_check", "is_hidden_from_players": True,
                "inventory_check": {"must_have_item": True, "blocks_passage": True}},
    # Its own group changes only what it holds.
    "open_barrier": {"base": "barrier", "layer": "sys", "inventory_check": {"must_have_item": False}},
    "pad": {"layer": "item", "kind": "exit", "image": "pad.111", "works_when_walked_on": True, **FIXED},
    "hidden_pad": {"base": "pad", "layer": "sys", "is_hidden_from_players": True},
    "tree": {"layer": "wall", "kind": "misc", "image": "tree.111", "blocks_movement": True, **FIXED},
    "ladder": {"layer": "item", "kind": "exit", "image": "ladder.111", **FIXED},
    "trap": {"layer": "item", "kind": "trap", "image": "secret_trap.111", **FIXED},
    "treasure": {"layer": "item", "kind": "misc", "image": "secret_treasure.111", **FIXED},
    # What players can look like. They lie nowhere.
    "human_male": {"layer": "living", "kind": "player", "race": "human", "is_male": True, "image": "human.111",
                   "is_animated": True, "animation": "human_male", **FIXED},
    "dwarf_female": {"base": "human_male", "layer": "living", "race": "dwarf", "is_male": False, "is_female": True,
                     "image": "dwarf.111", "is_animated": False},
}

# The top left corner of each picture is that of chunk 1,51; the start is @.
MEADOW = """
................................................................
................................................................
..........#####.................................................
..........#___#.................................................
..........#___D.....................~~~~........................
..........#___#.....................~~~~........................
..........#####.................................................
................................................................
.......T........................................................
................................................................
....................=-..........................................
....................=-..........................................
....................=-..........................................
....................==..........................................
................................................................
................................................................
................................................................
................................................................
................................................................
....@...........A.....!.........................................
................................................................
................................................................
.###D#L#G#O#B#b##.....S.........................................
................................................................
................................................................
................................................................
......v...^..*..................................................
................................................................
................................................................
......................t.........................................
................................................................
................................................................
"""
CELLAR = "\n" * 24 + """
                      ##############
                      #,,,,,##,,,d,#
                      #,,,,,%%,,,$,#
                      #,,,,,&#,,,,,#
                      #####,#,Y#####
                          #,,,,#
                          ######
"""
FIELD = "\n" + "\n".join(["." * SIZE] * SIZE)
HALL = "\n" + "\n".join(["," * 8] * 5 + [",,,,,a,,"] + ["," * 8] * 2)

# One thing of each kind that is shown for each reason why it must not be. If a
# rule forgets a reason, a picture with "secret" in its name gets into a piece.
SECRETS = []
for kind in ("floor", "misc", "door", "gate"):
    for reason, value in (("is_invisible", True), ("is_secret", True), ("is_hidden_from_players", True),
                          ("cannot_be_picked_up", False)):
        for animated in (False, True):
            name = f"{kind}_{reason}{'_animated' if animated else ''}"
            SECRETS.append(name)
            DEFINITIONS[name] = {"layer": "item", "kind": kind, "image": f"secret_{name}", "is_animated": animated,
                                 "cannot_be_picked_up": True, reason: value}

# The mountains of `winter.twpack`. The first four columns are a path, a road, old snow and
# water. A fire burns in the meadow, and one in the hut.
HUT = {20: "#######", 23: "#____F#", 26: "#######"}
WINTER = "\n" + "\n".join(
    "psiw......" + ("...f" if row == 10 else "....") + "......" + (HUT.get(row, "#_____#") if 20 <= row <= 26 else "D......" if row == 30 else ".......") + "." * 5
    + "." * SIZE for row in range(SIZE))

LEGEND = {
    ".": ("grass",), "@": ("grass",), ",": ("stone",), "#": ("stone", "wall"), "%": ("stone", "false_wall"),
    "_": ("grass", "planks"), "D": ("grass", "door"), "~": ("water",), "T": ("grass", "tree"),
    "Y": ("stone", "tree"), "*": ("grass", "thing"), "t": ("grass", "trap"), "$": ("stone", "treasure"), "d": ("stone", "door"),
    "&": ("stone", "false_wall", "barrier"), "S": ("grass", "pad"), "v": ("grass", "ladder"), "^": ("grass", "ladder"),
    "L": ("grass", "locked"), "G": ("grass", "closed_gate"), "O": ("grass", "open_gate"), "B": ("grass", "barrier"),
    "b": ("grass", "open_barrier"), "A": ("grass", "pad"), "a": ("stone", "pad"), "!": ("grass", "hidden_pad"),
    "=": ("grass",), "-": ("grass",),
}
HEIGHTS = {"=": 20, "-": 10}
PORTALS = {
    "v": {"layer": -1, "at": [CX * SIZE + 24, CY * SIZE + 26]},
    "^": {"plane": "hall", "layer": 0, "at": [CX * SIZE + 2, CY * SIZE + 2]},
    "A": {"plane": "hall", "layer": 0, "at": [CX * SIZE + 5, CY * SIZE + 5]},
    "a": {"plane": "overworld", "layer": 0, "at": [CX * SIZE + 20, CY * SIZE + 19]},
    "S": {"layer": 0, "at": [CX * SIZE + 10, CY * SIZE + 2]},
    "!": {"layer": -1, "at": [CX * SIZE + 31, CY * SIZE + 26]},
}
NAMES = {"grass": "g", "stone": "s", "water": "w"}


# What the definitions of creatures have in common, and what is different.
CREATURE = {"layer": "living", "kind": "spawned_monster", "is_animated": True, "direction": "south", "level": 1,
            "can_move_on": ["ground"], "monster": {"is_creature": True, "base_actions_per_second": 0.424, "sight_range": 3},
            "faction": {"name": "beasts"}, **FIXED}
CREATURES = {
    "rat": {"name": "big rat", "image": "rat.111", "animation": "rat"},
    "wasp": {"name": "giant wasp", "image": "wasp.111", "animation": "wasp",
             "monster": {"is_creature": True, "base_actions_per_second": 0.8, "sight_range": 4, "wanders": True, "wander_distance_x": 4,
                         "wander_distance_y": 2, "attacks_only_when_provoked": True}},
    "guard": {"name": "guard", "image": "guard.111", "animation": "guard", "is_animated": False, "level": 60,
              "monster": {"is_creature": True, "base_actions_per_second": 0.48, "sight_range": 6, "stands_still": True,
                          "behavior": ["opens_doors", "uses_exits"]}, "faction": {"name": "guards"}},
    # Nobody may ever hear of these.
    "ghost": {"name": "secret ghost", "image": "secret_ghost.111", "is_invisible": True},
    "leaf": {"name": "secret leaf", "image": "secret_leaf.111", "monster": {"is_creature": False}},
    "dragon": {"name": "secret dragon", "image": "secret_dragon.111", "part": {"shape": 3, "number": 0}},
}
FACTIONS = {
    "beasts": {"hostile_up_to_reputation": 1000, "parents": []},
    "pack": {"hostile_up_to_reputation": -500, "parents": [{"faction": "beasts"}]},
    "town": {"parents": []},
    "guards": {"hostile_up_to_reputation": -500, "parents": [{"faction": "town"}]},
}
SPAWN = {"tries_per_second": 0.05, "chance_one_in": 8, "first_try_is_certain": True}


def spawn(x, y, *creatures, **fields):
    """A spawn point at a tile of chunk 1,51, with definitions and what each changes."""
    return {"at": [x - CX * SIZE, y - CY * SIZE], "proto": "spawn_point", "fields": {"spawn": SPAWN | fields},
            "inventory": [{"proto": proto, "fields": changes} for proto, changes in creatures]}


SPAWNS = {
    0: [
        spawn(40, 1651, ("rat", {})),
        spawn(50, 1651, ("wasp", {"spawn": {"level_color": "red"}}), ("rat", {"spawn": {"weight": 3}, "faction": {"name": "pack"}})),
        spawn(44, 1636, ("guard", {})),
        spawn(33, 1633, ("ghost", {}), ("leaf", {}), ("dragon", {})),
        spawn(35, 1633, ("rat", {"monster": {"never_attacks": True}}), tries_per_second=0.0),
    ],
    -1: [
        spawn(57, 1657, ("rat", {"spawn": {"level_color": "green"}}), chance_one_in=0, first_try_is_certain=False),
        spawn(62, 1658, ("rat", {"level": 5, "spawn": {"level_color": "green"}})),
    ],
}


# What can be carried. Whatever is not identified must give nothing away, so all
# that would do so has "secret" in its name.
ITEM = {"layer": "item", "weight_kg": 1.0}
ITEMS = {
    "coppercoin": {"kind": "money", "name": "copper coin", "plural_name": "copper coins", "image": "copper.111", "price": 1, "weight_kg": 0.01},
    "goldcoin": {"kind": "money", "name": "gold coin", "plural_name": "gold coins", "image": "gold.111", "price": 10000, "weight_kg": 0.01},
    "apple": {"kind": "food", "group": "food", "name": "apple", "plural_name": "apples", "image": "apple.111", "is_identified": True,
              "weight_kg": 0.1, "price": 3, "food": {"nutrition": 5}},
    "stone_block": {"kind": "misc", "group": "materials", "name": "block of stone", "plural_name": "blocks of stone", "image": "block.111",
                    "is_identified": True, "weight_kg": 10.0},
    "sword": {"kind": "weapon", "group": "weapons", "name": "sword", "plural_name": "swords", "image": "sword.111", "weight_kg": 2.0,
              "price": 100, "material": "steel", "weapon": {"damage": 7}, "text": "Its secret."},
    "great_axe": {"kind": "weapon", "group": "weapons", "name": "great axe", "image": "axe.111", "is_identified": True, "weight_kg": 4.0,
                  "weapon": {"damage": 12, "is_two_handed": True}},
    "arrow": {"kind": "ammunition", "group": "weapons", "name": "arrow", "plural_name": "arrows", "image": "arrow.111",
              "is_identified": True, "weight_kg": 0.05},
    "buckler": {"kind": "shield", "group": "clothing", "name": "buckler", "plural_name": "bucklers", "image": "buckler.111",
                "is_identified": True},
    "helmet": {"kind": "helmet", "group": "clothing", "name": "helmet", "plural_name": "helmets", "image": "helmet.111",
               "requires": {"level": 1}},
    "crown": {"kind": "helmet", "group": "clothing", "name": "crown", "image": "crown.111", "is_identified": True, "requires": {"level": 20}},
    "ring": {"kind": "ring", "group": "jewellery", "name": "ring", "plural_name": "rings", "image": "ring.111", "is_identified": True,
             "is_magical": True, "weight_kg": 0.01, "bonus": {"strength": 1}},
    "secret_ring": {"kind": "ring", "group": "jewellery", "name": "secret band", "title": "of secrets", "image": "secret_band.111",
                    "base": "ring", "is_identified": False, "price": 5000,
                    "artifact": {"weight": 1, "replaces_item": True, "is_random": False}},
    "secret_blade": {"kind": "weapon", "group": "weapons", "base": "sword", "title": "of secret flames", "price": 9999, "is_magical": True,
                     "weapon": {"damage_increase": 3}, "attack": {"fire": 20}, "artifact": {"weight": 1}},
    "lamp": {"kind": "lamp", "group": "tools", "name": "lamp", "plural_name": "lamps", "image": "lamp.111", "is_identified": True,
             "refill_type": "oil", "light": {"strength": 0, "strength_when_lit": 4, "burns_out": True, "fuel": 100, "fuel_capacity": 200,
                                             "fuel_per_second": 1.0, "becomes_when_burnt_out": "burnt_lamp"}},
    "burnt_lamp": {"kind": "misc", "group": "materials", "name": "burnt lamp", "plural_name": "burnt lamps", "image": "burnt.111",
                   "is_identified": True},
    "oil": {"kind": "lamp_fuel", "group": "tools", "name": "oil", "image": "oil.111", "is_identified": True, "refill_type": "oil",
            "refill_amount": 150},
    "letter": {"kind": "book", "group": "books", "name": "letter", "plural_name": "letters", "image": "letter.111", "is_identified": True,
               "text": "Dear reader. " * 400},
    "sack": {"kind": "container", "group": "materials", "name": "sack", "plural_name": "sacks", "image": "sack.111", "is_identified": True,
             "bag": {"weight_percent": 50}},
    "quiver": {"kind": "container", "group": "materials", "name": "quiver", "plural_name": "quivers", "image": "quiver.111",
               "is_identified": True, "bag": {"weight_percent": 80, "only_for": "weapons"}},
    "iron_key": {"kind": "key", "group": "keys", "name": "iron key", "image": "key.111", "is_identified": True, "key": "iron"},
    "token": {"kind": "misc", "group": "materials", "name": "token", "image": "token.111", "is_identified": True, "is_quest_item": True},
    "bond": {"kind": "misc", "group": "materials", "name": "bond", "image": "bond.111", "is_identified": True, "cannot_be_dropped": True},
    "riches": {"kind": "wealth", "price": 100, "image": "riches.111", "is_invisible": True},
    "needle": {"kind": "trap", "image": "secret_needle.111", "is_invisible": True},
    "chest": {"kind": "container", "name": "chest", "image": "chest.111", **FIXED},
    "remains": {"kind": "container", "name": "remains", "image": "remains.111", "container": {"kind": "corpse"}, **FIXED},
    "hoard": {"kind": "treasure", "image": "secret_hoard.111", "is_invisible": True},
    "alarm": {"kind": "event", "image": "secret_alarm.111", "is_invisible": True},
}
LISTS = {
    "start": {"picks_one": False, "entries": [{"item": "helmet"}, {"item": "apple", "count_up_to": 1}, {"item": "sack"}]},
    "hoard": {"picks_one": False, "entries": [{"item": "sword", "artifact_chance_percent": 95}, {"item": "riches"}, {"list": "fruit"}]},
    "fruit": {"picks_one": True, "entries": [{"item": "apple", "count_up_to": 3}]},
    "trapped": {"picks_one": False, "entries": [{"item": "needle"}, {"item": "goldcoin"}]},
}


def lies(x, y, proto, inside=(), **fields):
    """An object at a tile of chunk 1,51, with what is in it."""
    return {"at": [x - CX * SIZE, y - CY * SIZE], "proto": proto, "fields": fields,
            "inventory": [{"proto": name, "fields": changes} for name, changes in inside]}


LYING = {
    0: [
        lies(37, 1651, "apple", count=3),
        lies(38, 1652, "secret_ring"),
        lies(39, 1652, "goldcoin", count=2),
        lies(35, 1651, "chest", [("sword", {"count": 1}), ("apple", {"count": 2}), ("coppercoin", {"count": 7})]),
        lies(35, 1650, "chest", [("great_axe", {}), ("apple", {"cannot_be_picked_up": True})], key="iron"),
        lies(36, 1650, "chest", [("hoard", {"treasure": {"list": "trapped"}})]),
        lies(37, 1650, "chest", [("hoard", {"treasure": {"list": "hoard"}})]),
        lies(35, 1652, "chest", [("alarm", {}), ("apple", {})]),
        lies(36, 1652, "remains", container={"kind": "corpse", "max_weight_kg": 2.0}),
        lies(37, 1652, "secret_ring", is_unpaid=True),
        lies(45, 1656, "apple"),  # south of the wall
    ],
    -1: [lies(63, 1658, "apple"), lies(60, 1658, "apple")],  # one in the hidden room, one in its secret door
}


# What a fight needs besides.
FIGHTS = {
    "human_male": {"strength": 13, "dexterity": 13, "constitution": 13, "intelligence": 13, "power": 13, "max_health": 8, "max_mana": 4,
                   "hit_bonus": 2, "hit_range": 20, "armor_class": 0},
    "dwarf_female": {"strength": 15, "dexterity": 11, "constitution": 14},
    "rat": {"race": "rat", "max_health": 5.5, "damage": 4.5, "hit_bonus": 1, "hit_range": 20, "armor_class": 10, "experience": 102,
            "loot": "rat", "attack": {"cleave": 80}, "protection": {"cold": 25},
            "monster": {"is_creature": True, "base_actions_per_second": 0.424, "sight_range": 3, "attacks_per_second": 0.25, "leaves_corpse": True}},
    "wasp": {"race": "insect", "max_health": 5.0, "damage": 4.0, "armor_class": 8, "experience": 90, "attack": {"pierce": 50, "poison": 50},
             "monster": {"is_creature": True, "base_actions_per_second": 0.8, "sight_range": 4, "attacks_only_when_provoked": True,
                         "attacks_per_second": 0.5, "leaves_corpse": True, "health_per_six_actions": 15}},
    "guard": {"race": "human", "max_health": 10.0, "damage": 10.0},
    "corpse_default": {"layer": "item", "kind": "container", "name": "corpse", "image": "corpse.111", "container": {"kind": "corpse"}, **FIXED},
    "corpse_rat": {"layer": "item", "kind": "container", "name": "dead rat", "image": "corpse_rat.111",
                   "container": {"kind": "corpse", "only_holds": "rat"}, **FIXED},
    "poisoning": {"layer": "item", "kind": "poisoning", "name": "poison", "image": "poisoning.111"},
    "secret_drop": {"layer": "sys", "kind": "random_drop", "image": "secret_drop.111", "is_invisible": True, "drop": {"chance_one_in": 4}},
    "skill_unarmed": {"layer": "item", "kind": "skill", "name": "unarmed", "image": "icon_unarmed.111", "attack": {"impact": 100},
                      "skill": {"attack_delay_seconds": 1.0}},
    "skill_slash_weapons": {"layer": "item", "kind": "skill", "name": "slash weapons", "image": "icon_slash.111"},
    "skill_find_traps": {"layer": "item", "kind": "skill", "name": "find traps", "image": "icon_find.111"},
    "skill_literacy": {"layer": "item", "kind": "skill", "name": "literacy", "image": "icon_literacy.111",
                       "skill": {"is_ignored_for_character_level": True}},
    "sword": {"attack": {"slash": 100}, "requires": {"skill": "skill_slash_weapons"},
              "weapon": {"damage": 7, "hit_bonus": 4, "attack_delay_seconds": 2.0}},
    "buckler": {"bonus": {"armor_class": 2, "block": 20}, "protection": {"cleave": 50}},
    "needle": {"trap": {"damage": 4}, "attack": {"poison": 100}},
}
RAT_LOOT = {"picks_one": False, "entries": [{"item": "coppercoin", "count_up_to": 1}, {"item": "apple", "count_up_to": 1}]}
# The colours are those of Atrinik; the experience is rounder.
LEVELS = [{"level": level, "experience": 0 if level == 1 else 1000 * 2 ** (level - 1), "green": level - 2, "blue": level - 1, "yellow": level,
           "orange": level + 1, "red": level + 2, "purple": level + 3} for level in range(1, 21)]


# People to talk to, and quests.
PERSON = {"race": "human", "max_health": 10.0, "damage": 3.0, "level": 5, "faction": {"name": "town"},
          "monster": {"is_creature": True, "base_actions_per_second": 0.48, "sight_range": 3, "stands_still": True}}
TALKS = {
    "old_woman": CREATURE | PERSON | {"name": "old woman", "image": "woman.111", "is_animated": False},
    "ferryman": CREATURE | PERSON | {"name": "ferryman", "image": "ferryman.111", "is_animated": False},
    "pedlar": CREATURE | PERSON | {"name": "pedlar", "image": "pedlar.111", "is_animated": False, "monster": {
        "is_creature": True, "base_actions_per_second": 5.0, "sight_range": 3, "wanders": True, "wander_distance_x": 3, "wander_distance_y": 3}},
    "quest_container": {"layer": "sys", "kind": "quest", "image": "secret_quest.111", "is_invisible": True},
    "staff": ITEMS["great_axe"] | {"name": "staff", "image": "staff.111", "weight_kg": 0.0, "price": 500},
    "herb": ITEMS["apple"] | {"name": "herb", "plural_name": "herbs", "image": "herb.111"},
    "secret_seal": {"kind": "misc", "name": "seal", "image": "letter.111", "weight": 1},
    "keepsake": ITEMS["ring"] | {"name": "keepsake", "image": "keepsake.111", "drops_once_per_player": True},
}


def talks(option, dialogue):
    """What a creature has in it to say something."""
    return {"proto": "alarm", "fields": {"event": {"trigger": "say", "dialogue": dialogue, "option": option}}}


def quest(name, *inside, **kind):
    """What only those find who need it."""
    return {"proto": "quest_container", "fields": {"name": name, **({"quest": kind} if kind else {})},
            "inventory": [one if "proto" in one else {"proto": one["item"], "fields": one["fields"]} for one in inside]}


STAFF = {"proto": "staff", "fields": {"name": "Her Staff"}}
QUESTS = {
    "stolen_staff": {"name": "The Stolen Staff", "parts": [
        {"id": "secret_fetch", "name": "Staff", "text": "Beat the rat.", "needs_item": {"item": "staff", "named": "Her Staff", "count": 1}}]},
    "herbs": {"name": "Herbs", "parts": [
        {"id": "secret_cook", "name": "Cook", "text": "Make a soup."},
        {"id": "secret_gather", "name": "Gather", "text": "Look into the chest.", "inside": "secret_cook",
         "needs_item": {"item": "herb", "count": 2, "is_kept": True}}]},
    "hunt": {"name": "Hunt", "can_be_repeated": True, "repeat_after_seconds": 300, "parts": [
        {"id": "secret_rats", "name": "Rats", "text": "Beat two rats.", "needs_kills": 2}]},
}


def check(what, quest, part=None, **more):
    return {"check": what, "quest": quest, **({"part": part} if part else {}), **more}


def topic(talk, name, *steps, **more):
    return {"talk": talk, "id": name, "steps": list(steps), **more}


def answer(text, topic=None, **more):
    return {"answer": text, **({"leads_to": topic} if topic else {}), **more}


FETCH = ("stolen_staff", "secret_fetch")
DIALOGUES = {
    "secret_woman": {"quest": "stolen_staff", "openings": [
        {"if": [check("quest_completed", "stolen_staff")], "talk": "over"},
        {"if": [check("part_begun", *FETCH, **{"not": True})], "talk": "before"},
        {"if": [check("part_has_all", *FETCH, **{"not": True})], "talk": "during"},
        {"talk": "after"},
    ], "topics": [
        topic("over", "hello", {"say": "Thank you, {player}!"}),
        topic("before", "hello", {"say": "A rat has my staff, {mister_or_miss}."}, answer("Which rat?", "which"), answer("Bye.")),
        topic("before", "which", {"say": "The one over there."}, answer("I will get it.", "yes")),
        topic("before", "yes", {"do": "start_part", "quest": FETCH[0], "part": FETCH[1]}, {"say": "Thank you.", "color": "green"}),
        topic("during", "hello", {"say": "Still {missing} to find.", "quest": FETCH[0], "part": FETCH[1]}, answer("Yes.")),
        topic("after", "hello", {"say": "You have it!"}, answer("Here it is.", "here"), title="Good news"),
        topic("after", "here", {"do": "complete_part", "quest": FETCH[0], "part": FETCH[1]}, {"do": "give", "item": "coppercoin", "count": 10},
              {"say": "Well done."}),
    ]},
    "secret_ferryman": {"openings": [
        {"if": [{"check": "carries", "item": "crown"}, {"check": "friend_of", "faction": "town"}], "talk": "friends"},
        {"if": [{"check": "event_option", "option": "silent"}]},
        {"talk": "all"},
    ], "topics": [
        topic("friends", "hello", {"say": "Friend!"}),
        topic("all", "hello", {"say": "{speaker} at your service."}, answer("Row me.", "row"), answer("And she?", "hello", **{"with": "secret_woman"}),
              answer("Teach me.", "teach"), answer("Trade?", "trade"), answer("Swap.", "swap"), answer("Shout.", "shout"), answer("Herbs?", "herbs"),
              answer("Soup is ready.", "soup"), answer("Hunting?", "hunt"), answer("Is it done?", "hunted"), answer("Your letter.", "letter"),
              answer("Nothing.", "nowhere"), answer("Hush.", "hush")),
        topic("all", "row", {"do": "send_to", "plane": "hall", "layer": 0, "x": CX * SIZE + 4, "y": CY * SIZE + 4, "sets_safe_place": True},
              {"say": "Here we are."}, answer("Back!", "back")),
        topic("all", "back", {"do": "send_to", "plane": "overworld", "layer": 0, "x": CX * SIZE + 4, "y": CY * SIZE + 19}, {"say": "Home."}),
        topic("all", "teach", {"do": "start_part", "quest": FETCH[0], "part": FETCH[1]}, {"do": "teach", "spell": "secret_spell"}, {"say": "Secret."}),
        topic("all", "trade", {"do": "start_part", "quest": FETCH[0], "part": FETCH[1]}, {"say": "Secret."}, is_incomplete=True),
        topic("all", "swap", {"do": "give", "item": "goldcoin", "count": 1}, {"do": "take", "item": "apple", "count": 2}, {"say": "Fair."}),
        topic("all", "shout", {"do": "say_aloud", "text": "Ahoy, {player}!"}, {"do": "say_aloud", "text": "Ahoy, all!"}, {"tell": "It echoes."},
              {"do": "hint", "text": "Listen.", "help": "talking", "seconds": 5}),
        topic("all", "herbs", {"do": "start_part", "quest": "herbs", "part": "secret_cook"},
              {"do": "start_part", "quest": "herbs", "part": "secret_gather"}, {"go_on_with": "common"}),
        topic("all", "common", {"say": "Look around."}, is_part=True),
        topic("all", "soup", {"choose": [
            {"if": [check("part_has_all", "herbs", "secret_gather")], "steps": [
                {"do": "complete_part", "quest": "herbs", "part": "secret_gather"}, {"do": "complete_part", "quest": "herbs", "part": "secret_cook"},
                {"say": "Keep them."}]},
            {"steps": [{"say": "Not yet."}]}]}),
        topic("all", "hunt", {"do": "start_part", "quest": "hunt", "part": "secret_rats"}, {"say": "Off you go."}),
        topic("all", "hunted", {"choose": [
            {"if": [check("part_has_all", "hunt", "secret_rats")], "steps": [
                {"do": "complete_part", "quest": "hunt", "part": "secret_rats"}, {"say": "Well hunted."}]},
            {"steps": [{"say": "{missing} left.", "quest": "hunt", "part": "secret_rats"}]}]}),
        topic("all", "letter", {"do": "give", "item": "letter", "fields": {"name": "sealed letter"}, "holds": [
            {"proto": "goldcoin", "fields": {"count": 2}}, {"proto": "alarm", "fields": {}}, {"proto": "secret_seal", "fields": {}}], "text": "Keep it safe."}),
        topic("all", "hush", {"do": "close"}),
        topic("all", "password", {"say": "Secret."}, said_when="secret password"),
    ]},
    "secret_pedlar": {"quest": "hunt", "openings": [{"talk": "all"}], "topics": [topic("all", "hello", {"say": "Nice day."})]},
}
# The merchant says nothing when the window opens. The priest does.
DIALOGUES["secret_merchant"] = {"openings": [{"if": [{"check": "has_offers"}], "talk": "all"}], "topics": [
    topic("all", "hello", {"do": "open_trade"}),
    topic("all", "enjoy", {"say": "Enjoy your {item}, {player}."}, said_when="bought"),
    topic("all", "lamp", {"say": "My last lamp!"}, said_when="bought", offer="secret_lamp"),
    topic("all", "poor", {"say_one_of": ["Come back with money."]}, said_when="too_little_money"),
    topic("all", "none", {"say": "All gone."}, said_when="sold_out"),
    topic("all", "heavy", {"say": "You cannot carry that."}, said_when="too_heavy"),
    topic("all", "thanks", {"say": "Thank you for the {item}."}, said_when="sold"),
]}
DIALOGUES["secret_priest"] = {"openings": [{"talk": "all"}], "topics": [
    topic("all", "hello", {"do": "open_trade"}, {"say": "Bless you, {player}."}, answer("Goodbye.")),
    topic("all", "healthy", {"say": "You do not need that."}, said_when="not_needed"),
]}


def service(name, kind, price, **more):
    per_level = {long: more.pop(short) for short, long in (("per_level", "price_per_player_level"), ("free_up_to", "free_up_to_player_level")) if short in more}
    return {"id": f"secret_{name}", "service": {"kind": kind, "name": name.replace("_", " "), "text": f"About {name}.", **more}, "price": price, **per_level}


TRADES = {
    "secret_merchant": {
        "offers": [
            {"id": "secret_sword", "item": "sword", "fields": {"is_identified": True}, "price": 120},
            {"id": "secret_lamp", "item": "lamp", "price": 30, "stock": 1},
            {"id": "secret_apple", "item": "apple", "price": 4},
            {"id": "secret_stone", "item": "stone_block", "price": 1, "stock": 2000},
            {"id": "secret_reward", "item": "great_axe", "price": 50, "if": [check("quest_completed", "stolen_staff")]},
            {"id": "secret_barter", "item": "buckler", "price": 5, "costs": [{"item": "sword", "count": 2}]},
            {"id": "secret_scroll", "spell": "secret_spell", "price": 1000},
        ],
        "random_offers": [{"id": "secret_fruit", "list": "fruit", "level": 5, "times": 3, "is_what_was_made": True},
                          {"id": "secret_hoard", "list": "hoard", "level": 5, "times": 1, "has_no_artifacts": True, "stock_least": 2, "stock_most": 3}],
        "refills_every_seconds": 60,
        "buys": {"groups": ["weapons", "food", "jewellery", "tools"], "percent": 20},
        "buys_items": [{"item": "stone_block", "price": 0}, {"item": "bond", "price": 9}, {"item": "letter", "price": 7}],
    },
    "secret_priest": {"offers": [
        service("rest", "end_weakness", 100, per_level=10), service("cleansing", "cure_poison", 20), service("blessing", "remove_curse", 30),
        service("exorcism", "remove_damnation", 50), service("medicine", "cure_disease", 10), service("meal", "feed", 0, feeds_up_to=500),
        service("look", "identify", 7, items="one"), service("all_looks", "identify", 40, items="all"), service("future", "something new", 1),
        service("first_aid", "cure_poison", 5, per_level=2, free_up_to=2),
    ]},
}
TALKS |= {
    "merchant": CREATURE | PERSON | {"name": "merchant", "image": "merchant.111", "is_animated": False},
    "priest": CREATURE | PERSON | {"name": "priest", "image": "priest.111", "is_animated": False},
    "secret_spell": {"kind": "spell", "name": "flame bolt", "image": "icon_bolt.111", "text": "It burns.", "price": 800, "requires": {"level": 1},
                     "spell": {"mana": 5, "aim": "line", "tiles": 6}},
}
PEOPLE = [
    spawn(36, 1647, ("old_woman", {}), tries_per_second=5.0),
    spawn(38, 1647, ("ferryman", {}), tries_per_second=5.0),
    spawn(42, 1645, ("pedlar", {}), tries_per_second=5.0),
    spawn(46, 1651, ("rat", {}), tries_per_second=5.0),
]
for index, person in enumerate(["secret_woman", "secret_ferryman", "secret_pedlar"]):
    PEOPLE[index]["inventory"][0]["inventory"] = [talks("", person)]
PEOPLE[3]["inventory"][0]["inventory"] = [
    quest("stolen_staff", quest("secret_fetch", STAFF, kind="item")), quest("hunt", quest("secret_rats", kind="kill")), {"proto": "sword", "fields": {}}]
for x, name in ((34, "merchant"), (40, "priest")):
    PEOPLE.append(spawn(x, 1647, (name, {}), tries_per_second=5.0))
    PEOPLE[-1]["inventory"][0]["inventory"] = [talks("", f"secret_{name}")]
    PEOPLE[-1]["inventory"][0]["inventory"][0]["fields"]["event"]["trade"] = f"secret_{name}"

# What flies, and what casts spells.
DART = {"kind": "spell_bullet", "image": "dart.111", "animation": "dart", "has_directions": True, "is_animated": False, "is_invisible": True}
SHOTS = {
    "secret_dart": DART | {"attack": {"weapon_magic": 100}},
    "secret_comet": DART | {"attack": {"fire": 100}, "effect": {"explodes_into": "secret_dart"}},
    "secret_glow": {"kind": "effect", "image": "glow.111", "is_invisible": True},
    "secret_magic_dart": {"kind": "spell", "name": "magic dart", "image": "icon_dart.111", "text": "It stings.", "price": 6000, "requires": {"level": 1},
                          "spell": {"mana": 4, "mana_growth_levels": 9.0, "cast_seconds": 1.0, "aim": "line", "tiles": 12, "damage": 7.0,
                                    "effect": "secret_dart", "found_in": ["wand", "rod"], "wand_charges_least": 2, "wand_charges_most": 3}},
    "secret_mend": {"kind": "spell", "name": "mend", "image": "icon_mend.111", "text": "It helps.", "price": 5000, "requires": {"level": 1},
                    "spell": {"mana": 4, "cast_seconds": 1.0, "aim": "player", "tiles": 3, "heals_least": 8, "heals_most": 11, "heals_per_level": 1,
                              "effect": "secret_glow", "found_in": ["rod", "balm"]}},
    "secret_antidote": {"kind": "spell", "name": "antidote", "image": "icon_antidote.111", "requires": {"level": 1},
                        "spell": {"mana": 5, "cast_seconds": 1.0, "aim": "player", "tiles": 4, "cures": ["poison"], "effect": "secret_glow"}},
    "secret_hard_dart": {"kind": "spell", "name": "hard dart", "image": "icon_dart.111", "price": 9000, "requires": {"level": 5},
                         "spell": {"mana": 9, "cast_seconds": 1.0, "aim": "line", "tiles": 12, "damage": 20.0, "effect": "secret_dart"}},
    "secret_comets": {"kind": "spell", "name": "comet", "image": "icon_dart.111", "price": 9000, "requires": {"level": 1},
                      "spell": {"mana": 9, "cast_seconds": 1.0, "aim": "line", "tiles": 12, "damage": 20.0, "effect": "secret_comet"}},
    "secret_fog": {"kind": "spell", "name": "fog", "image": "icon_dart.111", "price": 1, "requires": {"level": 1},
                   "spell": {"mana": 0, "aim": "line", "tiles": 5, "damage": 1.0, "effect": "secret_dart", "is_unfinished": True}},
    "bow": {"kind": "bow", "group": "weapons", "name": "bow", "plural_name": "bows", "image": "bow.111", "is_identified": True, "weight_kg": 1.0, "price": 90,
            "requires": {"skill": "skill_bow_archery"},
            "weapon": {"ammunition_type": "arrows", "is_two_handed": True, "hit_bonus": 4, "hit_range": 18, "range": 4, "attack_delay_seconds": 0.625}},
    "arrow": ITEMS["arrow"] | {"price": 1, "animation": "arrow", "has_directions": True, "attack": {"pierce": 100},
                               "weapon": {"ammunition_type": "arrows", "damage": 3, "hit_range": 20, "range": 5, "attack_delay_seconds": 0.875, "break_chance_one_in": 0}},
    "bolt": ITEMS["arrow"] | {"name": "bolt", "plural_name": "bolts", "image": "bolt.111", "weapon": {"ammunition_type": "bolts", "damage": 3}},
    "glass_arrow": ITEMS["arrow"] | {"name": "glass arrow", "plural_name": "glass arrows", "attack": {"pierce": 100},
                                     "weapon": {"ammunition_type": "arrows", "damage": 3, "range": 5, "attack_delay_seconds": 0.875, "break_chance_one_in": 1}},
    "star": {"kind": "ammunition", "group": "weapons", "name": "star", "plural_name": "stars", "image": "star.111", "is_identified": True, "weight_kg": 0.1,
             "attack": {"pierce": 100}, "weapon": {"is_thrown": True, "damage": 3, "hit_range": 20, "range": 7, "attack_delay_seconds": 1.375}},
    "returning_star": {"kind": "ammunition", "group": "weapons", "name": "returning star", "plural_name": "returning stars", "image": "star.111",
                       "is_identified": True, "weight_kg": 0.1, "attack": {"pierce": 100}, "ammunition": {"returns_to_shooter": True},
                       "weapon": {"is_thrown": True, "damage": 3, "hit_range": 20, "range": 7, "attack_delay_seconds": 1.375}},
    "wand": {"kind": "wand", "group": "magic", "name": "wand", "plural_name": "wands", "image": "wand.111", "price": 19, "casts": {"use_delay_seconds": 1.5}},
    "rod": {"kind": "rod", "group": "magic", "name": "rod", "plural_name": "rods", "image": "rod.111", "price": 1850,
            "casts": {"use_delay_seconds": 4.375, "charges": 3, "max_charges": 3, "charges_per_second": 0.32}},
    "dart_wand": {"kind": "wand", "group": "magic", "name": "wand", "image": "wand.111", "is_identified": True, "level": 3,
                  "casts": {"use_delay_seconds": 1.5, "spell": "secret_magic_dart", "charges": 2}},
    "mend_scroll": {"kind": "scroll", "group": "magic", "name": "scroll", "plural_name": "scrolls", "image": "scroll.111", "level": 1, "price": 27,
                    "casts": {"spell": "secret_mend"}},
    "dart_scroll": {"kind": "scroll", "group": "magic", "name": "scroll", "plural_name": "scrolls", "image": "scroll.111", "level": 1, "price": 20,
                    "casts": {"spell": "secret_magic_dart"}},
    "comet_scroll": {"kind": "scroll", "group": "magic", "name": "scroll", "plural_name": "scrolls", "image": "scroll.111", "level": 1,
                     "is_identified": True, "casts": {"spell": "secret_comets"}},
    "antidote_potion": {"kind": "potion", "group": "potions", "name": "potion", "plural_name": "potions", "image": "potion.111", "level": 1, "price": 170,
                        "title": "of relief", "casts": {"spell": "secret_antidote"}},
    "dull_potion": {"kind": "potion", "group": "potions", "name": "potion", "plural_name": "potions", "image": "potion.111", "is_identified": True},
    "teacher": CREATURE | PERSON | {"name": "teacher", "image": "teacher.111", "is_animated": False},
    "skill_bow_archery": {"kind": "skill", "name": "bow archery", "image": "icon_bow.111"},
    "skill_throwing": {"kind": "skill", "name": "throwing", "image": "icon_throwing.111"},
    "skill_magic_devices": {"kind": "skill", "name": "magic devices", "image": "icon_devices.111"},
    "skill_wizardry_spells": {"kind": "skill", "name": "wizardry spells", "image": "icon_wizardry.111"},
}

# What others see of worn things. What only the owner may know is in a name with
# "secret" in it, and must not show.
GEAR = {
    "plate_mail": {"kind": "armor", "group": "clothing", "name": "plate mail", "image": "plate_mail.101", "is_identified": True, "weight_kg": 5.0},
    "secret_plate": {"kind": "armor", "group": "clothing", "base": "plate_mail", "title": "of secrets", "image": "secret_plate.101", "is_identified": False,
                     "is_magical": True, "protection": {"fire": 50}, "artifact": {"weight": 1}},
    "cape": {"kind": "cloak", "group": "clothing", "name": "cape", "image": "cape.111", "is_identified": True},
    "greaves": {"kind": "pants", "group": "clothing", "name": "greaves", "image": "greaves.111", "is_identified": True},
    "boots": {"kind": "boots", "group": "clothing", "name": "boots", "image": "boots.111", "is_identified": True},
    "ice_blade": {"kind": "weapon", "group": "weapons", "name": "ice blade", "image": "sword.121", "is_identified": True, "is_magical": True,
                  "requires": {"skill": "skill_slash_weapons"}, "weapon": {"damage": 7}, "attack": {"slash": 100, "cold": 20, "electricity": 20, "fire": 5}},
    "whip": {"kind": "weapon", "group": "weapons", "name": "whip", "image": "whip.111", "is_identified": True,
             "requires": {"skill": "skill_slash_weapons"}, "weapon": {"damage": 1}, "attack": {"slash": 100}},
    "charm": {"kind": "trinket", "group": "jewellery", "name": "charm", "image": "charm.111", "is_identified": True},
}
ITEM_LOOKS = {
    "colours": [{"name": name, "group": group, "colour": colour} for name, group, colour in (
        ("steel", "metals", "#8a94a0"), ("brass", "metals", "#b08d3c"), ("dark_red", "dyes", "#7a1f1c"), ("black", "dyes", "#000000"))],
    "pictures": [{"picture": picture, "parts": [{"name": name, "colours": colours} for name, colours in parts]} for picture, parts in {
        "axe": [("axe", ["steel"])], "boots": [("boots", ["dark_red"])], "bow": [("bow", [])], "buckler": [("round_shield", ["steel", "brass"])],
        "cape": [("cape", ["dark_red"])], "charm": [], "greaves": [("greaves", ["steel"])], "helmet": [("helmet", ["steel"])],
        "plate_mail": [("plate", ["steel", "brass"]), ("pauldrons", ["brass", "", "steel"])], "secret_plate": [("dark_plate", ["black"])],
        "sword": [("sword", ["steel"])], "whip": []}.items()],
}
LESSON = {"secret_teacher": {"openings": [{"talk": "all"}], "topics": [
    topic("all", "hello", {"do": "open_trade"}, {"choose": [
        {"if": [{"check": "knows_spell", "spell": "secret_mend"}], "steps": [{"say": "You know it."}]},
        {"steps": [{"say": "Learn."}]}]}, answer("Teach me.", "teach"), answer("Help me.", "help"), answer("Comets?", "comets")),
    topic("all", "teach", {"do": "teach", "spell": "secret_mend", "text": "You have learned to mend."}),
    topic("all", "help", {"do": "cast", "spell": "secret_mend"}, {"say": "There."}),
    topic("all", "comets", {"do": "teach", "spell": "secret_comets"}, {"say": "Secret."}),
]}}
SHOP = {"secret_teacher": {"offers": [
    {"id": f"secret_offer_{name}", "spell": f"secret_{name}", "price": price}
    for name, price in (("magic_dart", 6000), ("hard_dart", 9000), ("comets", 9000), ("mend", 5000))
] + [{"id": "secret_offer_bow", "item": "bow", "price": 90}, {"id": "secret_offer_arrow", "item": "arrow", "price": 1}]}}

# Pots of dye, and what each number of a picture takes.
POT = {"kind": "inorganic", "group": "materials", "plural_name": "pots", "image": "pot.111", "is_identified": True, "weight_kg": 0.1, "price": 20}
DYEING = {
    "red_pot": POT | {"name": "red pot", "dyes_with": "dark_red"}, "black_pot": POT | {"name": "black pot", "dyes_with": "black"},
    "brass_pot": POT | {"name": "brass pot", "dyes_with": "brass"},
    "odd_pot": POT | {"name": "odd pot", "dyes_with": "black", "is_identified": False},
    "flower": ITEMS["apple"] | {"name": "flower", "plural_name": "flowers", "image": "flower.111", "price": 0},
}
TAKES = {"axe": ["metal"], "boots": ["dye"], "buckler": ["metal", "dye"], "cape": ["dye"], "greaves": ["metal"], "plate_mail": ["metal", "dye", "dye"],
         "secret_plate": ["dye"], "sword": ["metal"]}  # a helmet can take nothing
DYER = {"secret_dyer": {"offers": [
    {"id": "secret_red", "item": "red_pot", "price": 20},
    {"id": "secret_make", "item": "red_pot", "price": 5, "costs": [{"item": "flower", "count": 3}]},
    {"id": "secret_mix", "item": "black_pot", "price": 0, "gives": 2, "costs": [{"item": "red_pot", "count": 1}, {"item": "brass_pot", "count": 1}]},
    {"id": "secret_box", "item": "flower", "price": 1, "gives": 400000000, "stock": 9},
    service("wash", "wash", 0, items="one"), service("look", "identify", 7, items="one"),
]}}

# Jewellery that only looks good.
JEWEL = {"group": "jewellery", "is_identified": True, "weight_kg": 0.01, "price": 4}
JEWELS = {
    "hair_flower": JEWEL | {"kind": "hair_ornament", "name": "hair flower", "image": "hair_flower.111"},
    "feather": JEWEL | {"kind": "hat_ornament", "name": "feather", "image": "feather.111"},
    "ear_drops": JEWEL | {"kind": "earrings", "name": "ear drops", "image": "ear_drops.111"},
    "nose_ring": JEWEL | {"kind": "nose_piercing", "name": "nose ring", "image": "nose_ring.111"},
}
JEWEL_LOOKS = {"hair_flower": [("flower", ["dark_red"])], "feather": [("feather", ["black"])], "ear_drops": [("ear_drops", ["brass", "steel"])],
               "nose_ring": [("nose_ring", ["brass"])]}

# What players can choose for their looks. The option 90 is one that no server knows.
LOOK_CHOICES = {
    "options": [
        {"number": 1, "name": "body", "kind": "body", "values": [{"number": 1, "name": "man"}, {"number": 2, "name": "woman"}]},
        {"number": 2, "name": "skin", "kind": "colour", "free_colours": False, "values": [
            {"number": number, "name": f"skin{number}", "colour": "#f8dfd0"} for number in (1, 2, 3)]},
        {"number": 3, "name": "hair_colour", "kind": "colour", "free_colours": False, "values": [
            {"number": number, "name": f"hair{number}", "colour": "#bc5527"} for number in (1, 2, 3, 7)]},
        {"number": 90, "name": "secret_halo", "kind": "secret_kind", "free_colours": True, "values": [{"number": 1, "name": "secret_ring"}]},
    ],
    "peoples": [
        {"number": 1, "name": "human", "race": "human", "offers": [
            {"option": 3, "values": [7, 1, 2]}, {"option": 1, "values": [1, 2]}, {"option": 2, "values": [1, 2, 3]}, {"option": 90, "values": [0, 1]}]},
        {"number": 3, "name": "dwarf", "race": "dwarf", "offers": []},
    ],
    "looks": [{"look": "human_male", "people": 1}, {"look": "dwarf_female", "people": 3}],
}
BARBER = {"secret_barber": {"offers": [
    {**service("first", "change_look", 0), "if": [{"check": "has_chosen_look", "not": True}]},
    {**service("change", "change_look", 50), "if": [{"check": "has_chosen_look"}]},
    {"id": "secret_comb", "item": "apple", "price": 3},
]}}

HERBS = lies(37, 1649, "chest")
HERBS["inventory"] = [{"proto": "apple", "fields": {}}, quest("herbs", quest("secret_gather", {"proto": "herb", "fields": {}}, kind="item")),
                      quest("secret_keepsake", {"proto": "keepsake", "fields": {}}, kind="item_drop")]


# What happens to whoever does something.
def starts(when, name):
    """What a thing has in it to start a trigger."""
    return ("alarm", {"event": {"trigger": when, "does": name}})


def tell(text):
    return {"tell": text, "color": "yellow"}


CHORES = {"name": "Chores", "parts": [
    {"id": "secret_find", "name": "Find", "text": "Find the well."},
    {"id": "secret_fill", "name": "Fill", "text": "Fill the bucket.", "needs_item": {"item": "full_bucket", "count": 1}},
    {"id": "secret_pick", "name": "Pick", "text": "Pick some cress.", "needs_item": {"item": "cress", "count": 5}}]}
TRIGGERS = {
    "secret_well": {"when": "reach", "cases": [
        {"if": [check("part_begun", "chores", "secret_find"), check("part_completed", "chores", "secret_find", **{"not": True})], "steps": [
            tell("There is the well, {player}."), {"do": "complete_part", "quest": "chores", "part": "secret_find"}]}]},
    "secret_draught": {"when": "reach", "cases": [
        {"if": [{"check": "faces", "direction": "west"}], "steps": [tell("You feel a draught.")]},
        {"if": [{"check": "faces", "direction": "north"}], "steps": [tell("It is colder here.")]}]},
    "secret_pit": {"when": "reach", "cases": [
        {"if": [{"check": "carries", "item": "idol"}], "steps": [
            {"do": "send_to", "plane": "hall", "layer": 0, "x": CX * SIZE + 4, "y": CY * SIZE + 4, "sets_safe_place": True}, tell("You fall.")]},
        {"if": [{"check": "carries", "item": "token"}], "steps": [
            {"do": "send_to", "plane": "overworld", "layer": 0, "x": CX * SIZE + 20, "y": CY * SIZE + 19}, tell("You slip.")]}]},
    "secret_echo": {"when": "reach", "cases": [{"steps": [tell("It echoes.")]}]},
    "secret_oil": {"when": "use_item", "item": "oil", "cases": [{"steps": [tell("It drips.")]}]},
    "secret_block": {"when": "use_item", "item": "stone_block", "cases": [{"steps": []}]},
    "secret_ring": {"when": "use_item", "item": "bond", "cases": [
        {"if": [{"check": "used_on", "layer": "wall", "named": "old well", "tiles": 3}], "steps": [tell("It hums.")]}, {"steps": [tell("It rings.")]}]},
    "secret_fill": {"when": "use_item", "item": "bucket", "cases": [
        {"if": [{"check": "used_on", "layer": "wall", "named": "old well", "tiles": 1}], "prevents": True, "steps": [
            {"do": "take", "item": "bucket", "count": 1}, {"do": "give", "item": "full_bucket", "count": 1}, tell("You fill the bucket.")]},
        {"prevents": True, "steps": [tell("There is no water here.")]}]},
    "secret_smell": {"when": "use_item", "item": "herb", "cases": [{"steps": [tell("It smells good.")]}]},
    "secret_cress": {"when": "pick_up", "stays_for_others": True, "cases": [
        {"if": [check("part_begun", "chores", "secret_pick"), check("part_has_all", "chores", "secret_pick", **{"not": True})], "steps": [
            {"do": "change_item", "fields": {"is_quest_item": True, "vanishes_when_dropped": True}}]},
        {"prevents": True, "steps": [tell("You do not need any cress.")]}]},
    "secret_idol": {"when": "pick_up", "cases": [
        {"if": [{"check": "carries", "item": "apple"}], "prevents": True, "steps": [tell("Your hands are full.")]},
        {"steps": [{"do": "change_item", "fields": {"name": "cold idol"}}, {"do": "start_part", "quest": "chores", "part": "secret_find"},
                   tell("It is cold.")]}]},
}
TRIGGERED = {
    "well": {"layer": "wall", "kind": "misc", "name": "old well", "image": "well.111", "blocks_movement": True, **FIXED},
    "secret_place": {"layer": "sys", "kind": "misc", "image": "secret_place.111", "is_hidden_from_players": True, **FIXED},
    "bucket": ITEMS["stone_block"] | {"name": "bucket", "plural_name": "buckets", "image": "bucket.111", "weight_kg": 1.0},
    "full_bucket": ITEMS["stone_block"] | {"name": "full bucket", "plural_name": "full buckets", "image": "bucket.111", "weight_kg": 5.0},
    "cress": ITEMS["apple"] | {"name": "cress", "plural_name": "cress", "image": "cress.111"},
    "idol": ITEMS["token"] | {"name": "idol", "image": "idol.111", "is_quest_item": False},
}
STARTING = [
    lies(33, 1650, "well"),
    *(lies(33, y, "secret_place", [starts("trigger", "secret_well")]) for y in (1652, 1653)),
    lies(38, 1652, "secret_place", [starts("trigger", "secret_draught")]),
    lies(40, 1652, "secret_place", [starts("trigger", "secret_pit")]),
    lies(52, 1651, "secret_place", [starts("trigger", "secret_echo")]),  # where the pad of the hall leads
    lies(48, 1641, "well"), lies(47, 1641, "wall"), lies(48, 1640, "wall"),  # behind a corner
    lies(35, 1653, "cress", [starts("pickup", "secret_cress")], count=3),
    lies(36, 1653, "cress", [starts("pickup", "secret_cress")], count=3),
    lies(36, 1653, "apple"),
    lies(37, 1653, "idol", [starts("pickup", "secret_idol")]),
]


# The numbers of the real world. The hall has another calendar.
SEASONS = {"winter": "Cold Season", "spring": "Green Season", "summer": "Hot Season", "autumn": "Brown Season"}
CALENDARS = {
    "world": {"day_minutes": 75, "year_1_began": "2026-11-01T00:00:00Z", "seasons": SEASONS, "is_of_the_world": True, "months": [
        {"name": f"Month {index + 1}", "season": list(SEASONS)[(index + 1) // 3 % 4], "temperature": degrees}
        for index, degrees in enumerate([-3, -1, 4, 9, 14, 18, 19, 17, 13, 8, 3, -1])]},
    "night": {"day_minutes": 10, "year_1_began": "2026-11-01T00:00:00Z", "seasons": SEASONS, "planes": ["hall"], "fixed_hour": 0,
              "months": [{"name": "Dark", "season": "winter", "temperature": 5}]},
}
USUAL, FOGGY = dict.fromkeys(SEASONS, 50), {**dict.fromkeys(SEASONS, 12), "autumn": 40}
CLIMATES = {
    "mild": {"warmer": 0, "spell_percent": USUAL, "fog_percent": FOGGY},
    "cold": {"warmer": -22, "spell_percent": dict.fromkeys(SEASONS, 83), "fog_percent": FOGGY, "effects": {"snow_slows": True}},
    "always_fog": {"warmer": 0, "spell_percent": dict.fromkeys(SEASONS, 0), "fog_percent": dict.fromkeys(SEASONS, 0),
                   "always": {"fog": 40}, "is_inside_too": True},
}
# The village is chunk 1,51, with the wood east of it and the mountains far away. The other
# areas are in the hidden room, and in the hall.
AREAS = {
    "village": {"name": "Village", "climate": "mild", "follows": "wood", "is_town": True},
    "wood": {"name": "Wood", "climate": "mild"},
    "mountains": {"name": "Mountains", "climate": "cold"},
    "secret_vault": {"name": "Secret Vault", "climate": "always_fog"},
    "darkness": {"name": "Darkness", "climate": "mild"},
}


def shape_of(value):
    """The schema of a value. A list may hold different ones."""
    if isinstance(value, dict):
        return {"type": "object", "fields": {name: shape_of(one) for name, one in value.items()}}
    if isinstance(value, list):
        shape = {"type": "string"}
        for one in value:
            shape = merge(shape, shape_of(one))
        return {"type": "list", "items": shape}
    return {"type": {bool: "boolean", int: "integer", float: "number", str: "string"}[type(value)]}


def merge(one, two):
    """The fields of both, where the second one wins."""
    merged = dict(one)
    for name, value in two.items():
        merged[name] = merge(merged[name], value) if isinstance(value, dict) and isinstance(merged.get(name), dict) else value
    return merged


def write(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2) + "\n", encoding="utf-8")


def chunks(root, plane, level, picture, cx=CX, zone=None, more=(), other=None):
    lines = picture.split("\n")[1:]
    for part in range((max(map(len, lines)) + SIZE - 1) // SIZE):
        rows, objects, heights = [], [], []
        for y in range(SIZE):
            line = (lines[y] if y < len(lines) else "").ljust(SIZE * (part + 1))[SIZE * part:][:SIZE]
            row = ""
            heights.append([HEIGHTS.get(sign, 0) for sign in line])
            for x, sign in enumerate(line):
                ground, *things = LEGEND.get(sign, (None,))
                row += NAMES.get(ground, ".")
                for proto in things:
                    portal = {"portal": PORTALS[sign]} if sign in PORTALS else {}
                    objects.append({"at": [x, y], "proto": proto, **portal})
            rows.append(row)
        if part == 0 and "creatures" in sys.argv[2:] and plane == "overworld" and cx == CX:
            objects += SPAWNS.get(level, [])
        if part == 0 and "items" in sys.argv[2:] and plane == "overworld" and cx == CX:
            objects += LYING.get(level, [])
        if part == 0:
            objects += [{"at": [index, SIZE - 1], "proto": proto} for index, proto in enumerate(more)]
        used = sorted({name for row in rows for name in row} - {"."})
        terrain = {"floor": {"palette": {sign: name for name, sign in NAMES.items() if sign in used}, "rows": rows}}
        if any(map(any, heights)):
            terrain["height"] = {"rows": heights}
        if zone:
            terrain["zone"] = {"palette": {"z": zone}, "rows": ["".join("." if c == "." else "z" for c in r) for r in rows]}
        if other:  # where it says so, by tile
            name, is_there = other
            grid = [["o" if c != "." and is_there(SIZE * part + x, y) else "z" if zone and c != "." else "." for x, c in enumerate(r)]
                    for y, r in enumerate(rows)]
            palette = {sign: one for sign, one in (("o", name), ("z", zone)) if any(sign in row for row in grid)}
            terrain["zone"] = {"palette": palette, "rows": ["".join(row) for row in grid]}
            if not palette:
                del terrain["zone"]
        write(root / f"planes/{plane}/layers/{level}/{cx + part}_{CY}.jsonc", {
            "format": "tilewright.chunk/1", "plane": plane, "layer": level, "chunk": [cx + part, CY],
            "terrain": terrain, "objects": objects,
        })


def main():
    root = pathlib.Path(sys.argv[1])
    fighting = "fights" in sys.argv[2:]
    if fighting:
        for name, values in FIGHTS.items():
            known = next((group for group in (ITEMS, CREATURES) if name in group), DEFINITIONS)
            known[name] = merge(known.get(name, {}), values)
        LISTS["rat"] = RAT_LOOT
        SPAWNS[0][0]["inventory"][0]["inventory"] = [
            {"proto": "sword", "fields": {}}, {"proto": "bond", "fields": {}},
            {"proto": "secret_drop", "fields": {}, "inventory": [{"proto": "ring", "fields": {}}]}]
    talking = "talks" in sys.argv[2:]
    if talking:
        SPAWNS[0] = PEOPLE
        LYING[0] = [HERBS]
    starting = "triggers" in sys.argv[2:]
    if starting:
        TALKS.update({name: ITEM | {"is_invisible": False} | values for name, values in TRIGGERED.items()})
        QUESTS["chores"] = CHORES
        LYING[0] += STARTING
        LYING[-1].append(lies(63, 1657, "well"))  # in the hidden room, and in sight from beside the tree
    shooting = "shots" in sys.argv[2:]
    if shooting:
        TALKS.update({name: ITEM | {"is_invisible": False} | values for name, values in SHOTS.items()})
        DIALOGUES.update(LESSON)
        TRADES.update(SHOP)
        LISTS["wands"] = {"picks_one": False, "entries": [{"item": "wand"}, {"item": "rod"}]}
        PEOPLE.append(spawn(43, 1649, ("teacher", {}), tries_per_second=5.0))
        PEOPLE[-1]["inventory"][0]["inventory"] = [talks("", "secret_teacher")]
        PEOPLE[-1]["inventory"][0]["inventory"][0]["fields"]["event"]["trade"] = "secret_teacher"
    looking = "looks" in sys.argv[2:]
    if looking:
        TALKS.update({name: ITEM | {"is_invisible": False} | values for name, values in GEAR.items()})
    dyeing = "dyes" in sys.argv[2:]
    if dyeing:
        TALKS.update({name: ITEM | {"is_invisible": False} | values for name, values in DYEING.items()})
        TALKS["dyer"] = CREATURE | PERSON | {"name": "dyer", "image": "dyer.111", "is_animated": False}
        for picture in ITEM_LOOKS["pictures"]:
            picture |= {"takes": TAKES[picture["picture"]]} if picture["picture"] in TAKES else {}
        TRADES.update(DYER)
        DIALOGUES["secret_dyer"] = {"openings": [{"talk": "all"}], "topics": [topic("all", "hello", {"do": "open_trade"}, {"say": "Colours!"})]}
        PEOPLE.append(spawn(34, 1649, ("dyer", {}), tries_per_second=5.0))
        PEOPLE[-1]["inventory"][0]["inventory"] = [talks("", "secret_dyer")]
        PEOPLE[-1]["inventory"][0]["inventory"][0]["fields"]["event"]["trade"] = "secret_dyer"
        HERBS["inventory"] += [{"proto": "black_pot", "fields": {}}, {"proto": "cape", "fields": {}}]
    adorning = "jewels" in sys.argv[2:]
    if adorning:
        TALKS.update({name: ITEM | {"is_invisible": False} | values for name, values in JEWELS.items()})
        ITEM_LOOKS["pictures"] += [{"picture": picture, "parts": [{"name": name, "colours": colours} for name, colours in parts]} for picture, parts in JEWEL_LOOKS.items()]
        TALKS["jeweller"] = CREATURE | PERSON | {"name": "jeweller", "image": "jeweller.111", "is_animated": False}
        TRADES["secret_jeweller"] = {"offers": [service("pierce_ears", "pierce", 10, place="ears"), service("pierce_nose", "pierce", 20, place="nose")]
                                     + [{"id": f"secret_{name}", "item": name, "price": 4} for name in JEWELS]}
        DIALOGUES["secret_jeweller"] = {"openings": [{"talk": "all"}], "topics": [
            topic("all", "hello", {"do": "open_trade"}, {"say": "Shiny!"}),
            topic("all", "same", {"say": "That is pierced already."}, said_when="not_needed")]}
        PEOPLE.append(spawn(40, 1649, ("jeweller", {}), tries_per_second=5.0))
        PEOPLE[-1]["inventory"][0]["inventory"] = [talks("", "secret_jeweller")]
        PEOPLE[-1]["inventory"][0]["inventory"][0]["fields"]["event"]["trade"] = "secret_jeweller"
        HERBS["inventory"] += [{"proto": name, "fields": {}} for name in ("hair_flower", "ear_drops", "nose_ring")] + [{"proto": "coppercoin", "fields": {"count": 30}}]
    choosing = "choices" in sys.argv[2:]
    if choosing:
        TALKS["barber"] = CREATURE | PERSON | {"name": "barber", "image": "barber.111", "is_animated": False}
        TRADES.update(BARBER)
        DIALOGUES["secret_barber"] = {"openings": [{"if": [{"check": "can_choose_look"}], "talk": "all"}, {"talk": "others"}], "topics": [
            topic("all", "hello", {"do": "open_trade"}, {"choose": [
                {"if": [{"check": "has_chosen_look"}], "steps": [{"say": "Back again?"}]}, {"steps": [{"say": "The first is free."}]}]}),
            topic("all", "same", {"say": "You look like that already."}, said_when="not_needed"),
            topic("others", "hello", {"say": "I do not know how to cut your hair."}),
        ]}
        PEOPLE.append(spawn(40, 1649, ("barber", {}), tries_per_second=5.0))
        PEOPLE[-1]["inventory"][0]["inventory"] = [talks("", "secret_barber")]
        PEOPLE[-1]["inventory"][0]["inventory"][0]["fields"]["event"]["trade"] = "secret_barber"
    younger = "younger" in sys.argv[2:]
    if younger:
        for number, age in enumerate(("child", "teen", "adult")):
            CREATURES[age] = merge(CREATURES["rat"], {"name": age, "image": f"{age}.111", "animation": age, "age_group": age, "attack": {"poison": 100}})
            SPAWNS[0].append(spawn(40 + 3 * number, 1656, (age, {})))
        DEFINITIONS["cousin"] = {"base": "rat", "age_group": "adult"}  # nowhere in the world
    alive = "creatures" in sys.argv[2:]
    if alive:
        DEFINITIONS["spawn_point"] = {"layer": "sys", "kind": "spawn_point", "is_hidden_from_players": True, **FIXED}
        for name, values in CREATURES.items():
            DEFINITIONS[name] = CREATURE | {"spawn": {"weight": 1}} | values
    raining = "weather" in sys.argv[2:]
    if raining:
        for name, value in {"grass": "soil", "stone": "hard", "water": "water", "planks": "hard"}.items():
            DEFINITIONS[name]["weather_ground"] = value
        DEFINITIONS["roof"] = {"layer": "effect", "kind": "misc", "image": "roof.111", "is_roof": True, **FIXED}
        DEFINITIONS["bat"] = CREATURE | {"name": "bat", "image": "bat.111", "is_animated": False, "spawn": {"weight": 1, "hours": "19:00 - 6:59"}}
        SPAWNS[0].append(spawn(38, 1656, ("bat", {}), tries_per_second=5.0))
    lying = "items" in sys.argv[2:]
    freezing = raining and lying
    if freezing:
        for name in ("path", "ice"):
            DEFINITIONS[name] = DEFINITIONS["stone"] | {"image": f"{name}.111", "weather_ground": {"ice": "snow"}.get(name, name)}
        DEFINITIONS["fire"] = {"layer": "item", "kind": "misc", "image": "fire.111", "is_fire": True, **FIXED}
        NAMES.update({"path": "p", "ice": "i"})
        LEGEND.update({"p": ("path",), "s": ("stone",), "i": ("ice",), "w": ("water",), "f": ("grass", "fire"), "F": ("grass", "planks", "roof", "fire")})
        DEFINITIONS["bat"]["is_flying"] = True
        ITEMS["torch"] = {"kind": "lamp", "group": "tools", "name": "torch", "plural_name": "torches", "image": "torch.111", "is_identified": True,
                          "is_open_flame": True, "light": {"strength": 0, "strength_when_lit": 3}}
        for name, warmth in (("fur_coat", 20), ("fur_boots", 6), ("fur_hat", 9)):
            ITEMS[name] = {"kind": {"fur_coat": "cloak", "fur_boots": "boots", "fur_hat": "helmet"}[name], "group": "clothing", "name": name, "image": f"{name}.111",
                           "is_identified": True, "warmth": warmth}
        for call in ("rain", "snow", "clear"):
            ITEMS[f"{call}_scroll"] = {"kind": "scroll", "group": "magic", "name": f"scroll of {call}", "plural_name": f"scrolls of {call}",
                                       "image": "scroll.111", "is_identified": True, "calls_weather": call}
        CLIMATES["still"] = CLIMATES["mild"] | {"cannot_be_called": True}
        AREAS["darkness"]["climate"] = "still"
        CLIMATES["cold"]["effects"] = dict.fromkeys(("snow_slows", "limits_sight", "chills", "changes_harm"), True)
        AREAS["isle"] = {"name": "Isle", "climate": "cold", "is_gentle": True}
    if lying:
        for name, values in ITEMS.items():
            DEFINITIONS[name] = ITEM | {"is_invisible": False} | values
        for name in ("human_male", "dwarf_female"):
            DEFINITIONS[name] |= {"strength": DEFINITIONS[name].get("strength", 4), "starting_items": "start"}
    if talking:
        DEFINITIONS.update(TALKS)
    write(root / "world.jsonc", {
        "format": "tilewright.world/1", "profile": "profile/profile.jsonc", "planes": ["hall", "overworld"],
    })
    write(root / "profile/profile.jsonc", {
        "format": "tilewright.profile/1", "id": "atrinik", "version": "0.3.0",
        "projection": {"kind": "isometric", "tile_width": 48, "tile_height": 24},
        "render_layers": ["sys", "floor", "mask", "item", "item2", "wall", "living", "effect"],
        "ground_layers": ["floor", "mask"],
        "definition_types": {"proto": {"schema": "schema/proto.jsonc"}}
        | ({"faction": {"schema": "schema/faction.jsonc"}} if alive else {})
        | ({name: {"schema": f"schema/{name}.jsonc"} for name in ("material", "treasure_list")} if lying else {})
        | ({"level_table": {"schema": "schema/level_table.jsonc"}} if fighting else {})
        | ({"item_looks": {"schema": "schema/item_looks.jsonc"}} if looking else {})
        | ({"look_choices": {"schema": "schema/look_choices.jsonc"}} if choosing else {})
        | ({name: {"schema": f"schema/{name}.jsonc"} for name in ("quest", "dialogue", "trade")} if talking else {})
        | ({"trigger": {"schema": "schema/trigger.jsonc"}} if starting else {})
        | ({name: {"schema": f"schema/{name}.jsonc"} for name in ("calendar", "climate", "weather_area")} if raining else {}),
        "object_fields": "schema/object.jsonc", "zone_properties": "schema/zone.jsonc", "layer_height": 50,
    })
    boolean, integer, number, text = ({"type": name} for name in ("boolean", "integer", "number", "string"))
    fields = {
        name: {bool: boolean, int: integer, float: number, str: text}.get(type(value))
        for values in DEFINITIONS.values() for name, value in values.items()
    }
    fields |= {
        "base": {"type": "reference", "target": "proto"},
        "terrain": {"type": "list", "items": text},
        "light": {"type": "object", "fields": {"strength": integer, "color": text}},
        "door": {"type": "object", "fields": {"stays_open_seconds": number}},
        "part": {"type": "object", "fields": {"shape": integer, "number": integer}},
        "inventory_check": {"type": "object", "fields": {"must_have_item": boolean, "blocks_passage": boolean}},
    }
    objects, difficulty = {"direction": text}, [{}, {}]
    if alive:
        faction = {"type": "reference", "target": "faction"}
        fields |= {
            "monster": {"type": "object", "fields": {
                "is_creature": boolean, "base_actions_per_second": number, "sight_range": integer, "wanders": boolean,
                "wander_distance_x": integer, "wander_distance_y": integer, "attacks_only_when_provoked": boolean,
                "never_attacks": boolean, "stands_still": boolean, "behavior": {"type": "list", "items": text}}},
            "can_move_on": {"type": "list", "items": text},
            **({"age_group": text} if younger else {}),
            "faction": {"type": "object", "fields": {"name": faction}},
            "spawn": {"type": "object", "fields": {
                "tries_per_second": number, "chance_one_in": integer, "first_try_is_certain": boolean, "weight": integer,
                "level_color": text, **({"hours": text} if raining else {})}},
        }
        objects = {name: kind for name, kind in fields.items() if name != "base"}
        difficulty = [{"difficulty": 2}, {"difficulty": 7}]
        write(root / "profile/schema/faction.jsonc", {"format": "tilewright.schema/1", "fields": {
            "hostile_up_to_reputation": integer,
            "parents": {"type": "list", "items": {"type": "object", "fields": {"faction": faction}}}}})
        for name, values in FACTIONS.items():
            write(root / f"defs/faction/{name}.jsonc", {
                "format": "tilewright.def/1", "type": "faction", "id": name, "fields": values,
            })
    if raining:
        for kind, all_of_them in (("calendar", CALENDARS), ("climate", CLIMATES), ("weather_area", AREAS)):
            write(root / f"profile/schema/{kind}.jsonc", {
                "format": "tilewright.schema/1", "fields": shape_of(list(all_of_them.values()))["items"]["fields"]})
            for name, values in all_of_them.items():
                write(root / f"defs/{kind}/{name}.jsonc", {"format": "tilewright.def/1", "type": kind, "id": name, "fields": values})
    if fighting:
        write(root / "profile/schema/level_table.jsonc", {"format": "tilewright.schema/1", "fields": {
            "highest_level": integer, "levels": {"type": "list", "items": {"type": "object", "fields": {name: integer for name in LEVELS[0]}}}}})
        write(root / "defs/level_table/levels.jsonc", {
            "format": "tilewright.def/1", "type": "level_table", "id": "levels", "fields": {"highest_level": len(LEVELS), "levels": LEVELS}})
    if lying:
        def shape(value):
            if isinstance(value, dict):
                return {"type": "object", "fields": {name: shape(one) for name, one in value.items()}}
            if isinstance(value, list):
                return {"type": "list", "items": shape(value[0])}
            return {bool: boolean, int: integer, float: number, str: text}[type(value)]

        for values in [*ITEMS.values(), *(FIGHTS.values() if fighting else ()), *(SHOTS.values() if shooting else ()), *(GEAR.values() if looking else ()), *(DYEING.values() if dyeing else ())]:
            for name, value in values.items():
                if name in ("base", "terrain"):
                    continue
                if isinstance(value, dict):
                    known = fields.setdefault(name, {"type": "object", "fields": {}}) or {"type": "object", "fields": {}}
                    known["fields"] |= shape(value)["fields"]
                    fields[name] = known
                else:
                    fields[name] = shape(value)
        if talking:
            fields["event"] = shape({"trigger": "", "dialogue": "", "option": "", "trade": ""})
            fields["quest"] = shape({"kind": ""})
            fields["drops_once_per_player"] = boolean
            if not shooting:
                fields["spell"] = shape({"mana": 0, "aim": "", "tiles": 0})
            if starting:
                fields["event"]["fields"]["does"] = text
                fields["name"] = text
            for kind, all_of_them in (("quest", QUESTS), ("dialogue", DIALOGUES), ("trade", TRADES), *((("trigger", TRIGGERS),) if starting else ())):
                write(root / f"profile/schema/{kind}.jsonc", {
                    "format": "tilewright.schema/1", "fields": shape_of(list(all_of_them.values()))["items"]["fields"]})
                for name, values in all_of_them.items():
                    write(root / f"defs/{kind}/{name}.jsonc", {"format": "tilewright.def/1", "type": kind, "id": name, "fields": values})
        if looking:
            write(root / "profile/schema/item_looks.jsonc", {"format": "tilewright.schema/1", "fields": shape(ITEM_LOOKS)["fields"]})
            write(root / "defs/item_looks/item_looks.jsonc", {
                "format": "tilewright.def/1", "type": "item_looks", "id": "item_looks", "fields": ITEM_LOOKS})
        if choosing:
            write(root / "profile/schema/look_choices.jsonc", {"format": "tilewright.schema/1", "fields": shape_of(LOOK_CHOICES | {"peoples": LOOK_CHOICES["peoples"][:1]})["fields"]})
            write(root / "defs/look_choices/look_choices.jsonc", {
                "format": "tilewright.def/1", "type": "look_choices", "id": "look_choices", "fields": LOOK_CHOICES})
        fields["count"] = integer
        fields["key"] = fields["starting_items"] = text
        fields["is_unpaid"] = boolean
        fields["weight_kg"] = number
        fields["treasure"] = shape({"list": ""})
        fields["container"] = shape({"kind": "", "max_weight_kg": 1.5} | ({"only_holds": ""} if fighting else {}))
        objects = {name: kind for name, kind in fields.items() if name != "base"}
        entry = {"item": text, "list": text, "count_up_to": integer, "artifact_chance_percent": integer}
        write(root / "profile/schema/treasure_list.jsonc", {"format": "tilewright.schema/1", "fields": {
            "picks_one": boolean, "entries": {"type": "list", "items": {"type": "object", "fields": entry}}}})
        write(root / "profile/schema/material.jsonc", {"format": "tilewright.schema/1", "fields": {"quality_percent": integer}})
        write(root / "defs/material/steel.jsonc", {
            "format": "tilewright.def/1", "type": "material", "id": "steel", "fields": {"quality_percent": 90}})
        for name, values in LISTS.items():
            write(root / f"defs/treasure_list/{name}.jsonc", {
                "format": "tilewright.def/1", "type": "treasure_list", "id": name, "fields": values,
            })
    write(root / "profile/schema/proto.jsonc", {"format": "tilewright.schema/1", "fields": fields})
    write(root / "profile/schema/object.jsonc", {"format": "tilewright.schema/1", "fields": objects})
    write(root / "profile/schema/zone.jsonc", {"format": "tilewright.schema/1", "fields": {
        "music": text, "light": integer, "sky_above": text, "weather": text, **({"difficulty": integer} if alive else {}),
        **({"weather_area": text} if raining else {}),
    }})
    for name, values in DEFINITIONS.items():
        write(root / f"defs/proto/{name}.jsonc", {
            "format": "tilewright.def/1", "type": "proto", "id": name, "fields": values,
        })
    write(root / "planes/overworld/plane.jsonc", {
        "format": "tilewright.plane/1", "id": "overworld", "kind": "shared", "chunk_size": SIZE, "default_zone": "town",
    })
    write(root / "planes/hall/plane.jsonc", {
        "format": "tilewright.plane/1", "id": "hall", "kind": "shared", "chunk_size": SIZE,
        **({"default_zone": "hall"} if raining else {}),
    })
    area = (lambda name: {"weather_area": name}) if raining else (lambda name: {})
    write(root / "planes/overworld/zones.jsonc", {"format": "tilewright.zones/1", "zones": [
        {"id": "island", "name": "Island", "properties": {
            "music": "calm.ogg", "light": 100, "sky_above": "open", "weather": "rain", **area("wood"), **difficulty[0]}},
        {"id": "town", "parent": "island", "name": "Test Town", **({"properties": area("village")} if raining else {})},
        {"id": "cellar", "name": "Secret Cellar", "properties": {"sky_above": "closed", **difficulty[1]}},
        *([{"id": "vault", "parent": "cellar", "properties": area("secret_vault")},
           {"id": "peak", "parent": "island", "properties": area("mountains")}] if raining else []),
        *([{"id": "isle", "parent": "island", "properties": area("isle")}] if freezing else []),
    ]})
    if raining:
        write(root / "planes/hall/zones.jsonc", {"format": "tilewright.zones/1", "zones": [
            {"id": "hall", "properties": {"sky_above": "open", **area("darkness")}}]})
        # The hut has a roof, and a floor above the meadow keeps the rain off three tiles.
        LEGEND["_"] = ("grass", "planks", "roof")
        chunks(root, "overworld", 1, "\n" + "\n".join(["." * 0, " " * 20 + "..."]))
    chunks(root, "overworld", 0, MEADOW, more=SECRETS, other=("island", lambda x, y: x >= SIZE) if raining else None)
    if freezing:
        chunks(root, "overworld", 0, WINTER, cx=CX + 5, zone="peak", other=("isle", lambda x, y: x >= SIZE))
    else:
        chunks(root, "overworld", 0, FIELD, cx=CX + 5, zone="peak" if raining else None)
    chunks(root, "overworld", -1, CELLAR, zone="cellar", other=("vault", lambda x, y: 30 <= x <= 34 and 25 <= y <= 27) if raining else None)
    chunks(root, "hall", 0, HALL)


if __name__ == "__main__":
    main()
