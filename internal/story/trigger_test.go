package story

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/items"
)

// The lists of what a trigger can use have exactly what the server does. If one
// of them forgets something, a world that needs it would load and then fail.
func TestListsOfTriggers(t *testing.T) {
	t.Parallel()
	known := func(err error, name string) bool {
		return !errors.Is(err, ErrNotPossible) || !strings.Contains(err.Error(), name)
	}
	catalog, err := items.NewCatalog(map[string]items.Definition{"i": {All: items.Fields{"kind": "misc", "name": "i"}}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	quest := &Quest{Parts: []Part{{ID: "p"}}}
	book := &Book{Quests: map[string]*Quest{"q": quest}, Catalog: catalog}
	scene := &Scene{Faces: "west", IsNear: func(string, string, int64) bool { return true }, Random: rand.New(rand.NewPCG(1, 2)), Keys: &items.NewKeys{}}
	scene.Carried = items.Bring(book.Catalog, &character.Items{}, 7, 100)
	for name := range checks {
		if _, err := book.holds(scene, &Condition{Check: name, Quest: "q", Part: "p"}); !known(err, name) {
			t.Errorf("the condition %q is not built: %v", name, err)
		}
	}
	for name := range effects {
		run := &run{book: book, scene: scene, reply: Reply{Own: scene.Own}}
		if err := run.act(&Step{Do: name, Quest: "q", Part: "p", Item: "i", Texts: []string{"x"}}); !known(err, "yet: "+name) {
			t.Errorf("the effect %q is not built: %v", name, err)
		}
	}
}
