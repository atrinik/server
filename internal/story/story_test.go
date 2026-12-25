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
