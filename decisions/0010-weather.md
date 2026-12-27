# ADR 0010: calendar, day and night, and weather

Status: design, 2026-12-26. The calendar, the weather and the ground are built in the server (row E3, see [As built](#as-built)), and so is what the weather does (row E4), which the climates of the real world have switched off. Players see none of it before the rows after that. It continues [Play one area](0007-play-one-area.md) and is about what the weather is, who knows it and what
it does. How it is drawn is a part of the Tilewright renderer with a design of its own; [For the drawing](#for-the-drawing) says what it gets.

It rains and snows for everybody at the same time and in the same places. Snow covers the ground and melts, rain leaves puddles that dry. Whoever comes later sees
the same as those who were there. For that the world gets a calendar with seasons, and day and night.

## Decisions by the owner, 2026-12-26

| Question | Decision |
| --- | --- |
| How often | Now and then: wet about a fifth of the time, in spells of 10 to 30 minutes, more often light than heavy. Snow and puddles stay for a while. Deserts stay dry, cold regions get snow instead of rain |
| Seasons | Yes, by a calendar of the game. Some planes of existence may have another one |
| Calendar | As in Classic: a day lasts 75 real minutes, a month has 28 days, a year is 17 and a half real days |
| Effects on play | Real ones, for players and creatures: slower in deep snow, shorter sight in fog and storms, cold, and fire and frost. The owner tries the strengths before they go in |
| Cold | Makes tired and is never deadly |
| Foresee it | One sees it coming a minute or two before, and people can be asked about the next hours |
| Change it | Rare scrolls, from chests, strong creatures and quests. About 10 minutes, once an hour for each area, never in towns, and everybody there is told who did it |
| Light snow | Thin first, then white: it lies as a thin layer, and closes to white where it is deep enough to slow people down. So one sees where walking gets slower |
| Footprints | Only looks. Pages draw them for whom they see. Nobody can be followed by them |

## Most of it is worked out, not kept

**The time of the game, the weather and the snow on the ground follow from the clock, a secret and the content.** The server works them out whenever it needs them. So nothing of it is saved, and after a
restart the storm goes on and the snow lies where it lay. While the server is off, time goes on.

The secret is 32 random bytes in the operator's state directory, made once. Each decision about the weather is taken from a keyed hash (HMAC-SHA-256) of the area, the kind of decision and the number of the window. So nobody
can work out the weather to come from the weather they have seen, and no page gets the secret.

What players have called with scrolls is the exception. It is only in memory. [Below](#calling-the-weather) is what that means.

## Calendar

What Classic does is written down in the web client's `docs/wire/sky.md`. From there:

| | In the game | Real time |
| --- | --- | --- |
| minute | | 3.125 s |
| hour | 60 minutes | 3 minutes and 7.5 s |
| day | 24 hours, light from 6 to 18 | 75 min |
| month | 28 days | 35 hours |
| season | 3 months | 4 days 9 hours |
| year | 12 months | 17 and a half days |

- **The game's time is counted from a fixed moment in UTC.** The server reads the computer's clock once, when it starts, and then counts by a clock that nobody can set. So time never goes back while it runs. Whoever
  sets the computer's clock back while the server is off sets the game back as well.
- **The moon** takes a month, is new on the first day and full on the 15th, as in Classic. It only matters for the light.
- **The seasons** are winter in months 12, 1 and 2, then spring, summer and autumn. The sun stands lowest in months 12 and 1, as in Classic, but always rises at 6 and sets at 18.
- **Names of months and seasons** are texts of the content. The content already speaks of a "Season of the Blizzard", when a cave in Morliana is said to open. That becomes winter. The owner has chosen the others: Season of the Blossom, of the Sun and of the Falling Leaves. The months
  are Deepfrost, Icebreak, Seedtime, Blossom, Greenleaf, Highsun, Haymonth, Goldfield, Applefall, Redleaf, Mistfall and Longnight.
- **Night hides nobody** under the open sky, as in Classic. It changes the light.
- **The hours of creatures begin to count** in a world whose content names a calendar. There are 107 entries for creatures with hours, such as those that appear only between 19 and 7. Until now the server ignores
  them. When its hours are over, a creature stays as long as it fights, talks or trades with somebody, and leaves once no player sees it.

### Other planes

A calendar is a definition in the content, `calendar`, and each plane can name one. Without one a plane has that of the world. Such a definition has the length of a day, how many
months a year has, their names, the temperature of each month, and optionally a fixed hour or a fixed month. So a plane can have eternal night, a day of ten minutes or no winter.
All count from the same moment, and a month always has 28 days.

**The colours of a sky** belong to it as well, because a strange plane looks strange first by its light. The first ones are proposed in row E5 and shown to the owner. Candidates are
Everlink, the Bone Cairn with its fog and the desert plane. Many planes in the data are only houses, mines and ships of the ordinary world. They keep its calendar.

## Areas and climates

The world has 383 zones in 56 regions. Weather by zone would be too small: it would stop at a garden fence.

- **A weather area** is a definition of the content with a climate. Zones name it by a new field, `weather_area`, which the conversion sets from the region by a list
  kept by hand. About 25 areas are enough for the world. Zones without one, such as cellars, have no weather.
- **A town is an area of its own** that follows the one around it: `follows` names it. Both have the same ordinary weather. What somebody calls outside stays outside,
  also at the gate.
- **A climate** says how much warmer or colder it is than the calendar's month, how likely a spell is in each season, and which kinds there are.

| Climate | Where | Temperature against the calendar | Wet |
| --- | --- | --- | --- |
| mild | Strakewood, Brynknot, Asteria, Greyton, Eld Woods | as it is | a fifth of the time |
| warm | The Deserted Island, Incuna, the southern shores | 8 °C more | a fifth, never snow |
| foothills | Around the mountains, by hand | 10 °C less | a fifth |
| cold | The Giant Mountains, Morliana, Lyondale, Mount Winter | 22 °C less | a third, nearly always snow |
| dry | Deserts, Berri Lur | 12 °C more | one or two parts in a hundred |

**The temperature** follows from the calendar and the climate alone, in whole degrees. The world's calendar gives each month a number, reached in its middle: -3 in the first, then -1, 4, 9, 14, 18, 19, 17, 13, 8, 3 and -1. In
between it goes a little each day. At noon it is 4 degrees more and at midnight 4 less. The hours from 0 to 23 add -4, -4, -3, -3, -2, -1, 0, 1, 2, 3, 3, 4, 4, 4, 3, 3, 2, 1, 0, -1, -2, -3, -3, -4. On day *d*, counted from 0, a month with the number *b* takes *a* from the month before and is at
(*a* × (14 - *d*) + *b* × (14 + *d*)) / 28 up to day 13, and from day 14 on goes to the next one, *c*, by (*b* × (42 - *d*) + *c* × (*d* - 14)) / 28. **Divisions round down, also below 0**, so -7 / 2 is -4. Go and JavaScript cut towards 0 by themselves, so the specification has examples below 0. So Brynknot has between -7 °C and 23 °C, and the mountains between -29 °C and 1 °C. The page has the same table and
works out the temperature by itself.

**What Classic's maps say:** 40 maps have light snow and one has fog. In the converted world these are eight zones: seven in the Giant Mountains, in Morliana and on Lyondale, and the Bone Cairn. The snow
becomes the cold climate. There the sky clears at times, which Classic never does, but snow lies all year. The fog becomes a climate that always has it, also under a roof. The field `weather`,
which pieces already carry, stays until no page reads it any more.

## Weather over time

At any moment an area has a strength from 0 to 100 for each of rain, snow and fog, 0 for what is not there, and a wind with a direction in the world and a strength. So there can be snow with fog. **A storm** is
rain or snow of at least 75, with a strong wind.

1. **Rain and snow.** For each area the time is cut into windows of 50 real minutes. For each window it is decided whether there is a spell in it, when it begins, how long it takes, how strong it gets and the wind. A spell lasts 10 to 30
   minutes and never leaves its window. With a chance of one half this makes a fifth of the time. Seven of eight spells have a strength from 15 to 65, the eighth is a storm from 75 to 100.
2. **Snow falls** if it is below 1 °C when the spell begins, otherwise rain. One spell is never both.
3. **Fog** is decided by itself, once for each day of the game: in autumn on two of five days, otherwise on one of eight, and never in the climate `dry`. It begins between 3 and 6 in the morning, stays 2 to 4 hours, which is 6 to 12
   real minutes, and has a strength from 30 to 90. It does not count as wet.
4. **It never switches on at once.** Clouds and wind come 2 minutes before, the first drops or flakes 1 minute before it is at its strength. At the end it fades for 1 to 2 minutes.
5. **Neighbouring areas** do not know of each other. Where two meet, what falls, fog and wind fade over 24 tiles, and what lies on the ground changes within 4, so that nobody is slowed where no snow is seen. A line between snow and
   green meadow still looks odd in spring. So the content puts `foothills` between the mountains and the plain.
6. **Lightning** strikes in storms with rain every 10 to 60 seconds, over a tile of the area under the open sky, never over ground of a hidden room. The server tells the tick to all in the area, so that everybody sees the same flash, and the tile only to pages that have been told of its piece. It harms nobody. The page leaves flashes out for whoever has chosen calm
   effects.

**How it is told.** An area has a line through points for each of rain, snow, fog and wind. A point says: at this tick this strength. A line of its own for each, because fog and rain come and go independently. The direction of the wind turns the shorter way round. Between two points it goes straight, rounded down to whole numbers, and **after the last one it stays as it is**. So a page
that has only the point where the rain reached its strength shows steady rain and knows nothing of its end. The point where the fading begins and the one where it is over are told 2 minutes before the
fading begins, so a page knows 4 minutes ahead at most, and only once an end is near. That is about what a player sees from the sky as well.

## Snow and water on the ground

Each area has two numbers from 0 to 100,000: how deep the snow is and how wet the ground is. **Every 100 ticks, 5 seconds, both change by a rule with whole numbers.** The server and every page follow the same rule, so
nothing has to be sent while it snows or melts. The steps are applied in this order, and at the end both numbers are kept within 0 and 100,000.

| When | Change in one step | So |
| --- | --- | --- |
| Snow falls with strength *s* | snow + 4 × *s* | Heavy snow is at its deepest after 24 minutes, light snow of strength 30 reaches a quarter after 18 |
| Rain falls with strength *s* | wet + 8 × *s*, snow - 4 × *s* | The ground is wettest after 10 minutes of heavy rain |
| Neither falls, and no snow is melting | wet - 250, above 15 °C - 500, at 0 °C and below - 50 | Puddles dry in about half an hour. Ice stays longer |
| No snow falls, at *t* degrees above 0 | snow - 40 × *t*, and half of what has melted is added to wet. So a thaw leaves puddles | At 5 °C the deepest snow is gone after 35 minutes |
| Snow above 12,000 | snow - 1 - a thousandth of what is above | It settles to a thin layer, which stays in frost. What is above is half as much after an hour |

**How deep snow looks.** Thin snow may stay as long as it likes, because it grows from the walls, trees and stones, and looks right at every depth. Where walking gets slower, the ground is closed.

| Depth | What one sees |
| --- | --- |
| up to 3,000 | From bare ground to the thin layer |
| up to 20,000 | The thin layer, a little more with depth |
| up to 30,000 | It closes, from the walls towards the middle of the way |
| from 30,000 | Closed white, and slower. At 60,000 and 85,000 thicker by its tone, with deeper prints |

On `hard` ground snow counts with half its depth, so a road slows only from 60,000. It closes at 30,000 like the rest, but is drawn as trodden grey.

A year by these numbers, worked out with a small script. Bare is less than 3,000, and puddles count from a wetness of 30,000:

| | Rain or snow falls | Bare | Thin or closing | Closed, slower | from 60 % | from 85 % | Puddles |
| --- | --- | --- | --- | --- | --- | --- | --- |
| mild, winter | 21 % | 37 % | 39 % | 24 % | 6 % | 2 % | 26 % |
| mild, spring | 21 % | 98 % | 2 % | 1 % | 0 % | 0 % | 30 % |
| mild, summer | 19 % | 100 % | 0 % | 0 % | 0 % | 0 % | 18 % |
| mild, autumn | 21 % | 97 % | 2 % | 1 % | 0 % | 0 % | 25 % |
| foothills, winter | 19 % | 7 % | 26 % | 67 % | 22 % | 5 % | 0 % |
| foothills, spring | 20 % | 46 % | 19 % | 35 % | 13 % | 2 % | 17 % |
| foothills, summer | 22 % | 100 % | 0 % | 0 % | 0 % | 0 % | 32 % |
| foothills, autumn | 20 % | 40 % | 27 % | 33 % | 7 % | 2 % | 16 % |
| cold, winter | 33 % | 1 % | 6 % | 93 % | 58 % | 19 % | 0 % |
| cold, summer | 33 % | 0 % | 6 % | 94 % | 59 % | 19 % | 0 % |

Without the settling, Brynknot would lie under the deepest snow for most of the winter, and everybody would be a quarter slower for days. The numbers are a beginning. Row E3 prints this table for the real world, and the owner sees it.

**Which ground takes it** is a field of the ground in the content, `weather_ground`, next to its other properties:

| Value | Which | |
| --- | --- | --- |
| `soil` | grass, fields, sand, leaves | Snow covers it, water makes it dark and leaves puddles in places |
| `hard` | stone, roads, wood, bridges | Snow covers it as well, but trodden: it slows only half as much. Puddles in hollows |
| `path` | the 21 kinds of snow path | Always kept clear. Nobody is slowed there |
| `snow` | the kinds of snow and ice that authors have laid | Always white, and never melts. Counts as 30 % deep, or as deep as the snow of the area if that is more |
| `water` | water, swamp | Neither. Drops make rings |
| `none` | lava, fire, oil, and everything without a value | Neither |

The page works out the pattern by itself: where drifts and puddles are comes from the place in the world, so that everybody sees the same ones. **Footprints** come from the people that a page sees. The server does not keep them. They fade after about 10 minutes and under fresh snow, and whoever comes later sees none.

**After a restart** the server begins 35 hours back, with the snow that the climate usually has, and applies the rule up to now. That is 25,200 steps for each area. Because snow settles and water dries, a wrong beginning is forgotten before
that. In the script not one of 60 comparisons showed a difference. A test repeats them with the real rule.

## Under the open sky

Weather only reaches tiles under the open sky: the zone's `sky_above` is `open` or `linked`, and neither a roof nor the ground of a higher level lies over the tile. The server finds these
tiles once while loading, a bit for each. The page uses the same rule on its pieces, and hears rain indoors. Ground of a hidden room that lies above such a tile does not count, for anybody: a page does not know it and draws the
rain there, and a dry spot would tell of the room.

Under a tree or beside a wall one is outside. Caves and closed rooms have no weather, with one exception: a climate can say that it holds under roofs too, for the fog in the Bone Cairn. That fog has strength 40, which shortens nobody's sight.

## What it does

All effects belong to a character or creature that is under the open sky. None of them kills, and none works in an area whose definition has `is_gentle`, which the Deserted Island gets, so that nobody
meets them before the first village.

### Slower in deep snow

| Snow, where the ground holds it | Speed |
| --- | --- |
| below 30 % | as always |
| from 30 % | 10 % less |
| from 60 % | 15 % less |
| from 85 % | 25 % less |

- These are steps of 5 %, as for heavy loads, so the game needs no new speeds. On `hard` ground snow counts with half its depth, so a road never slows by more than 10 %.
- The server looks once a second at the tile of each character and changes the speed with the message that already exists for loads. So a page needs nothing new to walk right.
- What slows one is added up: load, snow and cold. Together it never gets below half of the speed.
- Creatures are slowed by the same table, except those that fly, and those that the content marks as at home in snow.

### Shorter sight

In fog and storms, players and creatures come into sight from closer by. Up to fog of strength 40 it is 18 tiles as always. Above, with strength *s*, it is 18 - (*s* - 40) × 3 / 20, the division rounded down: 15 at 60, 12 at 80 and 9 at 100. A storm counts like fog of its strength minus 20. If there are both, the stronger one counts.

- Between two, the shorter distance of both counts. So nobody is seen by someone they cannot see.
- It holds for people, creatures, what flies, things that lie there, chests and the state of doors. If things were told from afar, loot that appears would show that somebody is there. Ground and walls are
  in the pieces and stay visible.
- **It holds for every rule that asks who sees whom**: noticing, following, choosing a target, and what a shot in a direction hits. Otherwise a hit out of nowhere would show who stands in the fog.
- When the distance changes, the server looks again at things and doors too, for those as well who stand still.
- At the edge nothing flickers, because somebody who goes out of sight already stays for a quarter of a second.
- The page draws the fog so that it closes at that distance. It gets the distance from the strengths by the same rule.
- A target that gets lost in the fog is lost, for both sides.

### Cold

A character has a number for how cold it is, from 0 to 100, which only its player sees. It moves towards a goal, which follows from how cold it feels:

*felt* = temperature + warmth of the clothes, less 5 while rain or snow of at least 20 falls, and less another 10 in a snow storm.

| Where | Goal | How fast |
| --- | --- | --- |
| Under the open sky, *felt* below 0 | 10 for each degree below 0, at most 100 | 1 in 5 seconds, twice that in a snow storm. So 0 to 100 takes 8 minutes, or 4 |
| Under the open sky, otherwise | 0 | 1 in a second |
| Indoors and in caves | 0 | 2 in a second |
| Within 3 tiles of a fire, also outside | 0 | 4 in a second |

- **Clothes have a warmth**, a new field of the content. All that one wears together gives at most 30. Fur and wool give much, leather some, metal none. A *fire* is a thing that burns and that the content marks: campfires, braziers, hearths. Not a
  torch in the hand.
- With warm clothes, 30, nobody gets above 50 outside a snow storm, not even in the mountains at night: -29 + 30 - 5 is 4 degrees below 0, so the goal is 40.
- What a new character wears gets a warmth of 8. In Brynknot's coldest night with snowfall that is -7 + 8 - 5, also a goal of 40. Only a snow storm there makes it cold. A test holds that against the
  climate and the starting items, in every weather. Warm clothes for a little money at the tailor belong to row E6.

| Cold | What it does |
| --- | --- |
| from 50 | Health and mana do not come back while under the open sky. Sitting does not help either |
| from 80 | Also walks and strikes 15 % slower |

- **It takes no health and never kills**, whoever waits and whoever loses the connection.
- The page says it in words the first time, with what helps.
- Creatures do not get cold. They live there.
- It is not saved with the character. The server remembers it for 10 minutes after somebody has left, so logging in again does not warm anybody. Only a restart does.

### Fire and frost

| | From strength 30, under the open sky |
| --- | --- |
| Rain, storm | Harm by fire up to 20 % less, by lightning up to 10 % more. **An open flame in the hand**, such as a torch, goes out after 1 to 3 minutes: it is taken off, as when somebody puts it out. While it rains outside, lighting it is refused with a reason. Lanterns go on |
| Snow, snow storm | Harm by frost up to 10 % more, by fire up to 10 % less |

What counts is the weather where the one stands who is hit. The strengths apply to players and creatures alike. Fires that belong to the world go on burning.

## Asking, and calling the weather

**People can say what comes.** A talk gets a new step, `tell_weather`. The server chooses among the texts that the content has for the weather there is, and for what comes in this area within the next three game hours, about ten real minutes: nothing, rain,
snow, a storm, fog. The first is a fisherman in Brynknot. The owner sees the texts. What somebody will call later is not known to anyone.
First they say what there is now: `now_rain`, `now_snow`, `now_storm` or `now_fog`. Then what comes: a storm before anything else, or else what begins first. If nothing else does, they say whether what there is ends within those hours
(`ends`) or not (`stays`), which more of the same counts as, and under a clear sky `nothing`. The content has one text for each, in `forecast` of the step. A world with a text missing does not load. What somebody has called looks to them like any other weather that ends soon, and they do not know of what comes after it. Whoever asks indoors hears `nothing`, but only people outside should have this step.

### Calling the weather

Three scrolls: of rain, of snow and of a clear sky. They are read like others, and are in lists of their own that no trader may use, checked like the special dyes.

- It takes the usual 2 minutes to come, stays 10 and fades. The ordinary weather is left out meanwhile. When the call is over, the page is told what the ordinary weather is by then. A spell that is under way comes in within a minute.
- What there is goes in the first minute, and what is called comes in the second. So it never rains and snows at once.
- **Snow in summer** is possible: nothing melts while it falls, so after 10 minutes it lies about 30 % deep, and just begins to slow. At 19 °C it is gone after 3 minutes.
- The climate `dry`, places under a roof, towns and gentle areas refuse all three. A climate refuses if the content gives it `cannot_be_called`, a town by its `is_town`.
- Each area is for itself: a call never passes to an area that follows this one, or that this one follows. The northern sea follows Lyondale without being a town, and can have a call of its own.
- **Once an hour** for each area, and by one character once an hour anywhere. Whoever tries earlier is refused and keeps the scroll. The refusal says how long it still takes.
- **Everybody in the area who is under the open sky is told**: "Mira has called the snow." The strength is 60, never a storm, so nobody can trap others in a blizzard.
- It is only in memory. A restart ends it, with the snow that only it has brought and with the hour of waiting. A restart is announced and rare, so this costs a scroll at most now and then.

## Messages

`FEATURE_WEATHER`, the next free number. It needs only `FEATURE_WORLD`. How cold one is needs `FEATURE_FIGHTING` as well, and the scrolls `FEATURE_ITEMS`. The fields get their numbers in row E2.

| Message | What it says |
| --- | --- |
| `Calendar`, on entering a plane | How many ticks a day has and the tick of the last midnight, day, month and year, the names of month and season, the temperature of the months, a fixed hour or month if there is one. The colours of a strange sky follow with row E5, when they are known |
| `Weather`, for areas | For each area: its name as in the pieces, how much warmer or colder it is, whether its weather also holds under roofs, whether snow slows and fog shortens sight there, the points of its four lines, and snow and wetness with the tick that they belong to. Later only new points, which follow the known ones, so that nothing changes about ticks that have passed. When somebody calls the weather, the area is told anew as a whole |
| `Lightning` | Tick and area of a flash, and its tile if the page knows the piece |
| `WeatherCalled` | Who has called what |
| `Own` | Two new fields: how cold, and the goal that it moves to |
| `Refused.Reason` | The weather was called not long ago, with the time until it is possible; not in this area; too wet for a flame |

Ticks begin at 0 with each start of the server. The last midnight and the beginning of a spell can lie before that, so these fields can be negative.

**What a page is told, and what not**

- Only areas in pieces that it has been told of. The area of a tile comes from its zone in the piece, so nothing is said about tiles that the page does not know. An area that exists only in a hidden room is told with that room.
- A change is told **2 minutes before it begins**. Not how long a spell lasts, nor the next one. A page that is changed learns nothing that others cannot see.
- Whoever comes later gets for each line the same points as everybody else, from the last one before now on, and snow and wetness as they are. It takes about 100 bytes for each area.

**Older pages** see no weather. Everything else works for them: speed is told as always, and whoever is out of sight in fog is not told. They do not learn why. **Older servers** send no calendar, and the page stays at noon as today.
**An older world** has no areas, and then the server has neither weather nor effects. So the effects cannot come before the content that says where they belong.

## For the drawing

Agreed with the Tilewright coordinator on 2026-12-26. For each area in view the page gives the renderer the strengths of rain, snow and fog, the wind, one depth of snow and one wetness, worked out from the
messages by the rule above. Nothing is told for each tile but its area and its kind of ground.

- **At most 8 areas in one view.** The content's check counts them.
- **Drifts, the shape of puddles, snow on roofs and trees, and shelter under trees** are made by the renderer, from the place in the world. Puddles come later and dry later than the wetness, by a fixed rule.
- **How deep snow looks** follows the table above. The ground closes at exactly the depth where walking gets slower, except on `hard` ground.
- **The steps at 30, 60 and 85 %** where snow slows are seen in its tone and in the depth of the prints. Whoever changes the steps tells the renderer's side.
- **The page has a table of its own** for how each ground looks when white or wet, by its picture. A check in the content compares it with `weather_ground`, so that nothing looks white that holds no snow.
- **People, creatures and things to pick up** stay free of snow, so that they are always found.
- **Footprints** come only from people whom the page has just drawn. Somebody who goes out of sight stays in the page's list for a quarter of a second and must leave none. So prints never show anybody who is hidden.
- **The rule from ticks to amounts** belongs to the specification in `protocol`, with examples, so that a desktop client shows the same.

## What it costs

| | Estimate for 500 players |
| --- | --- |
| Weather and ground of 25 areas | One step of the rule every 5 seconds each: nothing that can be measured |
| Speed, cold and open sky for each character | A few comparisons once a second: for all players in the same tick, for creatures spread over 20 |
| Sight | One more number to compare for each pair that is compared today. In fog there is less to tell |
| Sent | About 20 bytes for each point and page, some six points for each spell and area |
| Memory | A bit for each tile. Loading looks at each tile once more |

The goal stays that of 0006. Row E3 and E4 measure it with 500 players in a snow storm and in fog.

## Trying it out

The operator can start a server at any moment of the calendar, with `-date`, and with any weather, with `-weather=AREA,RAIN,SNOW,FOG` or `-weather=AREA,RAIN,SNOW,FOG,DEPTH`, where the last is how deep snow lies at the beginning. Both are for trying out and say so in the log. Only what the operator starts can have them, no player. The command-line client shows
date and weather with `weather`, and cold with `self`.

## As built

What row E3 has decided beyond the design:

- **A calendar lists its planes.** The world format has no properties for a plane, so a calendar of other planes names them in a list `planes`, with an optional `fixed_hour` and `fixed_month`. The one with
  `is_of_the_world` counts for all others. All begin at the same moment. The content has only the calendar of the world so far.
- **An area has one calendar.** One that lies on planes with different calendars is refused, and an area that takes its weather from another one needs the same climate and calendar.
- **Wind** blows only with a spell: 10 to 50, and 70 to 100 in a storm. It is part of the spell, so it stays in the window as well.
- **What the ground of a hidden room covers** counts as open, and so does what an unreachable level covers, because pages know neither.
- **The secret** is a file of 32 random bytes in the state directory, made at the first start. A backup does not have it. After a loss the weather is another one, and nothing else.
- **`-weather`** lasts as long as the server runs, and is for the named area alone, not for those that take their weather from it.
- **Creatures with hours** in places where nobody was: only tries within their hours count, so nobody finds more in the evening than if they had been there all day.

A year of the real world by the server's own rule, with the calendar that row E5 brings, over five years (`TestRealYear`). Asteria stands for all mild areas, with the forests, towns and the sea:

| | Rain or snow falls | Storm | Bare | Thin or closing | Closed | from 60 % | from 85 % | Puddles | Degrees |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| mild, winter | 20 % | 2 % | 39 % | 33 % | 28 % | 7 % | 1 % | 28 % | -7 to 5 |
| mild, spring | 19 % | 2 % | 97 % | 2 % | 1 % | 0 % | 0 % | 22 % | -3 to 19 |
| mild, summer | 20 % | 3 % | 100 % | 0 % | 0 % | 0 % | 0 % | 21 % | 11 to 23 |
| mild, autumn | 21 % | 3 % | 96 % | 3 % | 1 % | 0 % | 0 % | 27 % | -3 to 19 |
| dry, winter | 1 % | 0 % | 100 % | 0 % | 0 % | 0 % | 0 % | 1 % | 5 to 17 |
| dry, spring | 2 % | 0 % | 100 % | 0 % | 0 % | 0 % | 0 % | 1 % | 9 to 31 |
| dry, summer | 1 % | 0 % | 100 % | 0 % | 0 % | 0 % | 0 % | 1 % | 23 to 35 |
| dry, autumn | 2 % | 0 % | 100 % | 0 % | 0 % | 0 % | 0 % | 2 % | 9 to 31 |
| warm, winter | 20 % | 2 % | 100 % | 0 % | 0 % | 0 % | 0 % | 26 % | 1 to 13 |
| warm, spring | 20 % | 2 % | 100 % | 0 % | 0 % | 0 % | 0 % | 22 % | 5 to 27 |
| warm, summer | 20 % | 2 % | 100 % | 0 % | 0 % | 0 % | 0 % | 18 % | 19 to 31 |
| warm, autumn | 20 % | 2 % | 100 % | 0 % | 0 % | 0 % | 0 % | 21 % | 5 to 27 |
| foothills, winter | 20 % | 2 % | 0 % | 29 % | 71 % | 23 % | 6 % | 0 % | -17 to -5 |
| foothills, spring | 20 % | 2 % | 45 % | 23 % | 32 % | 9 % | 2 % | 19 % | -13 to 9 |
| foothills, summer | 20 % | 3 % | 100 % | 0 % | 0 % | 0 % | 0 % | 25 % | 1 to 13 |
| foothills, autumn | 19 % | 2 % | 42 % | 23 % | 35 % | 9 % | 2 % | 15 % | -13 to 9 |
| cold, winter | 33 % | 4 % | 0 % | 4 % | 96 % | 55 % | 14 % | 0 % | -29 to -17 |
| cold, spring | 33 % | 4 % | 0 % | 2 % | 98 % | 56 % | 15 % | 0 % | -25 to -3 |
| cold, summer | 33 % | 3 % | 0 % | 3 % | 97 % | 55 % | 14 % | 0 % | -11 to 1 |
| cold, autumn | 33 % | 4 % | 0 % | 4 % | 96 % | 56 % | 15 % | 0 % | -25 to -3 |

The Bone Cairn has fog all year, and nothing else.

**Measured** on 2026-12-26 with `play-load`, 500 players for 45 seconds, twice each, in the real world with a thunderstorm and fog everywhere, against the server without weather:

| | Half of the ticks within | 99 of 100 within | Longest | To each player |
| --- | --- | --- | --- | --- |
| walking, before | 3.4 and 3.5 ms | 5.7 and 6.2 ms | 7.5 ms | 5.9 kB/s |
| walking, with weather | 3.6 ms | 6.0 ms | 8.0 ms | 5.9 kB/s |
| on one spot, before | 4.4 and 4.5 ms | 5.3 and 5.4 ms | 6.2 ms | 185.8 kB/s |
| on one spot, with weather | 4.4 and 4.5 ms | 5.4 ms | 6.3 ms | 185.8 kB/s |

The weather itself takes less than 0.05 ms of a tick. No connection was lost. The computer was quiet, but for half a minute of small tests during the first runs. The second ones gave the same.

What row E4 has decided beyond the design:

- **Only an area whose climate chills makes tired and numb.** Whoever comes from the mountains to a gentle area, or under a roof, is as before at once, and gets warm by and by.
- **Cold hands** make shots and spells take 15 % longer as well, not only strikes.
- **Harm grows evenly with the strength** from 30 on: a fifth of the rain's strength less by fire and a tenth more by lightning, a tenth of the snow's more by frost and less by fire. It counts before what protects one, and
  poison and the like stay as they are.
- **Only rain puts out flames.** Snow does not. The time begins anew when one has been in the dry. A torch that is cursed stays in the hand, and goes on burning.
- **A fire warms** on the same level, and only if nothing is in between. One in a hidden room that the character has not found does not, or it would give the room away.
- **Dying does not warm.** One wakes up at the safe place, which usually is indoors.
- **Creatures in snow** look for their ways as always and take shorter steps. Whatever flies is not slowed. What is at home in snow is a new field of the content, `is_at_home_in_snow`, on a definition or on a single creature in a spawn point.
- **What the snow slows and the fog hides follows from the ground on top**, also in a hidden room under the open sky.
- **Without any switch the server does not look at the weather at all.** Three games of two minutes, with 40 players who walk and attack at random in a snow storm, tell every page exactly the same as version 1.58.0, but for the fingerprints that differ with each start.

The table of fights near Brynknot (`TestRealFights`), for a player with new equipment, each 500 times. Creatures there do no harm by fire, frost or lightning, so rain and snow alone change nothing but chance:

| | Dry | Heaviest rain | Cold hands | Weapon of fire | Weapon of fire in the heaviest rain |
| --- | --- | --- | --- | --- | --- |
| big rat, level 3, against level 3 | wins 100 %, 32 s | 100 %, 32 s | 99 %, 37 s | 100 %, 32 s | 99 %, 40 s |
| giant frog, level 4, against level 5 | wins 97 %, 37 s | 98 %, 37 s | 87 %, 42 s | 99 %, 37 s | 72 %, 45 s |
| Fahrgorm, level 6, against level 3 | wins 76 %, 117 s | 74 %, 117 s | 21 %, 124 s | 76 %, 116 s | 6 %, 131 s |
| Thrakir, level 7, against level 3 | wins 98 %, 104 s | 98 %, 104 s | 77 %, 116 s | 97 %, 104 s | 39 %, 122 s |

**Measured** on 2026-12-26 with `play-load`, 500 players for 30 seconds, twice each except for the fights. *Off* is the real world with a thunderstorm and fog. *On* is the same world with all switches on, in deep snow with a snow storm and the thickest fog:

| | Half of the ticks within | 99 of 100 within | Longest | To each player |
| --- | --- | --- | --- | --- |
| walking, version 1.58.0 | 3.5 and 3.6 ms | 7.7 and 7.1 ms | 9.0 ms | 6.2 and 6.1 kB/s |
| walking, off | 3.6 and 3.7 ms | 5.9 and 9.1 ms | 10.8 ms | 6.1 kB/s |
| walking, on | 3.0 and 3.2 ms | 6.0 and 8.3 ms | 19.7 ms | 3.5 kB/s |
| on one spot, version 1.58.0 | 4.6 and 4.5 ms | 7.2 and 5.7 ms | 9.1 ms | 185.7 kB/s |
| on one spot, off | 4.6 and 4.5 ms | 7.4 and 5.7 ms | 8.8 ms | 185.7 kB/s |
| on one spot, on | 4.4 and 4.3 ms | 6.9 and 5.7 ms | 8.3 ms | 185.7 and 185.8 kB/s |
| fights, version 1.58.0 | 4.0 ms | 5.3 ms | 6.3 ms | 14.5 kB/s |
| fights, on | 4.2 ms | 7.0 ms | 9.5 ms | 12.9 kB/s |

No connection was lost. The computer was not all quiet, so the longest ticks say little. In many short runs in turns the loop on one spot takes some 5 % more than version 1.58.0 with all switches off.

## What goes in which order

| | Repository | What | After | Try it |
| --- | --- | --- | --- | --- |
| E1 | `content` | Calendar with names, climates with their switches for effects, areas, `weather_ground`, `warmth`, fires and open flames; the eight zones; a small world for tests with a mild and a cold area, a house and a cave. Checks: each ground and outdoor zone has a value, at most 8 areas in one view, `weather_ground` fits the page's table, clothes of new characters are enough in Brynknot | This design. Names shown to the owner | The report lists areas, climates and grounds |
| E2 | `protocol` | `FEATURE_WEATHER`, and the rule for snow and water in words with examples that both sides test | This design, agreed with the renderer | As P1 |
| E3 | `server` | Calendar, hours of creatures, weather, ground; the new fields of zones and grounds in the rules for pieces; telling it; `-date` and `-weather` | E1, E2 | The command-line client sees rain come and snow melt. A table of a whole year |
| ER | Tilewright | Rain, snow, fog, snow on the ground, puddles, footprints | Its own design | Pictures and a film for the owner |
| EW | `web-client` | Day and night by the calendar, date, weather, sounds | E3, ER | **Stand in Brynknot while it begins to snow** |
| E4 | `server` | Speed, sight, cold, fire and frost, each with a switch in the content's climates, all off | E3 | The command-line client gets cold and warms up. Fights in the table of S8 with and without rain |
| E5 | `content` | Weather in the real world, without effects; sky of the first strange planes | EW released, planes shown to the owner | **Walk from Brynknot into the mountains** |
| EC | `web-client` | How cold one is, why one is slower, the fog that closes at the right distance | E4 | The owner tries the strengths |
| E6 | `content` | Effects on, warm clothes at the tailor | EC released, strengths agreed | **A winter's walk with and without a cloak** |
| E7 | `server`, `content`, `web-client` | The scrolls and the fisherman | E6. Words shown to the owner | **Call the snow** |

E1, E2 and the renderer's part can be made at the same time, once the owner has said yes to this design and to the pictures of the drawing. The real world names no calendar before E5, so until then nothing changes there, and no creature keeps
hours that a page cannot show. After E5 the world has weather to look at. What it does to players comes later and by itself, because it needs trying out. Classic's maps and its live server do not change.

**Later, each by itself:** the cave in Morliana that opens in winter; feasts by the calendar; crops and plants by season; lightning that strikes; books and signs with the date.

## Smaller open points

| Point | Default until decided |
| --- | --- |
| Is one long night of 37 minutes too long for somebody who plays an hour? | As in Classic. The page makes nights bright enough to play, as today |
| Does weather count in fights between players, once there are any? | Yes, the same for both |
| Can a creature flee into a house from the storm? | No |
| Are there rainbows? | That belongs to the renderer |
