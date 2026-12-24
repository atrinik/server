"""Write the made-up world of the tests, which has no game content in it.

    python3 internal/world/testdata/generate.py DIRECTORY/town
    tilewright compile DIRECTORY/town DIRECTORY/pack
    cp DIRECTORY/pack/*.twpack internal/world/testdata/town.twpack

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


def write(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2) + "\n", encoding="utf-8")


def chunks(root, plane, level, picture, cx=CX, zone=None, more=()):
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
        if part == 0:
            objects += [{"at": [index, SIZE - 1], "proto": proto} for index, proto in enumerate(more)]
        used = sorted({name for row in rows for name in row} - {"."})
        terrain = {"floor": {"palette": {sign: name for name, sign in NAMES.items() if sign in used}, "rows": rows}}
        if any(map(any, heights)):
            terrain["height"] = {"rows": heights}
        if zone:
            terrain["zone"] = {"palette": {"z": zone}, "rows": ["".join("." if c == "." else "z" for c in r) for r in rows]}
        write(root / f"planes/{plane}/layers/{level}/{cx + part}_{CY}.jsonc", {
            "format": "tilewright.chunk/1", "plane": plane, "layer": level, "chunk": [cx + part, CY],
            "terrain": terrain, "objects": objects,
        })


def main():
    root = pathlib.Path(sys.argv[1])
    write(root / "world.jsonc", {
        "format": "tilewright.world/1", "profile": "profile/profile.jsonc", "planes": ["hall", "overworld"],
    })
    write(root / "profile/profile.jsonc", {
        "format": "tilewright.profile/1", "id": "atrinik", "version": "0.3.0",
        "projection": {"kind": "isometric", "tile_width": 48, "tile_height": 24},
        "render_layers": ["sys", "floor", "mask", "item", "item2", "wall", "living", "effect"],
        "ground_layers": ["floor", "mask"],
        "definition_types": {"proto": {"schema": "schema/proto.jsonc"}},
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
    write(root / "profile/schema/proto.jsonc", {"format": "tilewright.schema/1", "fields": fields})
    write(root / "profile/schema/object.jsonc", {"format": "tilewright.schema/1", "fields": {"direction": text}})
    write(root / "profile/schema/zone.jsonc", {"format": "tilewright.schema/1", "fields": {
        "music": text, "light": integer, "sky_above": text, "weather": text,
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
    })
    write(root / "planes/overworld/zones.jsonc", {"format": "tilewright.zones/1", "zones": [
        {"id": "island", "name": "Island", "properties": {
            "music": "calm.ogg", "light": 100, "sky_above": "open", "weather": "rain"}},
        {"id": "town", "parent": "island", "name": "Test Town"},
        {"id": "cellar", "name": "Secret Cellar", "properties": {"sky_above": "closed"}},
    ]})
    chunks(root, "overworld", 0, MEADOW, more=SECRETS)
    chunks(root, "overworld", 0, FIELD, cx=CX + 5)
    chunks(root, "overworld", -1, CELLAR, zone="cellar")
    chunks(root, "hall", 0, HALL)


if __name__ == "__main__":
    main()
