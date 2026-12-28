# ADR 0011: choosing how a character looks

Status: accepted, 2026-12-27. Built for humans and half-elves: K1 to K7 and KP of [the order](#what-goes-in-which-order). KB, K8, K9 and [what waits](#what-waits) are still to come. [Decided later](#decided-later-2026-12-27) says what the owner has added or changed since. It continues [Play one area](0007-play-one-area.md#what-others-see), which settles how
others see what somebody wears.

Players choose the body, skin colour, hair colour and hair style of a character, and everybody sees it. Without a choice the body follows from the gender, and the rest from
the name. Beards came later, and more will follow, such as ears, horns and tails. They need pictures or models that do not exist yet, but no change of
the messages or of what is saved.

## Decisions by the owner, 2026-12-27

| Question | Decision |
| --- | --- |
| When does it come? | Early, in today's pictures: skin colour, hair colour and hair styles |
| May thelra have horns, tails, fur or unusual skin colours? | Yes, as choices, once there are pictures or models |
| Horns under a closed helmet | Both can be done, hiding them or letting them peek through. It is a setting of the drawing, so the page decides it and not the server. [Later](#decided-later-2026-12-27): they are set on the helmet |
| Where is a look changed later? | At a shop: Rosalind Combe, a barber with a mirror, in Brynknot. The owner sees her words before they go in. [Later](#decided-later-2026-12-27): inside Hilda Woolcott's house |
| Price | 50 copper for one change, however much is changed at once. The first is free for a character that has not chosen before |
| Colours for humans and half-elves | Fixed lists. About ten natural skin tones. Hair in natural tones and in bright ones like the game's dyes. The owner sees all of them as pictures first |
| What can be changed | Everything that was chosen, the body too, and also what comes later. Race and gender stay |
| Is the body tied to male or female? | No, these are two choices. The gender decides how people talk to the character |
| Beards | By choice, for every body, once they are drawn. The dwarf man begins with his beard, the dwarf woman without |
| Dwarves and thelra | They get new bodies in today's pictures too, so that they can choose as well. The owner has chosen how the dwarf woman and the thelra look. There is no date |
| Thelra who live in the world | All 37 get the new body, also the 15 that have a human picture today |

## Decided later, 2026-12-27

The owner decided this after the design was merged. Where it differs from the rest of this document, this counts.

| Question | Decision |
| --- | --- |
| Where does Rosalind Combe stand? | Inside Hilda Woolcott's house, in the same room, with her mirror at the wall |
| Hair | Ten styles and 28 colours: 20 natural and bright ones, and eight calmer ones |
| Highlights | Three options, each with the 28 colours or none: streaks, tips and shadows |
| Beards | Seven, or none, with a colour of their own. It follows the hair until one is chosen |
| Ears | By choice, four for each people, humans too. [The table below](#ears) has them |
| Horns and ears under something on the head | A hat lets the horns and the upright ears of thelra through. A closed helmet has the horns set on it |
| Horns | By choice, for thelra only: four shapes and four colours. Nothing chosen means none |
| Tail | By choice, for thelra only, with a colour of its own and another at the tip. Its colour follows the hair until one is chosen |
| Mane | One more hair style, offered to thelra only |
| Skins of thelra | The ten natural ones and eight unusual ones |
| Thelra who live in the world | All 37 get the usual upright ears. About half of them get a tail, by a fixed list of names. None has horns |
| Stripes, spots, fur and the colour of the eyes | Only once the game is in 3D. Scales are not planned |

### Ears

| People | To choose from | Without a choice |
| --- | --- | --- |
| Human | Round small, medium or large; slightly pointed small | As today |
| Half-elf | Slightly pointed medium or large; pointed small; swept back small | Slightly pointed, large |
| Dwarf | Round medium, large or very large; slightly pointed medium | Round, large |
| Thelra | Upright with fur, medium or large; broad and hanging, large; swept back, very large | Upright with fur, large |

Elves cannot be played. Those in the world get ears that are swept back, large.

**These ears are an exception.** [Who has not chosen](#who-has-not-chosen) promises that nobody who has chosen nothing looks different. For the ears the owner decided otherwise: half-elves and dwarves who exist get the usual ears of their people as well, and so change a little by themselves.
Nothing is saved for it. The list says for each body and people what it has of its own, as it does for hair.

### Numbers so far

What is built has these numbers. **All else gets its number when it is released.**

| Option | | Option | |
| --- | --- | --- | --- |
| 1 | Body | 6 | Tips |
| 2 | Skin | 7 | Shadows |
| 3 | Hair colour | 8 | Beard |
| 4 | Hair style | 9 | Beard colour |
| 5 | Streaks | 10 | Ears |

Of the ears there are so far 1 round medium, 2 round large, 3 round very large and 4 slightly pointed medium. They are never 0, and nobody is offered them yet.

## What a look is made of

- **A people**, which has a number: human, half-elf, dwarf or thelra. It follows from the race of the character and never changes.
- **Choices**: pairs of an option and a value, each a number. Option 2 may be the skin, and its value 4 a certain tone.

| Value | Means |
| --- | --- |
| 0 | None, such as a bald head or a shaven face that somebody **chose**. Only where the list offers it |
| 1 to 16,777,215 | An entry of the list |
| 16,777,216 to 33,554,431 | A colour, written as `0x01RRGGBB` like `FigurePart.colours`. Only where the list allows free colours. The first lists do not |

The numbers mean the same in every release of the content, so the server and the page do not need each other's names. The first four options are body, skin, hair colour and hair style. A size, a pattern or a horn later is one more option.

**A missing pair is not 0.** It means that nothing was chosen there, and then it looks as it does without choices: the body follows from the gender, skin and hair colour from the name, and hair, beard and ears are those that the body has. So a dwarf man without the pair has his beard, and all others have none.

**Body and gender are two things.** The body is the man's or the woman's of the character's people, whatever the gender. The gender stays as it was made: talks, quests and `Look.gender` go by it, and the server goes on sending the picture and `animation` that belong to it. Only the drawing goes by the body: the figure, how it sits, which pieces of gear fit, such as gloves, and the plain clothes that the name gives, because each body has its own.

**Clothes are not part of it.** What somebody wears stays in `parts`, and the plain clothes under it still follow from the name.

## Who has not chosen

**Nothing is saved, and the look follows from gender and name, exactly as today.** That is every character that exists now, and every new one whose player
changes nothing. The usual ears of half-elves and dwarves will be [the one exception](#ears). The lists in `figures/outfits.json` keep their order and length.

- So that a player can go back to such a look, the new list has every skin tone and hair colour of `outfits.json`. The style `hair_parted` looks like the man's hair of today and `hair_shoulder` like the woman's. Today's hair itself, `hair`, stays for all who have chosen no style, and is no choice. The content's check compares the tones.
- The page begins with the look that the name gives. While a new name is typed, the figure changes with it. What was chosen stays, and all else goes on following the name.
- Whoever closes the window, or goes back to the look from before, has changed nothing. Nothing is sent, saved or paid.

**Only what somebody chose is sent and saved.** Who only takes another hair colour keeps the skin that the name gives, and the body and its hair. So the lists need no start values, and an option that is added later is simply missing for everybody. Nobody looks different then, but for those ears: no tail, and a beard only where the body has one.

## The list

`figures/choices.json` in `atrinik/content` is a file of its own. It has

- the **options**, each with number, name, kind (colour, shape and later others), whether free colours are allowed, and its values. A value has a number, a name such as `chestnut`, and its colour or the shape to draw;
- the **peoples**, each with number, name, its bodies, which of them each of its animations has if none was chosen, what a body has of its own, such as its hair or beard, and for each option the values that it offers, in the order on the screen.

The names are for programs and for the page's words, so that every colour can also be read.
What nobody offers any more stays in the list, so those who have it keep it.

The page gets the file with the figures. The converter puts it into the world as one definition, `look_choices`, like `item_looks`, and gives each look of a new character its people.
So the server still reads one file.

**The page takes the bodies from this list**, such as `man` for `half_elf_male` if none was chosen. Today that is written in the page itself. So a people whose bodies are drawn later needs no change of the protocol or the server.
What a body has of its own, such as ears, hair and beard, is written here as well. The clothes that a name gives on a new body are in `outfits.json`, under `bodies`, where pages from before do not look. A style is offered to a people only if each of its bodies has the picture. The check knows both. The server uses only the numbers of this list and whether free colours are allowed, and one more field: a body with an `age_group` other than `adult` stops the world from loading. It ignores all others.

**Numbers are never lost or used again.** `figures/choices_kept.json` holds each people, option and value that was once released, with its name and kind, after the pattern of `dyes_kept.json`.
`tools/validate.py` stops if one is gone or means something else, and a command adds new ones. A tone may be corrected; it then changes for everybody who has it. What is offered and its order may change freely.

**Hair styles.** The owner has chosen ten: `hair_parted`, `hair_shoulder`, `hair_shaved`, `hair_coils`, `hair_buns`, `hair_rows`, `hair_ponytail`, `hair_braid`, `hair_long` and `hair_mohawk`. A style is offered only when it is drawn on every body.
Every style fits every body and has an area for its colour, `hair`. The version for under a hat has a name that ends in `_low`, and is no choice.

**Beards and highlights.** They came after the hair styles, as [options 5 to 9](#decided-later-2026-12-27). Neither needed a change of the server, which knows no option by name: a test offers it one that was made up.

## Messages

`FEATURE_CHOICES`, the next free number, 18. It needs `FEATURE_FIGURES`. Changing a look later also needs `FEATURE_TRADE`. The server offers it only if its world has a list.
A page without it is not told of the barber's service, as with washing, and what it sends in `choices` is ignored.

| Message | What is new |
| --- | --- |
| `Figure`, fields 2 and 3 | `people`, and `choices`: a packed list of option, value, option, value. Without choices both are empty, and the page takes the look from `animation` and the name. Field 4 stays reserved |
| `Look`, fields 6 and 7 | The same two, for a character in the list. `people` is also there for a new one and for a character that has not chosen |
| `PeopleChoices` | A people, and for each option its number, the values that are offered, and whether colours are free |
| `Characters`, field 4 | `offers`: one `PeopleChoices` for each people that can choose something |
| `MakeCharacter`, field 4 | `choices`. Empty if the player has changed nothing |
| `Service.Kind` and `Service`, field 6 | `KIND_LOOK`, 6, and `offers`: what this character can choose here |
| `Accept`, field 6 | `choices`, for a `KIND_LOOK` |
| `Refused.Reason` | `REASON_LOOK_NOT_OFFERED`, 14, and `REASON_SAME_LOOK`, 15 |

**The server says what it offers, not which release it has.** Page and world can come from different releases of the content. So the server sends its numbers, and the page shows those that it can draw itself. Neither has to know the other's version.
In the world the service brings the list again, because the page may have been loaded anew since.

**Limits**, checked by whoever reads and whoever writes:

- At most 64 pairs, and at most 256 bytes for the numbers of a list. An odd count is wrong.
- Options are 1 or more and rise, so none comes twice. No number is above 33,554,431.
- Without `people` there are no choices.
- `offers`: at most 16 peoples, 64 options for each, and 1,024 values for each people. The values of an option differ. All offers together have at most 16 KiB as they are sent, because the list of characters has to fit into one message. The server does not start with a list beyond that.

A list that breaks a limit is a bad message, as with other requests, and the connection ends. The protocol gets shared good and bad examples, which the server and the page both test. A changed page may write a number longer than needed. That does no harm: the server reads the numbers and writes them anew.

### What the page does with what it does not know

It never refuses the look of somebody else.

| It finds | It shows |
| --- | --- |
| An unknown option | Everything else |
| An unknown value | As if the pair were missing |
| An unknown people | The body that `animation` names, with the values that it knows, but for a chosen body |
| A chosen body whose pictures are missing | The body that `animation` names, or the old picture |
| A value whose picture is missing | The same |

At the barber the page keeps the pairs that it does not know and does not touch them.

## The server decides

**It is strict only about what changes.** For a request it does this:

1. It begins with what is saved, or with nothing.
2. It puts the pairs from the request over that. A pair that is missing in the request stays as it is, so an older page takes nothing away.
3. Every pair that differs from what was **saved** must be offered by the server's own world, to this people. Otherwise it refuses with `REASON_LOOK_NOT_OFFERED`, and nothing happens.
4. If the request is empty, or the result equals what is saved, it refuses with `REASON_SAME_LOOK`. Nobody pays for nothing.

So somebody whose hair is no longer offered can still change the skin and keep the hair. The people is never read from the browser. It follows from the character.

**While loading**, the server checks that the lists keep the limits, that each value that is offered exists, that every body is that of an adult, and that each look of a new character has a people.

### Saving

The choices are named fields of the character, in the part that also has its money: `choice.1`, `choice.2` and so on, each a number.

- **The saved form and the version of the database do not change.** Such fields exist since S2, older servers keep them, and they never show them. Going back to an older server loses nothing. A test starts the server of before with such a character and comes back.
- **Money and look are saved together**, so after a crash nobody has paid without the look, or has the look for free. The copy that is made of a character after a mistake in the program must have both, too. Today it takes over only money, items, quests and spells.
- **Unknown options and values are kept**, and so are all choices if the world has no list or the race is gone. Those that the world does not know are told as well, because the page may know them.
- **A new character with choices** is saved at once, in the same step as its name. Today nothing is saved before it has entered. With the choices are saved the place where it begins, the same as its safe place, and the direction it faces, all as the game makes them for a character that was never anywhere. Otherwise it would wake up in the wrong place after its first death. It still gets its starting items, because it has none yet. A test compares two new characters, one with choices, also after they died.
- If a character has more pairs than fit into the limits, the server sends those with the lowest numbers.

### Telling others

The choices belong to the figure. Everything there stays as it is: at most one new figure of somebody in a second, at most 8 of others in a tick, 32 KiB for one update.
A new look reaches everybody through `Sight.figures`, and nothing is sent if nothing changed. A page without `FEATURE_CHOICES` gets the figure without them and draws the body of the gender with the look that follows from the name.

**What it costs.** Worked out, not measured. A figure goes out whole, so the choices are sent again with each change of gear.

| | Today | Body, skin, hair colour, style | Later, 17 options | The most that is allowed |
| --- | --- | --- | --- | --- |
| Bytes for `people` and `choices` | 0 | 12 | about 45 | about 260 |
| Somebody new in sight, with 10 worn parts | 360 | 372 | 405 | 620 |
| 500 newcomers at once, for each player | 180 KB | 186 KB | 203 KB | 310 KB |
| Everybody changes clothes all the time: 8 figures a tick, for each player | 47 KB/s | 49 KB/s | 54 KB/s | 89 KB/s |

- In the tick, nothing is looked up for each who sees somebody. The figure with its choices is worked out once, when gear or look changes.
- The size that is counted towards the 32 KiB includes the choices.
- K3 measures 500 players again, on one spot, dressed, and changing clothes, each with choices. The goal stays 99 of 100 ticks below 10 ms.

## Making a character

The page shows the choices beside the figure. It is seen from all sides, with and without a hat, and larger than in the game. Everything can be done with keys, and each colour and style has its name as text. For a new character "By name" takes all choices back.

Gender and body stand beside each other. The gender says that it is for how people talk to the character. While no body is chosen, the figure shows the one of the gender. If another body is chosen, the plain clothes in the preview change with it, as they do in the game.

`MakeCharacter` sends what was chosen, and nothing else.

## At the barber

Changing a look is a service like healing, in the window for trade.

1. Rosalind offers "A new look". Its price is **0 if the character has no choices saved, and otherwise 50 copper**.
2. The page opens the same window as for a new character, with the look of now. Trying is free and is not sent.
3. "Pay" sends `Accept` with the choices and with the price that was shown. The server checks reach, price, money and choices, and does all in the same tick, or nothing.
4. The figure changes at once for the player, and for others within a second. After the free change the offer is gone and a new one with the price of 50 takes its place. A second click on the free one is therefore refused. These are two offers in the world, one for those who have chosen and one for those who have not.

**Free means: nothing was ever chosen.** So a new character that was made without a choice has one free change left, too. That is simple, needs nothing more to be saved, and costs nobody anything.

The service is offered only to characters of a people that can choose something. So there are two new conditions, for offers and talks: whether a character can choose something, and whether it has. Rosalind uses the first to tell the others why.

In the world the service is called `change_look`, and the conditions are `can_choose_look` and `has_chosen_look`. If the answer is `REASON_SAME_LOOK`, the trader says what is under `not_needed`, as with other services that would do nothing.

## Who sees what for now

**Choices show on humans and half-elves only.** They share the bodies of a man and a woman. Dwarves and thelra still have their old pictures, whose colours cannot be changed.

- **Their players cannot choose yet.** The list has their numbers but offers nothing. The page says so where the choices would be: they come with the new pictures of this people. Nobody pays for, or decides on, something that cannot be seen.
- **Their bodies follow without a change of protocol or server**: `dwarf_man`, `dwarf_woman`, `thelra_man` and `thelra_woman`. They are drawn one after the other, but the man and the woman of a people get their new look together. So nothing changes for dwarves before the dwarf woman is there, although the content has the dwarf man already. Then the list offers them choices, and the page takes the new release of the figures. Their characters have nothing saved, so their first change is free.
- A people is offered choices only when both of its bodies are there, because the body itself is one of them. The page offers them only if it has both, too. Otherwise a page that was opened earlier would let somebody pay for what it cannot show.
- A half-elf looks like a human, as today. Pointed ears come with [the option for ears](#ears).

### People of the world

Townspeople and creatures have no figure, and this design does not give them one. The page draws them by their `animation`. If that is one of a player's, it draws the body for it, and skin, hair and plain clothes by the name, as for a player who has chosen nothing.

**All 37 thelra in the world get the new body in this way, by a change of the content:**

- 22 have the pictures of the players' thelra. They change as soon as the page knows the bodies.
- 15 have a human one: 14 old mages and an old woman. The converter gives them an animation of a thelra. So that a mage does not lose the robe, the list can say for an animation of its own which body, choices and clothes it shows. Their still picture becomes that of a thelra as well, for pages that do not know the animation.
- The server sends an `animation` as before. What such a person shows says nothing about what one can win from them.

## What waits

| | Waits for |
| --- | --- |
| Ears of humans and half-elves | Pictures. They come last, after the new bodies |
| Horns, tail, mane, ears and unusual skins of thelra; ears of dwarves | The new bodies, with K8 |
| Eyes, fur, stripes and spots | The game in 3D |
| Wings and sizes | Pictures or models |
| Dwarves and thelra | Their new bodies, with all that can be worn |
| "Do not show my hat" | A decision of its own. It would be a setting of the player and not a choice in this list |

The first five rows are each a change of the content, and of the page if it has to draw something new. **An option that waits gets no number yet.** The ears of dwarves have theirs, because the dwarf man was released with his; for them only the offer still waits. The ears of the other peoples need pictures and numbers of their own.

**A text is owed.** The story of the thelra does not mention horns, tails, fur or unusual skin. Before they can be chosen, it needs a new part. The owner sees it first. Nothing about it is written here.

## Hostile requests

| Request | Answer |
| --- | --- |
| A value that is not offered, for this people or at all | `REASON_LOOK_NOT_OFFERED` |
| A free colour where none is allowed, or for something that is no colour | The same |
| Choices for a dwarf | The same, as nothing is offered |
| An option that the world does not know | The same, unless the character has just this pair already |
| An odd count, options that do not rise, too many, too large | A bad message. The connection ends |
| `choices` in `Accept` for another offer, or none for `KIND_LOOK` | `REASON_GONE`, as for an item with the wrong offer. `REASON_SAME_LOOK` for the second |
| `count` other than 1 for `KIND_LOOK` | As for other services that are done once |
| The free offer twice | The second finds no such offer. A player has one request in each tick |
| Too far from the barber, too little money, another price | As for every offer |
| Many changes in a row | They cost money and count towards the limit for requests of trade. Others are told at most once a second |

**What players can learn.** A look is meant to be seen, so there is nothing to hide in it. The list is public, like all of the content. So something that shall stay a surprise comes into it on the day when it is shown. If somebody can disguise one day, the server sends the look of the disguise.

Counted are looks that were made and changed, and refusals, without names and without what was chosen.

## What goes in which order

| | Repository | What | After | Try it |
| --- | --- | --- | --- | --- |
| K1 | `protocol` | `FEATURE_CHOICES`, the limits, shared good and bad examples | This design | The examples pass in Go and TypeScript |
| K2 | `content` | `choices.json` with the bodies of humans and half-elves, skin and hair colours, the kept file and its check, `look_choices` in the world. The owner sees the colours first | This design | Taking a number away stops the check |
| KP | Pictures | The hair styles for the man and the woman: standing, walking, running, fighting and sitting, in both sizes, and each with a version for under a hat | This design | They are drawn on both bodies, also with a hat |
| K3 | `server` | Reading, checking, saving, telling, the service, the two conditions; 500 players | K1, K2 | The command-line client makes a character with red hair, another one sees it, and it changes at a barber in the small world for tests |
| K4 | `web-client` | Drawing choices, also the body that was chosen instead of that of the gender; the previews of gear and dyes on that body; what the list says for an animation of its own; the window for a new character and for the barber | K3 | **Make a character with blue hair and look at it first** |
| K5 | `content` | The styles in the list | KP, K4 | **Choose a hair style** |
| K6 | `content` | Rosalind Combe, her mirror and words, inside Hilda Woolcott's house | K3 and K4 released, words shown to the owner | **Go to the barber and come out with another look** |
| K7 | `web-client` | The files of a body are loaded only when somebody in sight has it, or the player looks at it while choosing. Until they are there, the old picture shows. What the page knows of each body today, such as the height of the head and the poses for sitting, comes from the content's files | K4 | No file of a dwarf is asked for in a town without dwarves |
| KB | Pictures | The four bodies for dwarves and thelra, with everything that can be worn and the hair styles. The owner sees them first | KP | They are drawn beside man and woman |
| K8 | `content`, `web-client` | These bodies in the list, and what they are offered, with their ears, and with horns, tail, mane and unusual skins for thelra. One people after the other. The page takes the new release | KB, K4 and K7 released | **Choose hair and skin for a dwarf** |
| K9 | `content`, `web-client` | The thelra who live in the world: all 37 with the new body and upright ears, about half with a tail, the mages in robes. The owner sees them as pictures first. The page takes the new release before the world uses the new names, because an animation that it does not know stands still | K8 for the thelra | **Meet a thelra mage who looks like one** |

- K1, K2 and KP can be made at the same time, and so can K5, K6 and K7. Humans and half-elves wait for none of the rows for dwarves and thelra.
- K7 comes before K8 because the pictures of people are about 30 MB today, and about three times as much with six bodies.
- K4 does not wait for the pictures: the colours work with today's hair.
- Today's server reads the definitions of the world by their types, so it should ignore `look_choices`. K2 tries that before it is released. If it does not start, K2 waits for the release of K3.
- K6 must not be released before the server and the page know the service.
- Like all changes of the new world, K2, K5, K6, K8 and K9 are made in the content's files and the converter. Classic's maps and its live server do not change.

## Considered and left out

| | Why not |
| --- | --- |
| Names instead of numbers | Seventeen options would be several hundred bytes for each figure, sent with each change of gear |
| One field for each option | Every new option would change the protocol, the server and what is saved |
| The choices in a message of their own, apart from the gear | It would save 12 bytes for each change of gear, but the page would have to put two messages together for one person, in the right order |
| The number of the content's release instead of the offers | The page would need the lists of all older releases |
| A mirror that works alone | A new kind of thing on the server. The barber needs only a new service |
| A new table or part for the choices | Older servers could not read such a character any more |

## Smaller open points

| Point | Default until decided |
| --- | --- |
| Which bright hair colours | Settled in K2: eight bright and eight calmer ones |
| May hair be dyed with a pot of dye? | No. The barber does it |
| Where exactly Rosalind stands | Settled in K6: inside Hilda Woolcott's house |
