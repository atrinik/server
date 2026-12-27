package story_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/world"
)

// newBook is a book with the items of the made-up world, and with one quest and
// one talk that a test writes itself.
func newBook(t *testing.T, quest, talk string) *story.Book {
	t.Helper()
	places, err := world.Load(context.Background(), "../world/testdata/talks.twpack")
	if err != nil {
		t.Fatal(err)
	}
	book := &story.Book{Quests: map[string]*story.Quest{}, Talks: map[string]*story.Talk{}, Catalog: places.Stories().Catalog}
	if book.Quests["q"], err = story.ReadQuest([]byte(`{"fields": ` + quest + `}`)); err != nil {
		t.Fatal(err)
	}
	if book.Talks["t"], err = story.ReadTalk([]byte(`{"fields": ` + talk + `}`)); err != nil {
		t.Fatal(err)
	}
	return book
}

const twoParts = `{"name": "Quest", "parts": [{"id": "a", "name": "A", "text": "", "needs_item": {"item": "apple", "count": 2}},
	{"id": "b", "name": "B", "text": "", "needs_kills": 30, "inside": "a"}]}`

func sceneWith(book *story.Book, quests string, list ...character.Item) *story.Scene {
	scene := &story.Scene{Player: "Mira", Speaker: "Bob", Now: time.Unix(1000, 0), Keys: &items.NewKeys{}, Random: rand.New(rand.NewPCG(1, 2))}
	scene.Carried = items.Bring(book.Catalog, &character.Items{List: list}, 7, 100)
	scene.Carried.Number(scene.Keys)
	if quests != "" {
		scene.Quests = &character.Quests{}
		if err := json.Unmarshal([]byte(quests), &scene.Quests.List); err != nil {
			panic(err)
		}
	}
	return scene
}

func saysIf(condition string) string {
	return `{"openings": [{"if": [` + condition + `], "talk": "x"}], "topics": [{"talk": "x", "id": "hello", "steps": [{"say": "Yes."}]}]}`
}

func TestConditions(t *testing.T) {
	t.Parallel()
	apples := []character.Item{{Definition: "apple", Count: 2}}
	running := `[{"Name": "q", "State": "begun", "Parts": [{"Name": "a", "State": "begun"}, {"Name": "b", "State": "failed", "Fields": {}}]}]`
	for _, test := range []struct {
		condition, quests string
		list              []character.Item
		change            func(*story.Scene)
		holds             bool
	}{
		{condition: `{"check": "quest_begun", "quest": "q"}`},
		{condition: `{"check": "quest_begun", "quest": "q"}`, quests: running, holds: true},
		{condition: `{"check": "quest_begun", "quest": "q", "not": true}`, quests: running},
		{condition: `{"check": "quest_completed", "quest": "q"}`, quests: running},
		{condition: `{"check": "quest_completed", "quest": "q"}`, quests: `[{"Name": "q", "State": "completed"}]`, holds: true},
		{condition: `{"check": "quest_failed", "quest": "q"}`, quests: `[{"Name": "q", "State": "failed"}]`, holds: true},
		{condition: `{"check": "part_begun", "quest": "q", "part": "a"}`, quests: running, holds: true},
		{condition: `{"check": "part_completed", "quest": "q", "part": "a"}`, quests: running},
		{condition: `{"check": "part_failed", "quest": "q", "part": "b"}`, quests: running, holds: true},
		{condition: `{"check": "part_has_all", "quest": "q", "part": "a"}`, quests: running},
		{condition: `{"check": "part_has_all", "quest": "q", "part": "a"}`, quests: running, list: apples, holds: true},
		{condition: `{"check": "part_misses", "quest": "q", "part": "a", "count": 2}`, quests: running, holds: true},
		{condition: `{"check": "part_misses", "quest": "q", "part": "a", "count": 1}`, quests: running, list: apples[:0]},
		{condition: `{"check": "carries", "item": "apple"}`, list: apples, holds: true},
		{condition: `{"check": "carries", "item": "apple", "named": "pear"}`, list: apples},
		{condition: `{"check": "knows_spell", "spell": "s"}`, change: func(scene *story.Scene) { scene.Spells = scene.Spells.With("s") }, holds: true},
		{condition: `{"check": "knows_spell", "spell": "s"}`, change: func(scene *story.Scene) { scene.Spells = scene.Spells.With("other") }},
		{condition: `{"check": "gender", "gender": "male"}`, change: func(scene *story.Scene) { scene.IsMale = true }, holds: true},
		{condition: `{"check": "gender", "gender": "female"}`, change: func(scene *story.Scene) { scene.IsMale = true }},
		{condition: `{"check": "gender", "gender": "female"}`, change: func(scene *story.Scene) { scene.IsFemale = true }, holds: true},
		{condition: `{"check": "speaker_fights"}`, change: func(scene *story.Scene) { scene.Fights = true }, holds: true},
		{condition: `{"check": "speaker_fights_player"}`, change: func(scene *story.Scene) { scene.Fights = true }},
		{condition: `{"check": "speaker_fights_a", "race": "rat"}`, change: func(scene *story.Scene) { scene.Fights, scene.EnemyRace = true, "rat" }, holds: true},
		{condition: `{"check": "speaker_fights_a", "race": "rat"}`, change: func(scene *story.Scene) { scene.Fights, scene.EnemyRace = true, "elf" }},
		{condition: `{"check": "has_offers"}`},
		{condition: `{"check": "has_offers"}`, change: func(scene *story.Scene) { scene.HasOffers = true }, holds: true},
		{condition: `{"check": "speaker_uses_bow"}`, change: func(scene *story.Scene) { scene.UsesBow = true }, holds: true},
		{condition: `{"check": "can_choose_look"}`, change: func(scene *story.Scene) { scene.HasChosenLook = true }},
		{condition: `{"check": "can_choose_look"}`, change: func(scene *story.Scene) { scene.CanChooseLook = true }, holds: true},
		{condition: `{"check": "has_chosen_look"}`, change: func(scene *story.Scene) { scene.CanChooseLook = true }},
		{condition: `{"check": "has_chosen_look"}`, change: func(scene *story.Scene) { scene.HasChosenLook = true }, holds: true},
		{condition: `{"check": "event_option", "option": "two"}`, change: func(scene *story.Scene) { scene.Option = "two" }, holds: true},
	} {
		book := newBook(t, twoParts, saysIf(test.condition))
		scene := sceneWith(book, test.quests, test.list...)
		if test.change != nil {
			test.change(scene)
		}
		reply, err := book.Say(scene, "t", story.Hello)
		if test.holds && (err != nil || reply.Speech.Parts[0].Text != "Yes.") || !test.holds && !errors.Is(err, story.ErrNothing) {
			t.Errorf("%s: %v", test.condition, err)
		}
	}
	// What the server cannot do yet never counts as no.
	for _, check := range []string{"friend_of", "has_region_map", "something new"} {
		for _, not := range []string{"true", "false"} {
			book := newBook(t, twoParts, saysIf(`{"check": "`+check+`", "not": `+not+`}`))
			if _, err := book.Say(sceneWith(book, ""), "t", story.Hello); !errors.Is(err, story.ErrNotPossible) || !strings.Contains(err.Error(), check) {
				t.Errorf("%s: %v", check, err)
			}
		}
	}
	// It does not matter when something else says no already.
	book := newBook(t, twoParts, saysIf(`{"check": "friend_of"}, {"check": "speaker_fights"}`))
	if _, err := book.Say(sceneWith(book, ""), "t", story.Hello); !errors.Is(err, story.ErrNothing) {
		t.Error(err)
	}
}

func steps(steps string) string {
	return `{"openings": [{"talk": "x"}], "topics": [{"talk": "x", "id": "hello", "steps": [` + steps + `]},
		{"talk": "x", "id": "more", "is_part": true, "steps": [{"say": "More."}, {"answer": "Ok"}]}, {"talk": "x", "id": "round", "is_part": true, "steps": [{"go_on_with": "round"}]}]}`
}

// Whatever fails changes nothing, also not what came before it.
func TestAllOrNothing(t *testing.T) {
	t.Parallel()
	for _, last := range []string{
		`{"do": "take", "item": "apple", "count": 3}`, `{"do": "take", "item": "ring"}`, `{"do": "teach"}`, `{"do": "open_trade"}`, `{"do": "cast"}`, `{"do": "attack_player"}`,
		`{"do": "use_beacon"}`, `{"do": "give_region_map"}`, `{"do": "something new"}`, `{"service": "bank"}`, `{"go_on_with": "round"}`,
		`{"do": "give", "item": "goldcoin", "count": 900000000000000}`, `{"choose": [{"if": [{"check": "friend_of"}], "steps": []}]}`,
	} {
		book := newBook(t, twoParts, steps(`{"do": "start_part", "quest": "q", "part": "a"}, {"do": "give", "item": "goldcoin", "count": 1}, {"do": "take", "item": "apple", "count": 1}, `+last))
		scene := sceneWith(book, "", character.Item{Definition: "apple", Count: 2})
		before, quests := *scene.Carried, scene.Quests
		if reply, err := book.Say(scene, "t", story.Hello); err == nil || errors.Is(err, story.ErrNothing) || reply != nil {
			t.Errorf("%s: %v %v", last, reply, err)
		}
		if scene.Quests != quests || !reflect.DeepEqual(before, *scene.Carried) {
			t.Errorf("%s has changed something", last)
		}
	}
}

func TestWhatIsSaid(t *testing.T) {
	t.Parallel()
	book := newBook(t, twoParts, steps(`{"do": "start_part", "quest": "q", "part": "b"}, {"say": "{player} and {speaker}, {mister_or_miss} {sir_or_lady} {unknown}"},
		{"say": "{missing}", "quest": "q", "part": "b", "color": "red"}, {"show": "sword", "text": "This one."},
		{"choose": [{"if": [{"check": "part_begun", "quest": "q", "part": "b"}], "steps": [{"say": "Never: this was not so before."}]}, {"steps": [{"go_on_with": "more"}]}]}`))
	scene := sceneWith(book, "")
	scene.Player = "{speaker}" // No name can bring anything in.
	reply, err := book.Say(scene, "t", story.Hello)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, part := range reply.Speech.Parts {
		name := ""
		if part.Item != nil {
			name = part.Item.Name
		}
		texts = append(texts, fmt.Sprint(part.Kind, name, part.Text, part.Color))
	}
	if got := strings.Join(texts, "|"); got != "0{speaker} and Bob, miss lady {unknown}|0thirtyred|1swordThis one.|0More." || reply.Speech.Choices[0].Text != "Ok" {
		t.Error(got, reply.Speech.Choices)
	}
	// Parts and answers of topics that only others lead to are not there.
	for _, topic := range []string{"more", "none", ""} {
		if _, err := book.Say(scene, "t", topic); !errors.Is(err, story.ErrNothing) {
			t.Error(topic, err)
		}
	}
}

func TestWeatherInWords(t *testing.T) {
	t.Parallel()
	book := newBook(t, twoParts, steps(`{"do": "tell_weather", "forecast": {"nothing": "None, {player}.", "rain": "R", "snow": "S", "storm": "T", "fog": "F", "now_rain": "NR", "now_snow": "NS", "now_storm": "NT", "now_fog": "NF", "ends": "E", "stays": "Y"}}`))
	if err := book.Check(); err != nil {
		t.Fatal(err)
	}
	for outlook, want := range map[string]string{"nothing": "None, Mira.", "rain": "R", "snow": "S", "storm": "T", "fog": "F", "now_rain ends": "NR E", "now_fog rain": "NF R"} {
		scene := sceneWith(book, "")
		scene.Outlook = func() []string { return strings.Fields(outlook) }
		if reply, err := book.Say(scene, "t", story.Hello); err != nil || reply.Speech.Parts[0].Text != want {
			t.Error(outlook, reply, err)
		}
	}
}

func TestLimitsOfASpeech(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("ä", 1000)
	all := strings.Repeat(`{"say": "`+long+`"}, {"answer": "`+long+`"}, {"tell": "`+strings.Repeat(long, 5)+`"},`, 40) + strings.Repeat(`{"show": "apple"},`, 100)
	book := newBook(t, twoParts, steps(strings.TrimSuffix(all, ",")))
	reply, err := book.Say(sceneWith(book, ""), "t", story.Hello)
	if err != nil {
		t.Fatal(err)
	}
	bytes := 0
	for _, part := range reply.Speech.Parts {
		bytes += len(part.Text)
	}
	if bytes > 4096 || bytes < 4000 || len(reply.Speech.Parts) != 64 || len(reply.Speech.Choices) != 16 || len(reply.Speech.Choices[0].Text) > 256 || len(reply.Lines[0].Text) > items.MostTextBytes {
		t.Error(bytes, len(reply.Speech.Parts), len(reply.Speech.Choices), len(reply.Lines[0].Text))
	}
}

func TestMissingInWords(t *testing.T) {
	t.Parallel()
	for has, want := range map[int]string{0: "thirty", 1: "twenty-nine", 11: "nineteen", 30: "zero", 99: "zero"} {
		book := newBook(t, twoParts, steps(`{"say": "{missing}", "quest": "q", "part": "b"}`))
		scene := sceneWith(book, `[{"Name": "q", "State": "begun", "Parts": [{"Name": "b", "State": "begun"}]}]`)
		scene.Quests.List[0].Parts[0].Fields = character.Fields{"kills": json.Number(fmt.Sprint(has))}
		if reply, err := book.Say(scene, "t", story.Hello); err != nil || reply.Speech.Parts[0].Text != want {
			t.Error(has, reply, err)
		}
	}
}

func TestMistakesOfTheWorld(t *testing.T) {
	t.Parallel()
	for _, quest := range []string{
		`{"parts": [{"name": "no id"}]}`, `{"parts": [{"id": "a"}, {"id": "a"}]}`, `{"parts": [{"id": "a", "inside": "b"}, {"id": "b"}]}`,
		`{"parts": [{"id": "a", "needs_item": {"item": "apple"}}]}`, `{"parts": [{"id": "a", "needs_kills": -1}]}`, `null`, `{"parts": 5}`,
	} {
		if _, err := story.ReadQuest([]byte(`{"fields": ` + quest + `}`)); err == nil {
			t.Error(quest)
		}
	}
	for _, step := range []string{
		`{"go_on_with": "nowhere"}`, `{"answer": "", "with": "nobody"}`, `{"do": "start_part", "quest": "q", "part": "c"}`, `{"do": "say_aloud_one_of"}`,
		`{"do": "tell_weather"}`, `{"do": "tell_weather", "forecast": {"nothing": "a", "rain": "b", "snow": "c", "storm": "d", "fog": "e", "now_rain": "f", "now_snow": "g", "now_storm": "h", "now_fog": "i", "ends": "j"}}`,
		`{"choose": [{"if": [{"check": "quest_begun", "quest": "none"}], "steps": []}]}`, `{"choose": [{"steps": [{"go_on_with": "nowhere"}]}]}`,
	} {
		if err := newBook(t, twoParts, steps(step)).Check(); err == nil {
			t.Error(step)
		}
	}
	if err := newBook(t, twoParts, saysIf(`{"check": "part_begun", "quest": "q", "part": "c"}`)).Check(); err == nil {
		t.Error("an opening for a part that is not there")
	}
	if err := newBook(t, twoParts, steps(`{"say": "Fine."}`)).Check(); err != nil {
		t.Error(err)
	}
}

// A part that begins after the end of its quest begins that again.
func TestAPartAfterTheEnd(t *testing.T) {
	t.Parallel()
	book := newBook(t, twoParts, steps(`{"do": "complete_part", "quest": "q", "part": "a"}, {"do": "start_part", "quest": "q", "part": "b"}, {"do": "start_part", "quest": "q", "part": "a"}`))
	reply, err := book.Say(sceneWith(book, `[{"Name": "q", "State": "begun", "Parts": [{"Name": "a", "State": "begun"}]}]`), "t", story.Hello)
	if err != nil {
		t.Fatal(err)
	}
	if quest := reply.Own.Quests.List[0]; quest.State != story.Begun || len(quest.Parts) != 2 || quest.Parts[0].State != story.Completed || quest.Parts[1].State != story.Begun {
		t.Errorf("%+v", quest)
	}
}

func TestMistakesInGifts(t *testing.T) {
	t.Parallel()
	for step, isRight := range map[string]bool{
		`{"do": "give", "item": "apple", "holds": [{"proto": "alarm"}]}`: true, `{"do": "give", "item": "goldcoin"}`: true,
		`{"do": "give", "item": "alarm"}`: false, `{"do": "give", "item": "apple", "fields": {"artifact": "nothing"}}`: false,
	} {
		if err := newBook(t, twoParts, steps(step)).CheckGifts(); (err == nil) != isRight {
			t.Error(step, err)
		}
	}
	book, asked := newBook(t, twoParts, steps(`{"choose": [{"steps": [{"do": "send_to", "plane": "p", "layer": 1, "x": 2, "y": 3}]}]}`)), ""
	if err := book.Moves(func(plane string, level int32, x, y int64) error {
		asked = fmt.Sprint(plane, level, x, y)
		return story.ErrNothing
	}); !errors.Is(err, story.ErrNothing) || asked != "p1 2 3" {
		t.Error(err, asked)
	}
}

// What is saved of quests that the world does not know any more is kept, and
// nobody hears of it.
func TestUnknownQuestsAreKept(t *testing.T) {
	t.Parallel()
	book := newBook(t, twoParts, steps(`{"do": "start_part", "quest": "q", "part": "a"}`))
	scene := sceneWith(book, `[{"Name": "old", "State": "begun", "Fields": {"x": 1}}, {"Name": "q", "State": "begun", "Parts": [{"Name": "gone", "State": "begun"}]}]`)
	reply, err := book.Say(scene, "t", story.Hello)
	if err != nil {
		t.Fatal(err)
	}
	if list := reply.Own.Quests.List; len(list) != 2 || list[0].Fields["x"] == nil || len(list[1].Parts) != 2 || len(scene.Quests.List[1].Parts) != 1 {
		t.Errorf("%+v", list)
	}
	if journal := book.Journal(&reply.Own); len(journal) != 1 || len(journal[0].Parts) != 1 || journal[0].Parts[0].Need.Name != "apple" {
		t.Errorf("%+v", journal)
	}
}

// aTrigger is a book with a trigger that a test writes itself.
func aTrigger(t *testing.T, trigger string) (*story.Book, *story.Trigger, error) {
	t.Helper()
	book := newBook(t, twoParts, steps(`{"say": "Fine."}`))
	made, err := story.ReadTrigger([]byte(`{"fields": ` + trigger + `}`))
	if err != nil {
		return nil, nil, err
	}
	book.Triggers = map[string]*story.Trigger{"x": made}
	if err := errors.Join(book.Check(), book.CheckSpells(), book.CheckGifts()); err != nil {
		return nil, nil, err
	}
	return book, made, nil
}

// Every effect that goes with a trigger, and what it does.
func TestEffectsOfTriggers(t *testing.T) {
	t.Parallel()
	begun := `[{"Name": "q", "State": "begun", "Parts": [{"Name": "a", "State": "begun"}]}]`
	for _, test := range []struct {
		when, step, quests string
		isRight            func(*story.Event) bool
	}{
		{when: "reach", step: `{"tell": "Hello, {player}.", "color": "red"}`, isRight: func(event *story.Event) bool {
			return reflect.DeepEqual(event.Lines, []story.Line{{Kind: story.Told, Text: "Hello, Mira.", Color: "red"}})
		}},
		{when: "reach", step: `{"do": "hint", "text": "Look.", "help": "h", "seconds": 9}`, isRight: func(event *story.Event) bool {
			return reflect.DeepEqual(event.Lines, []story.Line{{Kind: story.Hint, Text: "Look.", Help: "h", Seconds: 9}})
		}},
		{when: "reach", step: `{"do": "start_part", "quest": "q", "part": "a"}`, isRight: func(event *story.Event) bool {
			return event.Own.Quests.List[0].Parts[0].State == story.Begun
		}},
		{when: "reach", step: `{"do": "complete_part", "quest": "q", "part": "a"}`, quests: begun, isRight: func(event *story.Event) bool {
			return event.Own.Quests.List[0].Parts[0].State == story.Completed
		}},
		{when: "pick_up", step: `{"do": "fail_part", "quest": "q", "part": "a"}`, quests: begun, isRight: func(event *story.Event) bool {
			return event.Own.Quests.List[0].Parts[0].State == story.Failed
		}},
		{when: "reach", step: `{"do": "give", "item": "sword", "count": 1}`, isRight: func(event *story.Event) bool {
			return len(event.Own.Carried.Stacks) == 2
		}},
		{when: "reach", step: `{"do": "take", "item": "apple", "count": 2}`, isRight: func(event *story.Event) bool {
			return len(event.Own.Carried.Stacks) == 0
		}},
		{when: "reach", step: `{"do": "send_to", "plane": "p", "layer": 1, "x": 2, "y": 3, "sets_safe_place": true}`, isRight: func(event *story.Event) bool {
			return reflect.DeepEqual(event.Move, &story.Move{Plane: "p", Level: 1, X: 2, Y: 3, IsNewSafe: true})
		}},
		{when: "pick_up", step: `{"do": "change_item", "fields": {"is_quest_item": true, "bonus": {"strength": 2}}}`, isRight: func(event *story.Event) bool {
			return len(event.Change) == 2 && event.Change["is_quest_item"] == true && event.Change["bonus.strength"] != nil
		}},
	} {
		book, trigger, err := aTrigger(t, `{"when": "`+test.when+`", "cases": [{"steps": [`+test.step+`]}]}`)
		if err != nil {
			t.Error(test.step, err)
			continue
		}
		scene := sceneWith(book, test.quests, character.Item{Definition: "apple", Count: 2})
		if event, err := book.Happen(scene, trigger); err != nil || event.Prevents || !test.isRight(event) {
			t.Errorf("%s: %+v, %v", test.step, event, err)
		}
	}
}

// The first case that holds counts, by what is so before anything happens, and
// what is not possible changes nothing.
func TestCasesOfTriggers(t *testing.T) {
	t.Parallel()
	book, trigger, err := aTrigger(t, `{"when": "use_item", "item": "apple", "cases": [
		{"if": [{"check": "used_on", "layer": "wall", "named": "tree", "tiles": 1}, {"check": "carries", "item": "apple"}], "prevents": true,
			"steps": [{"do": "take", "item": "apple", "count": 1}, {"tell": "one"}]},
		{"if": [{"check": "used_on", "layer": "wall", "named": "tree", "tiles": 3}], "steps": [{"tell": "two"}, {"do": "take", "item": "sword", "count": 1}]},
		{"if": [{"check": "carries", "item": "sword"}], "steps": [{"tell": "three"}]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if book.ForUse("apple") != trigger || book.ForUse("sword") != nil {
		t.Error("the wrong trigger")
	}
	for _, test := range []struct {
		away     int64
		list     []character.Item
		said     string
		prevents bool
		fails    bool
	}{
		{away: 1, list: []character.Item{{Definition: "apple", Count: 1}}, said: "one", prevents: true},
		{away: 1, list: []character.Item{{Definition: "sword", Count: 1}}, said: "two"},
		{away: 2, list: []character.Item{{Definition: "apple", Count: 1}}, fails: true},
		{away: 4, list: []character.Item{{Definition: "apple", Count: 1}, {Definition: "sword", Count: 1}}, said: "three"},
		{away: 4},
	} {
		scene := sceneWith(book, "", test.list...)
		scene.IsNear = func(layer, named string, tiles int64) bool {
			return layer == "wall" && named == "tree" && test.away <= tiles
		}
		event, err := book.Happen(scene, trigger)
		if test.fails {
			if !errors.Is(err, story.ErrNotPossible) || event != nil {
				t.Errorf("%+v: %+v, %v", test, event, err)
			}
			continue
		}
		said := ""
		if err == nil && len(event.Lines) > 0 {
			said = event.Lines[0].Text
		}
		if err != nil || said != test.said || event.Prevents != test.prevents {
			t.Errorf("%+v: %+v, %v", test, event, err)
		}
	}
}

func TestStepsWithADirection(t *testing.T) {
	t.Parallel()
	book, trigger, err := aTrigger(t, `{"when": "reach", "cases": [{"if": [{"check": "faces", "direction": "west"}], "steps": [{"tell": "west"}]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	for faces, lines := range map[string]int{"west": 1, "southwest": 0, "east": 0} {
		scene := sceneWith(book, "")
		scene.Faces = faces
		if event, err := book.Happen(scene, trigger); err != nil || len(event.Lines) != lines {
			t.Errorf("%s: %+v, %v", faces, event, err)
		}
	}
	if _, err := book.Happen(sceneWith(book, ""), trigger); !errors.Is(err, story.ErrNotPossible) {
		t.Error(err)
	}
}

// Whatever the server cannot do is found when the world loads.
func TestMistakesInTriggers(t *testing.T) {
	t.Parallel()
	reach := func(inside string) string { return `{"when": "reach", "cases": [{` + inside + `, "steps": []}]}` }
	does := func(when, step string) string {
		return `{"when": "` + when + `", "cases": [{"steps": [` + step + `]}]}`
	}
	for _, trigger := range []string{
		`{"when": "say", "cases": [{"steps": []}]}`, `{"when": "reach", "cases": []}`, `{"when": "reach", "item": "apple", "cases": [{"steps": []}]}`,
		`{"when": "use_item", "cases": [{"steps": []}]}`, `{"when": "reach", "new": 1, "cases": [{"steps": []}]}`,
		`{"when": "reach", "stays_for_others": true, "cases": [{"steps": []}]}`, reach(`"prevents": true`), reach(`"new": true`),
		reach(`"if": [{"check": "new"}]`), reach(`"if": [{"check": "friend_of", "faction": "f"}]`), reach(`"if": [{"check": "has_region_map"}]`),
		reach(`"if": [{"check": "speaker_fights"}]`), reach(`"if": [{"check": "has_offers", "not": true}]`), reach(`"if": [{"check": "faces", "direction": "up"}]`),
		reach(`"if": [{"check": "used_on", "layer": "wall", "named": "tree", "tiles": 1}]`), reach(`"if": [{"check": "quest_begun"}]`),
		reach(`"if": [{"check": "part_begun", "quest": "q", "part": "c"}]`), reach(`"if": [{"check": "part_begun", "quest": "q"}]`),
		reach(`"if": [{"check": "knows_spell", "spell": "none"}]`),
		`{"when": "use_item", "item": "apple", "cases": [{"if": [{"check": "used_on", "layer": "living", "named": "rat", "tiles": 1}], "steps": []}]}`,
		`{"when": "use_item", "item": "apple", "cases": [{"if": [{"check": "used_on", "layer": "wall", "named": "tree", "tiles": 9}], "steps": []}]}`,
		`{"when": "use_item", "item": "apple", "cases": [{"if": [{"check": "used_on", "layer": "wall", "tiles": 1}], "steps": []}]}`,
		does("reach", `{"do": "new"}`), does("reach", `{"do": "cast", "spell": "s"}`), does("reach", `{"do": "say_aloud", "text": "x"}`), does("reach", `{"do": "close"}`),
		does("reach", `{"do": "open_trade"}`), does("reach", `{"do": "attack_player"}`), does("reach", `{"say": "x"}`), does("reach", `{"answer": "x"}`),
		does("reach", `{"tell": "I am {speaker}."}`), does("reach", `{"tell": "x", "do": "hint"}`), does("reach", `{}`),
		does("reach", `{"do": "change_item", "fields": {"a": 1}}`), does("pick_up", `{"do": "change_item"}`), does("reach", `{"do": "give"}`),
		does("reach", `{"do": "start_part", "quest": "q", "part": "c"}`), does("reach", `{"do": "start_part", "quest": "q"}`), does("reach", `{"do": "teach", "spell": "none"}`),
		does("reach", `{"do": "give", "item": "alarm"}`),
		`{"when": "pick_up", "stays_for_others": true, "cases": [{"steps": []}]}`,
		`{"when": "pick_up", "stays_for_others": true, "cases": [{"prevents": true, "steps": [{"do": "give", "item": "apple"}]}]}`,
		`{"when": "pick_up", "stays_for_others": true, "cases": [{"steps": [{"do": "change_item", "fields": {"is_quest_item": true}}, {"do": "change_item", "fields": {"is_quest_item": false}}]}]}`,
		reach(`"if": [{"check": "carries"}]`), reach(`"if": [{"check": "carries", "named": "lamp"}]`), reach(`"if": [{"check": "gender", "gender": "mael"}]`), reach(`"if": [{"check": "knows_spell"}]`),
		`{"when": "pick_up", "stays_for_others": true, "cases": [{"if": [{"check": "quest_begun", "quest": "q"}], "prevents": true, "steps": []}]}`,
	} {
		if _, _, err := aTrigger(t, trigger); err == nil {
			t.Error("no mistake is found in", trigger)
		}
	}
	book, trigger, err := aTrigger(t, `{"when": "use_item", "item": "apple", "cases": [{"steps": []}]}`)
	if err != nil {
		t.Fatal(err)
	}
	book.Triggers["y"] = trigger
	if err := book.Check(); err == nil {
		t.Error("two triggers for one item")
	}
}

// Items in conditions of triggers are looked up as well, so that a misspelled one
// is found.
func TestItemsOfTriggers(t *testing.T) {
	t.Parallel()
	book, _, err := aTrigger(t, `{"when": "use_item", "item": "sword", "cases": [{"if": [{"check": "carries", "item": "lamp"}], "steps": [{"do": "give", "item": "letter"}]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	book.Items(func(definition string, _ bool) { found[definition] = true })
	if !found["sword"] || !found["lamp"] || !found["letter"] {
		t.Error(found)
	}
}
