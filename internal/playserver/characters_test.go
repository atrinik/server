package playserver

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/session"
)

// choosing is a browser that knows the list of characters.
func (harness *harness) choosing() *browser {
	harness.Helper()
	browser := harness.connect()
	features := []playv1alpha1.Feature{featureWorld, playv1alpha1.Feature_FEATURE_WALKING, playv1alpha1.Feature_FEATURE_CORRECTIONS, playv1alpha1.Feature_FEATURE_CHARACTERS}
	browser.send(hello(features...))
	if told := browser.next().GetHello().GetFeatures(); !slices.Equal(told, features) {
		harness.Fatal(told)
	}
	return browser
}

func register(code, name, password string) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Register{Register: &playv1alpha1.Register{Invite: code, Name: name, Password: password}}}
}

func makeCharacter(request uint32, name string, look uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_MakeCharacter{MakeCharacter: &playv1alpha1.MakeCharacter{Request: request, Name: name, Look: look}}}
}

func nameCharacter(request, number uint32, name string) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_NameCharacter{NameCharacter: &playv1alpha1.NameCharacter{Request: request, Character: number, Name: name}}}
}

func enter(request, number uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Enter{Enter: &playv1alpha1.Enter{Request: request, Character: number}}}
}

func leave(request uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Leave{Leave: &playv1alpha1.Leave{Request: request}}}
}

func stay(request uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Stay{Stay: &playv1alpha1.Stay{Request: request}}}
}

// until reads on until a message is what the caller looks for.
func (browser *browser) until(what string, isIt func(*playv1alpha1.ServerMessage) bool) *playv1alpha1.ServerMessage {
	browser.Helper()
	for {
		message := browser.next()
		if isIt(message) {
			return message
		}
		if message.GetRefused() != nil || message.GetGoodbye() != nil || message.GetLoginRefused() != nil {
			browser.Fatal("instead of", what, "came", message)
		}
	}
}

func (browser *browser) characters(request uint32) *playv1alpha1.Characters {
	browser.Helper()
	list := browser.until("the list", func(message *playv1alpha1.ServerMessage) bool { return message.GetCharacters() != nil }).GetCharacters()
	if list.GetRequest() != request || len(list.GetLooks()) != 2 {
		browser.Fatal(list)
	}
	return list
}

func (browser *browser) comes() *playv1alpha1.Arrived {
	browser.Helper()
	return browser.until("the world", func(message *playv1alpha1.ServerMessage) bool { return message.GetArrived() != nil }).GetArrived()
}

func (browser *browser) refusedRequest(request uint32, reason playv1alpha1.Refused_Reason) *playv1alpha1.Refused {
	browser.Helper()
	for {
		message := browser.next()
		if refused := message.GetRefused(); refused != nil {
			if refused.GetRequest() != request || refused.GetReason() != reason {
				browser.Fatal(refused)
			}
			return refused
		}
		if message.GetPositions() == nil && message.GetSight() == nil && message.GetSaving() == nil {
			browser.Fatal(message)
		}
	}
}

// walkEast makes steps with these numbers, and waits until they are made.
func (browser *browser) walkEast(from, to uint32) *playv1alpha1.Self {
	browser.Helper()
	for number := from; number <= to; number++ {
		browser.send(steps(number))
	}
	return browser.until("an answer", func(message *playv1alpha1.ServerMessage) bool {
		return message.GetPositions().GetSelf().GetLastStep() == to
	}).GetPositions().GetSelf()
}

func TestRegisterMakeWalkAndLeave(t *testing.T) { bothWays(t, testRegisterMakeWalkAndLeave) }

func testRegisterMakeWalkAndLeave(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	player := harness.choosing()
	player.send(register("secret-code", "new-login", testPassword))
	token := player.loggedIn()
	if list := player.characters(0); len(list.GetCharacters()) != 0 || list.GetLooks()[0].GetRace() != "dwarf" || list.GetLooks()[0].GetGender() != playv1alpha1.Look_GENDER_FEMALE ||
		list.GetLooks()[1].GetNumber() != 2 || list.GetLooks()[1].GetImage() != "human.111" || list.GetLooks()[1].GetGender() != playv1alpha1.Look_GENDER_MALE {
		t.Fatal(list)
	}
	player.send(makeCharacter(1, "Mira Test", 1))
	list := player.characters(1)
	if mira := list.GetCharacters()[0]; len(list.GetCharacters()) != 1 || mira.GetNumber() != 1 || mira.GetName() != "Mira Test" || mira.GetPlace() != "Test Town" ||
		mira.GetInWorld() || mira.GetLook().GetNumber() != 0 || mira.GetLook().GetRace() != "dwarf" {
		t.Fatal(list)
	}
	player.send(enter(2, 1))
	first := player.comes()
	own := player.until("the player", func(message *playv1alpha1.ServerMessage) bool { return message.GetSight() != nil }).GetSight().GetThings()[0]
	if own.GetName() != "Mira Test" || own.GetImage() != "dwarf.111" {
		t.Fatal(own)
	}
	at := player.walkEast(1, 5)
	player.send(stay(2)) // The answer was on its way.
	player.send(leave(3))
	if list := player.characters(3); list.GetCharacters()[0].GetInWorld() {
		t.Fatal(list)
	}
	// What was on its way does no harm.
	player.send(steps(9))
	player.send(enter(4, 1))
	second := player.comes()
	if second.GetSelf().GetPosition().GetX() != at.GetPosition().GetX() || second.GetArrival() <= first.GetArrival() || second.GetOwnId() <= first.GetOwnId() || second.GetSelf().GetLastStep() != 9 && way == overSocket {
		t.Fatal(second, "after", first)
	}
	at = player.walkEast(10, 12)
	player.cut()
	// After a break the player is in the world at once.
	again := harness.choosing()
	again.send(resume(token))
	token = again.loggedIn()
	if third := again.comes(); third.GetSelf().GetPosition().GetX() != at.GetPosition().GetX() || third.GetArrival() != 1 {
		t.Fatal(third)
	}
	again.send(leave(1))
	again.characters(1)
	again.cut()
	last := harness.choosing()
	last.send(resume(token))
	last.loggedIn()
	last.characters(0) // It was at the list.
	for _, secret := range []string{"secret-code", "new-login", testPassword, "Mira", "Test Town"} {
		if strings.Contains(harness.log.String(), secret) {
			t.Fatal("the log names", secret)
		}
	}
}

func TestRegisterIsRefused(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.FailedLoginsPerSource = 7 })
	player := harness.choosing()
	// Without a code nobody learns anything else, not even that saving fails.
	player.send(register("wrong-code", "one", "short"))
	player.refused(playv1alpha1.LoginRefused_REASON_WRONG_INVITE)
	for _, try := range []struct {
		name, password string
		reason         playv1alpha1.LoginRefused_Reason
	}{{"a;b", testPassword, playv1alpha1.LoginRefused_REASON_NAME_NOT_ALLOWED}, {"one", testPassword, playv1alpha1.LoginRefused_REASON_NAME_TAKEN}, {"four", "short", playv1alpha1.LoginRefused_REASON_PASSWORD_NOT_ALLOWED}} {
		player.send(register("secret-code", try.name, try.password))
		player.refused(try.reason)
	}
	harness.fake.setBroken(true)
	player.send(register("secret-code", "four", testPassword))
	player.refused(playv1alpha1.LoginRefused_REASON_CANNOT_SAVE)
	harness.fake.setBroken(false)
	player.send(register("secret-code", "four", testPassword))
	player.loggedIn()
	player.characters(0)
	// The one that succeeded counted too.
	other := harness.choosing()
	other.send(register("secret-code", "five", testPassword))
	other.refused(playv1alpha1.LoginRefused_REASON_WRONG_INVITE)
	other.send(register("secret-code", "five", testPassword))
	if wait := other.refused(playv1alpha1.LoginRefused_REASON_TOO_MANY_ATTEMPTS); wait == 0 {
		t.Fatal("no time to wait")
	}
	if log := harness.log.String(); strings.Contains(log, "secret") || strings.Contains(log, "four") {
		t.Fatal(log)
	}
}

func TestRequestsAreRefused(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.MessageBurst = 100 })
	other := harness.choosing()
	other.login("two")
	other.characters(0)
	other.send(makeCharacter(1, "Taken", 1))
	other.characters(1)
	player := harness.choosing()
	player.login("one")
	player.characters(0)
	for index, name := range []string{"abc", "Two  Spaces", "Ännchen", "-Mira"} {
		player.send(makeCharacter(uint32(index+1), name, 1))
		player.refusedRequest(uint32(index+1), playv1alpha1.Refused_REASON_NAME_NOT_ALLOWED)
	}
	player.send(makeCharacter(7, "Mira", 3))
	player.refusedRequest(7, playv1alpha1.Refused_REASON_UNSPECIFIED)
	player.send(enter(7, 1))
	player.refusedRequest(7, playv1alpha1.Refused_REASON_UNSPECIFIED)
	for range takenNames {
		player.send(makeCharacter(8, "tAKEN", 1))
		player.refusedRequest(8, playv1alpha1.Refused_REASON_NAME_TAKEN)
	}
	player.send(makeCharacter(9, "Taken", 1))
	if wait := player.refusedRequest(9, playv1alpha1.Refused_REASON_TOO_MANY_ATTEMPTS).GetRetrySeconds(); wait == 0 || wait > 30 {
		t.Fatal(wait)
	}
	for index := range 15 {
		other.send(makeCharacter(1, fmt.Sprint("Other ", index), 1))
		other.characters(1)
	}
	other.send(makeCharacter(2, "One more", 1))
	other.refusedRequest(2, playv1alpha1.Refused_REASON_TOO_MANY_CHARACTERS)
	other.send(nameCharacter(3, 1, "New Name"))
	other.refusedRequest(3, playv1alpha1.Refused_REASON_UNSPECIFIED)
	if count := harness.metric(`atrinik_requests_refused_total{reason="name-taken"}`); count != takenNames {
		t.Fatal(count)
	}
}

func TestMessagesAtTheWrongTime(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	atList := func() *browser {
		player := harness.choosing()
		player.login("one")
		player.characters(0)
		return player
	}
	inWorld := func() *browser {
		player := harness.choosing()
		player.login("two")
		if len(player.characters(0).GetCharacters()) == 0 {
			player.send(makeCharacter(1, "Mira", 1))
			player.characters(1)
		}
		player.send(enter(2, 1))
		player.comes()
		return player
	}
	exit := &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_UseExit{UseExit: &playv1alpha1.UseExit{Arrival: 1}}}
	for name, test := range map[string]struct {
		player  func() *browser
		message *playv1alpha1.ClientMessage
	}{
		"registering without the feature": {harness.seeing, register("secret-code", "four", testPassword)},
		"entering before the login":       {harness.choosing, enter(1, 1)},
		"staying before the login":        {harness.choosing, stay(1)},
		"registering twice":               {atList, register("secret-code", "four", testPassword)},
		"leaving at the list":             {atList, leave(1)},
		"an exit before any arrival":      {atList, exit},
		"making in the world":             {inWorld, makeCharacter(3, "Other", 1)},
		"naming in the world":             {inWorld, nameCharacter(3, 1, "Other")},
		"entering in the world":           {inWorld, enter(3, 1)},
	} {
		player := test.player()
		player.send(test.message)
		for {
			if message := player.next(); message.GetGoodbye() != nil {
				if message.GetGoodbye().GetReason() != playv1alpha1.Goodbye_REASON_BAD_MESSAGE {
					t.Error(name, message)
				}
				break
			} else if message.GetRefused() != nil || message.GetCharacters() != nil || message.GetLoggedIn() != nil {
				t.Error(name, message)
				break
			}
		}
	}
	// After one arrival an exit can have been on its way.
	player := inWorld()
	player.send(leave(3))
	player.characters(3)
	player.send(exit)
	player.send(enter(4, 1))
	player.comes()
}

// A page from before there was a list enters at once, and the player names the
// character later.
func TestPagesWithoutTheList(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	page := harness.seeing()
	page.login("one")
	page.arrives()
	at := page.walkEast(1, 4)
	player := harness.choosing()
	player.login("one")
	list := player.characters(0)
	if one := list.GetCharacters()[0]; len(list.GetCharacters()) != 1 || one.GetName() != "" || !one.GetInWorld() || one.GetLook().GetImage() != "human.111" {
		t.Fatal(list)
	}
	player.send(enter(1, 1))
	player.refusedRequest(1, playv1alpha1.Refused_REASON_NAME_MISSING)
	player.send(nameCharacter(2, 1, "Mira"))
	if list := player.characters(2); list.GetCharacters()[0].GetName() != "Mira" {
		t.Fatal(list)
	}
	player.send(enter(3, 1))
	if arrived := player.comes(); arrived.GetSelf().GetPosition().GetX() != at.GetPosition().GetX() {
		t.Fatal(arrived)
	}
	// Of several it takes the one in the world, or the one played last.
	player.send(leave(4))
	player.characters(4)
	player.send(makeCharacter(5, "Second", 1))
	player.characters(5)
	player.send(enter(6, 2))
	player.comes()
	for range 2 {
		page = harness.seeing()
		page.login("one")
		page.comes()
		if own := page.until("the player", func(message *playv1alpha1.ServerMessage) bool { return message.GetSight() != nil }).GetSight().GetThings()[0]; own.GetName() != "Second" {
			t.Fatal(own)
		}
		player = harness.choosing()
		player.login("one")
		if list := player.characters(0); !list.GetCharacters()[1].GetInWorld() || list.GetCharacters()[0].GetInWorld() {
			t.Fatal(list)
		}
		player.send(enter(1, 2))
		player.comes()
		player.send(leave(2))
		player.characters(2)
		harness.waitFor("it is saved", func() bool {
			_, isWaiting := harness.server.options.Saver.Latest(2)
			return !isWaiting
		})
		harness.fake.mu.Lock()
		harness.fake.all[0].Saved = time.Unix(1, 0)
		harness.fake.mu.Unlock()
	}
}

// Somebody comes back with another page than the one that had the token.
func TestComesBackWithoutAName(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	page := harness.seeing()
	token := page.login("one")
	page.arrives()
	player := harness.choosing()
	player.send(resume(token))
	player.loggedIn()
	if list := player.characters(0); !list.GetCharacters()[0].GetInWorld() {
		t.Fatal(list)
	}
	if _, _, playing := harness.server.sessions.Count(); playing != 0 {
		t.Fatal("nobody plays it")
	}
}

func TestAnotherCharacterLeavesFirst(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.Resume = 2 * time.Second })
	player := harness.choosing()
	player.login("one")
	player.characters(0)
	for index, name := range []string{"First", "Second"} {
		player.send(makeCharacter(uint32(index+1), name, 1))
		player.characters(uint32(index + 1))
	}
	player.send(enter(3, 1))
	player.comes()
	elsewhere := harness.choosing()
	elsewhere.login("one")
	if list := elsewhere.characters(0); !list.GetCharacters()[0].GetInWorld() {
		t.Fatal(list)
	}
	elsewhere.send(enter(1, 2))
	elsewhere.comes()
	harness.waitFor("only one is there", func() bool { return harness.server.sessions.Present(1) == 2 })
	// Whoever waits at the list sees the other one go when its time is over.
	last := harness.choosing()
	last.login("one")
	last.characters(0)
	if list := last.characters(0); list.GetCharacters()[1].GetInWorld() {
		t.Fatal(list)
	}
}

func TestSavingFails(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.AliveEvery = 100 * time.Millisecond })
	player, waiting := harness.choosing(), harness.choosing()
	player.login("one")
	player.characters(0)
	player.send(makeCharacter(1, "Mira", 1))
	player.characters(1)
	waiting.login("two")
	waiting.characters(0)
	waiting.send(makeCharacter(1, "Other", 1))
	waiting.characters(1)
	player.send(enter(3, 1))
	player.comes()
	harness.waitFor("it is saved", func() bool { return harness.server.options.Saver.Unsaved() == 0 })
	// Now only writing fails, for more than a minute.
	harness.fake.setFull(true)
	at := player.walkEast(1, 6)
	player.send(leave(4))
	player.characters(4)
	harness.late.Store(int64(2 * time.Minute))
	isSaving := func(failing bool) func(*playv1alpha1.ServerMessage) bool {
		return func(message *playv1alpha1.ServerMessage) bool {
			return message.GetSaving() != nil && message.GetSaving().GetFailing() == failing
		}
	}
	player.until("the bad news", isSaving(true))
	waiting.until("the bad news", isSaving(true))
	waiting.send(enter(2, 1))
	waiting.refusedRequest(2, playv1alpha1.Refused_REASON_CANNOT_SAVE)
	waiting.send(makeCharacter(3, "Third", 1))
	waiting.refusedRequest(3, playv1alpha1.Refused_REASON_CANNOT_SAVE)
	newcomer := harness.choosing()
	newcomer.send(register("wrong-code", "four", testPassword))
	newcomer.refused(playv1alpha1.LoginRefused_REASON_WRONG_INVITE)
	newcomer.send(register("secret-code", "four", testPassword))
	newcomer.refused(playv1alpha1.LoginRefused_REASON_CANNOT_SAVE)
	page := harness.seeing()
	page.send(login("two", testPassword))
	page.refused(playv1alpha1.LoginRefused_REASON_UNSPECIFIED)
	// All works again, and nothing was forgotten.
	harness.fake.setFull(false)
	player.until("the good news", isSaving(false))
	player.send(enter(5, 1))
	if arrived := player.comes(); arrived.GetSelf().GetPosition().GetX() != at.GetPosition().GetX() {
		t.Fatal(arrived)
	}
	if strings.Contains(harness.log.String(), "secret") {
		t.Fatal(harness.log.String())
	}
}

// Several log in at once while the player is in the world. Nobody is taken back
// to an older place, and only one character is ever there.
func TestEnteringRaces(t *testing.T) {
	t.Parallel()
	harness := start(t, func(limits *Limits) { limits.FailedLoginsPerName, limits.FailedLoginsPerSource = 1000, 1000 })
	player := harness.choosing()
	player.login("one")
	player.characters(0)
	for index, name := range []string{"First", "Second"} {
		player.send(makeCharacter(uint32(index+1), name, 1))
		player.characters(uint32(index + 1))
	}
	var lastX [3]int32
	for round := range 24 {
		player = harness.choosing()
		player.login("one")
		player.characters(0)
		number := uint32(round%2 + 1)
		player.send(enter(1, number))
		arrived := player.comes()
		if x := arrived.GetSelf().GetPosition().GetX(); lastX[number] != 0 && x != lastX[number] {
			t.Fatalf("in round %d it is at %d instead of %d", round, x, lastX[number])
		}
		lastX[number] = player.walkEast(1, 2).GetPosition().GetX()
		if round%3 == 0 {
			player.send(leave(2))
		}
	}
}

func TestSavedPlaceIsGone(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	player := harness.choosing()
	player.login("one")
	player.characters(0)
	player.send(makeCharacter(1, "Mira", 1))
	player.characters(1)
	harness.fake.mu.Lock()
	harness.fake.states[session.Character(1)] = character.State{Self: &character.Self{At: character.Place{Plane: "gone"}}}
	harness.fake.mu.Unlock()
	player.send(enter(2, 1)) // A place that is not there any more leads to the start.
	if arrived := player.comes(); arrived.GetSelf().GetPosition().GetX() != 36*1024+512 {
		t.Fatal(arrived)
	}
}
