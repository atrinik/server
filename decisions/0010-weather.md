# ADR 0010: calendar, day and night, and weather

Status: design, 2026-12-26. Nothing of it is built. It continues [Play one area](0007-play-one-area.md) and is about what the weather is, who knows it and what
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

## Most of it is worked out, not kept

**The time of the game, the weather and the snow on the ground follow from the clock, a secret number and the content.** The server works them out whenever it needs them. So
nothing of it is saved, and a restart changes nothing: the storm goes on, and the snow lies where it lay. While the server is off, time goes on. The secret number comes
from the operator's state directory and is made once. With it, somebody could foretell the weather for years, so no page gets it.

There is one exception, weather that a player has called. [It is not saved either](#calling-the-weather).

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

- **The game's time is counted from a fixed moment in UTC**, so it is the same after each restart. While the server runs it goes on with the ticks' own clock and never backwards, also if
  somebody sets the computer's clock.
- **The moon** takes a month, is new on the first day and full on the 15th, as in Classic. It only matters for the light.
- **The seasons** are winter in months 12, 1 and 2, then spring, summer and autumn. The sun stands lowest in months 12 and 1, as in Classic, but always rises at 6 and sets at 18.
- **Names of months and seasons** are texts of the content. The content already speaks of a "Season of the Blizzard", when a cave in Morliana is said to open. That becomes winter. The other names are new,
  and the owner sees them first.
- **Night hides nobody** under the open sky, as in Classic. It changes the light, and the hours of creatures begin to count: 107 places in the world have some, such as those that
  appear only between 19 and 7. Until now the server ignores them. Whoever is fighting stays until the fight is over.

### Other planes

A calendar is a definition in the content, `calendar`, and each plane can name one. Without one a plane has that of the world. Such a definition has the length of a day, how many days a month and
months a year have, their names, the temperature of each month, and optionally a fixed hour or a fixed month. So a plane can have eternal night, a day of ten minutes or no winter.
All count from the same moment.

**The colours of a sky** belong to it as well, because a strange plane looks strange first by its light. The first ones are proposed in row E5 and shown to the owner. Candidates are
Everlink, the Bone Cairn with its fog and the desert plane. Many planes in the data are only houses, mines and ships of the ordinary world. They keep its calendar.

## Areas and climates

The world has 383 zones in 56 regions. Weather by zone would be too small: it would stop at a garden fence.

- **A weather area** is a definition of the content with a climate. Zones name it by a new field, `weather_area`, which the conversion sets from the region by a list
  kept by hand. About 25 areas are enough for the world. Zones without one, such as cellars, have no weather.
- **A town is an area of its own** that follows the one around it: `follows` names it. Both always have the same weather, but nobody can call other weather in the town.
- **A climate** says how much warmer or colder it is than the calendar's month, how likely a spell is in each season, and which kinds there are.

| Climate | Where | Temperature against the calendar | Wet |
| --- | --- | --- | --- |
| mild | Strakewood, Brynknot, Asteria, Greyton, Eld Woods | as it is | a fifth of the time |
| warm | The Deserted Island, Incuna, the southern shores | 8 °C more | a fifth, never snow |
| cold | The Giant Mountains, Morliana, Lyondale, Mount Winter | 22 °C less | a third, nearly always snow |
| dry | Deserts, Berri Lur | 12 °C more | one or two parts in a hundred |

The calendar of the world has -3 °C in winter, 9 °C in spring and autumn and 19 °C in summer, 4 °C more at noon and 4 °C less at night. So in Brynknot snow mostly stays in winter, and in the
mountains nearly always.

**What Classic's maps say:** 40 maps have light snow and one has fog. In the converted world these are eight zones: seven in the Giant Mountains, in Morliana and on Lyondale, and the Bone Cairn. The snow
becomes the cold climate. There the sky clears at times, which Classic never does, but snow lies all year. The fog becomes a climate that always has it, also under a roof. The field `weather`,
which pieces already carry, stays until no page reads it any more.

## Weather over time

At any moment an area has one kind of weather: clear, rain, snow, thunderstorm, snow storm or fog, with a strength from 0 to 100, and a wind with a direction in the world and a strength.

1. For each area the time is cut into **windows of 50 real minutes**. The secret number, the area and the window's number decide whether there is a spell in it, when it begins, how long it takes and how strong it
   gets. A spell lasts 10 to 30 minutes and never leaves its window. With a chance of one half this makes a fifth of the time.
2. **The kind** follows from the climate and the temperature when it begins: snow below 1 °C, otherwise rain. One in eight is heavy and becomes a storm. Fog comes in windows
   that begin between 3 and 7 in the morning, mostly in autumn.
3. **It never switches on at once.** Clouds and wind come 2 minutes before, the first drops 1 minute before. At the end it fades for a minute or two.
4. Neighbouring areas do not know of each other. Where two meet, the page fades from one to the other over 24 tiles.

An area is told as a line through points: at this tick this kind, strength, wind and temperature, straight in between. A spell is about six points.

## Snow and water on the ground

Each area has two numbers from 0 to 100,000: how deep the snow is and how wet the ground is. **Every 5 seconds, 100 ticks, both change by a rule with whole numbers.** The server
and every page follow the same rule, so nothing has to be sent while it snows or melts.

| | Change in 5 seconds | So |
| --- | --- | --- |
| Snow falls with strength *s* | snow + 4 × *s* | Heavy snow is at its deepest after 24 minutes, light snow of strength 30 reaches a quarter |
| Rain falls | wet + 8 × *s*, snow - 4 × *s* | Puddles are full after 10 minutes of heavy rain |
| Always | snow - a thousandth of what lies | It settles, and is half as deep after an hour |
| *t* degrees above 0 | snow - 40 × *t*, and what melts becomes wet by half | At 5 °C deep snow is gone after about 35 minutes |
| Nothing falls | wet - 250, twice that above 15 °C | Puddles dry in about half an hour |
| Below 0 | wet stays, and is ice | |

A year by these numbers, worked out with a small script:

| | Rain or snow falls | Snow lies | a third deep or more | over 60 % | over 85 % | Puddles |
| --- | --- | --- | --- | --- | --- | --- |
| mild, winter | 18 % | 80 % | 41 % | 8 % | 2 % | 0 % |
| mild, spring and autumn | 21 % | 0 % | | | | 30 % |
| mild, summer | 17 % | 0 % | | | | 14 % |
| cold, winter | 33 % | 99 % | 90 % | 42 % | 12 % | 0 % |
| cold, summer | 30 % | 98 % | 69 % | 22 % | 4 % | 2 % |

Without the settling, Brynknot would lie under the deepest snow for 78 % of the winter, and everybody would be a quarter slower for four days. The numbers are a beginning. Row E3 prints this table for the
real world, and the owner sees it.

**Which ground takes it** is a field of the ground in the content, `weather_ground`, next to its other properties:

| Value | Which | |
| --- | --- | --- |
| `soil` | grass, fields, sand, leaves | Snow covers it, water makes it dark and leaves puddles in places |
| `hard` | stone, roads, wood, bridges | Half as much snow, puddles in hollows |
| `path` | the 21 kinds of snow path | Always kept clear. Nobody is slowed there |
| `snow` | the kinds of snow and ice that authors have laid | Counts as deep snow in any weather, and never melts |
| `water` | water, swamp | Neither. Drops make rings |
| `none` | lava, fire, oil, and everything without a value | Neither |

The page works out the pattern by itself: where drifts and puddles are comes from the place in the world, so that everybody sees the same ones. Snow lies on trees and roofs by the
number of the area. **Footprints** come from the movements that a page sees. The server does not keep them. Whoever comes later does not see older ones, and snow that falls covers them.

**After a restart** the server begins 35 hours back, with the snow that the climate usually has, and applies the rule up to now. That is 25,200 steps for each area. Because
snow settles, a wrong beginning is forgotten long before. The script found no difference in any climate, and a test compares both.

## Under the open sky

Weather only reaches tiles under the open sky: the zone's `sky_above` is `open` or `linked`, and neither a roof nor the ground of a higher level lies over the tile. The server finds these
tiles once while loading, a bit for each. The page uses the same rule on its pieces, and hears rain indoors.

Under a tree or beside a wall one is outside. Caves and closed rooms have no weather, with one exception: a climate can say that it holds under roofs too, for the fog in the Bone Cairn.

## What it does

All effects belong to a character or creature that is under the open sky. None of them kills, and none works in an area whose definition has `is_gentle`, which the Deserted Island gets, so that nobody
meets them before the first village.

### Slower in deep snow

| Snow, where the ground holds it | Speed |
| --- | --- |
| below 30 % | as always |
| from 30 % | 8 % less |
| from 60 % | 17 % less |
| from 85 % | 25 % less |

- The server looks once a second at the tile of each character and changes the speed with the message that already exists for heavy loads. So a page needs nothing new to walk right. Whoever only crosses a
  road does not get faster at once.
- Together with a heavy load or slowness it never gets below half of the speed.
- Creatures are slowed by the same table, except those that fly, and those that the content marks as at home in snow.

### Shorter sight

In fog and storms, players and creatures come into sight from closer by: 18 tiles as always up to strength 40, then fewer, down to 9 at 100. Rain and snow that are no storm change nothing.

- Between two, the shorter distance of both counts. So nobody is seen by someone they cannot see.
- What is known stays in sight for one more tile, so that nothing flickers.
- It holds for people, creatures, what flies, and for noticing somebody. Ground, walls, doors and things that lie there are told as always, because the page knows the pieces anyway.
- The page draws the fog so that it closes at that distance. It gets the distance from the kind and the strength by the same table.
- A target that gets lost in the fog is lost, for both sides.

### Cold

A character has a number for how cold it is, from 0 to 100, which only its player sees.

- It rises under the open sky below 0 °C or while it snows, faster in storms, wind and when wet. **Clothes have a warmth**, a new field of the content, from 0 to 5 for each: fur, wool and leather have some, metal little.
  Whoever wears a warm cloak, boots, gloves and something on the head never gets cold outside a snow storm.
- With nothing warm it takes about 8 minutes from 0 to 100, in a snow storm 4.
- It falls indoors within a minute, and beside a fire within half a minute.

| Cold | What it does |
| --- | --- |
| from 50 | Health and mana do not come back while outside. Sitting does not help either |
| from 80 | Also walks and strikes 15 % slower |

- **It takes no health and never kills**, whoever waits and whoever loses the connection.
- The page says it in words the first time, with what helps.
- In Brynknot the clothes of a new character keep it below 50, except in snow storms. A test holds that against the climate and the starting items. Warm clothes for a little money at the tailor belong to row E1.
- Creatures do not get cold. They live there.
- It is not saved. Whoever comes back is as warm as at a fire. That saves 30 seconds and costs a login, so nobody gains by it.

### Fire and frost

| | From strength 30, under the open sky |
| --- | --- |
| Rain, storm | Harm by fire up to 20 % less, by lightning up to 10 % more. **An open flame in the hand**, such as a torch, goes out after 1 to 3 minutes. It can be lit again when the rain is over. Lanterns go on |
| Snow, snow storm | Harm by frost up to 10 % more, by fire up to 10 % less |

What counts is the weather where the one stands who is hit. The strengths apply to players and creatures alike. Fires that belong to the world go on burning.

## Asking, and calling the weather

**People can say what comes.** A talk gets a new step, `tell_weather`. The server chooses one of the texts that the content has for what comes in this area within the next three game hours, about ten real minutes: nothing, rain,
snow, a storm, fog. The first is a fisherman in Brynknot. The owner sees the texts. What somebody will call later is not known to anyone.

### Calling the weather

Three scrolls: of rain, of snow and of a clear sky. They are read like others, and are in lists of their own that no trader may use, checked like the special dyes.

- It takes the usual 2 minutes to come, stays 10 and fades. What was there before is gone meanwhile. Afterwards the ordinary weather goes on.
- **Snow in summer** is possible and melts soon. The climates `dry` and those of closed planes refuse it, as do towns and gentle areas.
- **Once an hour** for each area, and by one character once an hour anywhere. Whoever tries earlier is refused and keeps the scroll. The refusal says how long it still takes.
- **Everybody in the area is told**: "Mira has called the snow." Strength is 60, never a storm, so nobody can trap others in fog or a blizzard.
- It is not saved. A restart ends it, and with it the snow that only it has brought. A restart is announced and rare, so this costs a scroll at most now and then.

## Messages

`FEATURE_WEATHER`, the next free number. It needs only `FEATURE_WORLD`. The fields are agreed with the renderer's design and get their numbers in row E2.

| Message | What it says |
| --- | --- |
| `Calendar`, on entering a plane | How many ticks a day has and the tick of the last midnight, day, month and year, the names of month and season, a fixed hour or month if there is one, the colours of the sky if they are special |
| `Weather`, for areas | For each area: its name as in the pieces, the points of the line that are known so far, snow and wetness with the tick that they belong to. First everything, then only new points |
| `WeatherCalled` | Who has called what |
| `Own` | Two new fields: how cold, and what keeps one warm |
| `Refused.Reason` | The weather was called not long ago, with the time until it is possible; not in this area |

**What a page is told, and what not**

- Only areas in pieces that it has been told of. An area that exists only in a hidden room is told with that room.
- Points up to **2 minutes ahead**, when the clouds come. Not how long a spell lasts, nor the next one. A page that is changed learns nothing that others cannot see.
- Temperature is told, because the melting needs it.
- Whoever comes later gets snow and wetness as they are now. It takes about 60 bytes for each area.

**Older pages** see no weather. Everything else works for them: speed is told as always, and whoever is out of sight in fog is not told. They do not learn why. **Older servers** send no calendar, and the page stays at noon as today.
**An older world** has no areas, and then the server has neither weather nor effects. So the effects cannot come before the content that says where they belong.

## For the drawing

*To be agreed with the Tilewright coordinator before this ADR is finished.*

## What it costs

| | Estimate for 500 players |
| --- | --- |
| Weather and ground of 25 areas | One step of the rule every 5 seconds each: nothing that can be measured |
| Speed, cold and open sky for each character | A few comparisons once a second, spread over 20 ticks |
| Sight | One more number to compare for each pair that is compared today. In fog there is less to tell |
| Sent | About 20 bytes for each point and page, some six points in 50 minutes and area |
| Memory | A bit for each tile. Loading looks at each tile once more |

The goal stays that of 0006. Row E3 and E4 measure it with 500 players in a snow storm and in fog.

## Trying it out

The operator can start a server at any moment of the calendar, with `-date`, and with any weather, with `-weather=AREA,KIND,STRENGTH`. Both are for trying out and say so in the log. The command-line client shows
date, weather and cold with `weather`.

## What goes in which order

| | Repository | What | After | Try it |
| --- | --- | --- | --- | --- |
| E1 | `content` | Calendar with names, climates, areas, `weather_ground`, `warmth`, open flames; the eight zones; a small world for tests with a mild and a cold area, a house and a cave. Checks: each ground and outdoor zone has a value, clothes of new characters are enough in Brynknot | This design. Names shown to the owner | The report lists areas, climates and grounds |
| E2 | `protocol` | `FEATURE_WEATHER`, and the rule for snow and water in words with examples that both sides test | This design, agreed with the renderer | As P1 |
| E3 | `server` | Calendar, hours of creatures, weather, ground; telling it; `-date` and `-weather` | E1, E2 | The command-line client sees rain come and snow melt. A table of a whole year |
| ER | Tilewright | Rain, snow, fog, snow on the ground, puddles, footprints | Its own design | Pictures and a film for the owner |
| EW | `web-client` | Day and night by the calendar, date, weather, sounds | E3, ER | **Stand in Brynknot while it begins to snow** |
| E4 | `server` | Speed, sight, cold, fire and frost, each with a switch in the content's climates, all off | E3 | The command-line client gets cold and warms up. Fights in the table of S8 with and without rain |
| E5 | `content` | Weather in the real world, without effects; sky of the first strange planes | EW released, planes shown to the owner | **Walk from Brynknot into the mountains** |
| EC | `web-client` | How cold one is, why one is slower, the fog that closes at the right distance | E4 | The owner tries the strengths |
| E6 | `content` | Effects on, warm clothes at the tailor | EC released, strengths agreed | **A winter's walk with and without a cloak** |
| E7 | `server`, `content`, `web-client` | The scrolls and the fisherman | E6. Words shown to the owner | **Call the snow** |

E1, E2 and the renderer's design can be made at the same time. After E5 the world has weather to look at. What it does to players comes later and by itself, because it needs trying out. Classic's maps and its live server do not change.

**Later, each by itself:** the cave in Morliana that opens in winter; feasts by the calendar; crops and plants by season; lightning that strikes; books and signs with the date.

## Smaller open points

| Point | Default until decided |
| --- | --- |
| Is one long night of 37 minutes too long for somebody who plays an hour? | As in Classic. The page makes nights bright enough to play, as today |
| Does weather count in fights between players, once there are any? | Yes, the same for both |
| Can a creature flee into a house from the storm? | No |
| Are there rainbows? | That belongs to the renderer |
