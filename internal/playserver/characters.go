package playserver

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/accounts"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/looks"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
)

// An account may hear at most five times in any minute that a name is taken:
// three times at once, and then twice a minute.
const (
	takenNames          = 3
	takenNamesPerMinute = 2.0
)

// knowledge is what a browser has been told on this connection, so that the
// numbers in it go on when the player enters again.
type knowledge struct {
	lastStep, arrival, things, items uint32
	speeches, quests, questParts     uint32
	offers                           uint32
}

func (knowledge *knowledge) add(update *game.Update) {
	if arrived := update.Arrived; arrived != nil {
		knowledge.arrival = max(knowledge.arrival, arrived.Self.Arrival)
		knowledge.things = max(knowledge.things, arrived.Own)
	}
	if update.Sight != nil {
		for _, one := range update.Sight.Others {
			knowledge.things = max(knowledge.things, one.ID)
		}
		for _, one := range update.Sight.Things {
			knowledge.things = max(knowledge.things, one.ID)
		}
	}
	if update.Inventory != nil {
		for index := range update.Inventory.Items {
			knowledge.items = max(knowledge.items, update.Inventory.Items[index].ID)
		}
	}
	if update.Contents != nil {
		for index := range update.Contents.Items {
			knowledge.items = max(knowledge.items, update.Contents.Items[index].ID)
		}
	}
	if speech := update.Speech; speech != nil {
		knowledge.speeches = max(knowledge.speeches, speech.Number)
		for _, number := range speech.Items {
			knowledge.items = max(knowledge.items, number)
		}
	}
	if update.Trade != nil {
		for index := range update.Trade.Offers {
			offer := &update.Trade.Offers[index]
			knowledge.offers = max(knowledge.offers, offer.Number)
			if offer.Item != nil {
				knowledge.items = max(knowledge.items, offer.Item.ID)
			}
			for _, cost := range offer.Costs {
				knowledge.items = max(knowledge.items, cost.ID)
			}
		}
	}
	if update.Journal != nil {
		for _, one := range update.Journal.Quests {
			knowledge.quests = max(knowledge.quests, one.Number)
		}
		for _, one := range update.Journal.Parts {
			knowledge.questParts = max(knowledge.questParts, one.Number)
		}
	}
}

func (connection *connection) register(register *playv1alpha1.Register) *ending {
	server, now := connection.server, time.Now()
	result := func(result string) { server.count("atrinik_logins_total", 1, "kind", "register", "result", result) }
	denied := func(reason playv1alpha1.LoginRefused_Reason) *ending {
		result("denied")
		return connection.refuse(reason, 0)
	}
	failed := func() *ending {
		result("error")
		server.report("register.error", "an account could not be created")
		return connection.refuse(playv1alpha1.LoginRefused_REASON_CANNOT_SAVE, 0)
	}
	// Every attempt counts like a failed login and is never given back.
	if wait, ok := connection.takeAttempt(loginName{connection.source, accounts.NameKey(register.GetName())}, now); !ok {
		result("over-limit")
		return connection.refuse(playv1alpha1.LoginRefused_REASON_TOO_MANY_ATTEMPTS, wait)
	}
	// Only somebody with a code learns anything else.
	if err := server.options.Accounts.CheckInvite(connection.open, register.GetInvite()); connection.open.Err() != nil {
		return nil // The reason comes from the reader.
	} else if errors.Is(err, accounts.ErrInvite) {
		return denied(playv1alpha1.LoginRefused_REASON_WRONG_INVITE)
	} else if err != nil {
		return failed()
	}
	if server.options.Saver.IsFailing() {
		return denied(playv1alpha1.LoginRefused_REASON_CANNOT_SAVE)
	}
	account, err := server.options.Accounts.Register(connection.open, register.GetInvite(), register.GetName(), register.GetPassword())
	server.observe("password-check", time.Since(now))
	switch {
	case connection.open.Err() != nil:
		return nil
	case err == nil:
	case errors.Is(err, accounts.ErrInvite): // Somebody else has just used it up.
		return denied(playv1alpha1.LoginRefused_REASON_WRONG_INVITE)
	case errors.Is(err, accounts.ErrName):
		return denied(playv1alpha1.LoginRefused_REASON_NAME_NOT_ALLOWED)
	case errors.Is(err, accounts.ErrNameTaken):
		return denied(playv1alpha1.LoginRefused_REASON_NAME_TAKEN)
	case errors.Is(err, accounts.ErrPassword):
		return denied(playv1alpha1.LoginRefused_REASON_PASSWORD_NOT_ALLOWED)
	case errors.Is(err, accounts.ErrBusy):
		server.limited("password-checks")
		result("over-limit")
		return connection.refuse(playv1alpha1.LoginRefused_REASON_TOO_MANY_ATTEMPTS, busyTime)
	default:
		return failed()
	}
	result("accepted")
	seat, token := server.sessions.Login(account)
	return connection.sit(seat, token)
}

// goOn leads to the world or to the list after the player has got the account.
func (connection *connection) goOn() *ending {
	id, isPlaying := connection.seat.Character()
	if isPlaying && id != 0 {
		end, reason := connection.enter(id)
		if end != nil || reason == noRefusal {
			return end
		}
		connection.seat.StopPlaying() // Nobody plays it from the list.
	}
	return connection.sendList(0)
}

// storageFailed ends the connection, unless it has ended.
func (connection *connection) storageFailed() *ending {
	if connection.open.Err() != nil {
		return endUnsure
	}
	connection.server.report("character.error", "characters could not be read")
	return endInternal
}

func (server *Server) report(event, text string) {
	server.options.Logger.Event(context.Background(), slog.LevelError, "storage", event, text)
}

// noRefusal is the reason if nothing was refused.
const noRefusal playv1alpha1.Refused_Reason = -1

// enter brings a character of this account into the world. It returns why it
// refuses to, or noRefusal.
func (connection *connection) enter(id session.Character) (*ending, playv1alpha1.Refused_Reason) {
	server := connection.server
	all, err := server.options.Accounts.Characters(connection.open, connection.seat.Account())
	if err != nil {
		return connection.storageFailed(), 0
	}
	var chosen *accounts.Character
	for index := range all {
		if all[index].ID == id {
			chosen = &all[index]
		}
	}
	if chosen == nil {
		return nil, playv1alpha1.Refused_REASON_UNSPECIFIED
	}
	if chosen.Name == "" {
		return nil, playv1alpha1.Refused_REASON_NAME_MISSING
	}
	look := server.options.World.PlayerLook(chosen.Look)
	entry := game.Entry{
		ID: id, Seat: connection.seat.Number(), Name: chosen.Name, Look: look.Look, Strength: look.Strength, StartingItems: look.StartingItems,
		Fighter: look.Fighter, SeesItems: connection.hasItems, KnowsSpeed: connection.knowsSpeed, SeesFights: connection.seesFights,
		SeesTalks: connection.seesTalks, IsMale: look.IsMale, IsFemale: look.IsFemale,
		LastStep: connection.known.lastStep, Arrivals: connection.known.arrival, Things: connection.known.things, Items: connection.known.items,
		SeesTrade: connection.seesTrade, SeesWeather: connection.seesWeather, SeesFigures: connection.seesFigures, SeesDyes: connection.seesDyes, SeesChoices: connection.seesChoices, People: look.People, SeesResting: connection.seesResting, Offers: connection.known.offers,
		Speeches: connection.known.speeches, Quests: connection.known.quests, QuestParts: connection.known.questParts,
	}
	for {
		present, _ := connection.seat.Character()
		entry.State = nil
		if present != id {
			if server.options.Saver.IsFailing() {
				return nil, playv1alpha1.Refused_REASON_CANNOT_SAVE
			}
			// If it has just left, its last copy must be there first.
			if end := connection.sync(); end != nil {
				return end, 0
			}
			state, err := server.options.Saver.Load(connection.open, id)
			if err != nil {
				if connection.open.Err() != nil {
					return endUnsure, 0
				}
				server.report("character.unreadable", "a character could not be read, so it cannot play")
				return nil, playv1alpha1.Refused_REASON_UNSPECIFIED
			}
			entry.State = &state
		}
		err := connection.seat.Enter(id, present == id, func() { connection.visit = server.options.Game.Enter(entry) })
		switch {
		case err == nil:
			connection.reported = time.Now()
			return nil, noRefusal
		case errors.Is(err, session.ErrTaken):
			return endTakenOver, 0
		}
		// It has left since. Once it has, only this connection could bring it back.
	}
}

// sync waits for the end of a tick, when all that has happened was handed over
// to be saved.
func (connection *connection) sync() *ending {
	select {
	case <-connection.server.options.Game.Sync():
		return nil
	case <-connection.server.stopping:
		return endShuttingDown
	case <-connection.open.Done():
		return endUnsure
	}
}

// sendList sends the list and the looks. The request is 0 if none asked for it.
func (connection *connection) sendList(request uint32) *ending {
	server := connection.server
	if end := connection.sync(); end != nil {
		return end
	}
	all, err := server.options.Accounts.Characters(connection.open, connection.seat.Account())
	if err != nil {
		return connection.storageFailed()
	}
	present, _ := connection.seat.Character()
	list := &playv1alpha1.Characters{Request: request}
	connection.list = connection.list[:0]
	for index, one := range all {
		// They are in the order in which they were made, and none ever goes. So
		// each has the same number in every list.
		connection.list = append(connection.list, one.ID)
		at := server.options.World.Beginning()
		if one.At != nil {
			at = world.Position(*one.At)
		}
		if state, found := server.options.Saver.Latest(one.ID); found && state.Self != nil {
			at, one.Chosen = world.Position(state.Self.At), looks.Chosen(state.Self.Fields)
		}
		look := connection.look(0, server.options.World.PlayerLook(one.Look))
		if look.GetPeople() != 0 {
			look.Choices = one.Chosen.Told()
		}
		list.Characters = append(list.Characters, &playv1alpha1.Character{
			Number: uint32(index + 1), Name: one.Name, Look: look, Place: server.options.World.PlaceAt(at).Name, InWorld: one.ID == present})
	}
	for index, look := range server.options.World.PlayerLooks() {
		list.Looks = append(list.Looks, connection.look(index+1, look))
	}
	if connection.seesChoices {
		list.Offers = server.options.World.Offers()
	}
	return connection.send(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Characters{Characters: list}})
}

func (connection *connection) look(number int, look world.PlayerLook) *playv1alpha1.Look {
	drawn := connection.server.options.World.Look(look.Look)
	message := &playv1alpha1.Look{Number: uint32(number), Race: look.Race, Image: drawn.Image, Animation: drawn.Animation}
	if connection.seesChoices && look.People != nil {
		message.People = look.People.Number
	}
	switch {
	case look.IsMale && !look.IsFemale:
		message.Gender = playv1alpha1.Look_GENDER_MALE
	case look.IsFemale && !look.IsMale:
		message.Gender = playv1alpha1.Look_GENDER_FEMALE
	}
	return message
}

// atList says whether the player is at the list and nothing else is going on.
func (connection *connection) atList() bool {
	return connection.seat != nil && connection.visit == nil
}

func (connection *connection) makeCharacter(wish *playv1alpha1.MakeCharacter) *ending {
	server := connection.server
	all := server.options.World.PlayerLooks()
	if number := wish.GetLook(); int64(number) > int64(len(all)) {
		return connection.refuseRequest(wish.GetRequest(), playv1alpha1.Refused_REASON_UNSPECIFIED, 0)
	}
	look := all[wish.GetLook()-1]
	var self *character.Self
	if connection.seesChoices && len(wish.GetChoices()) > 0 {
		chosen, err := look.People.Change(nil, looks.Pairs(wish.GetChoices()))
		if err != nil {
			return connection.refuseRequest(wish.GetRequest(), playv1alpha1.Refused_REASON_LOOK_NOT_OFFERED, 0)
		}
		// It wakes up where every new one does, though something of it is saved.
		self = game.Newborn(server.options.World)
		self.Fields = chosen.Save(nil)
	}
	return connection.withName(wish.GetRequest(), func(ctx context.Context, account session.Account) error {
		_, err := server.options.Accounts.MakeCharacter(ctx, account, wish.GetName(), look.ID, self)
		if err == nil && self != nil {
			server.count("atrinik_looks_total", 1, "what", "chosen")
		}
		return err
	})
}

func (connection *connection) nameCharacter(wish *playv1alpha1.NameCharacter) *ending {
	if int64(wish.GetCharacter()) > int64(len(connection.list)) {
		return connection.refuseRequest(wish.GetRequest(), playv1alpha1.Refused_REASON_UNSPECIFIED, 0)
	}
	return connection.withName(wish.GetRequest(), func(ctx context.Context, account session.Account) error {
		return connection.server.options.Accounts.NameCharacter(ctx, account, connection.list[wish.GetCharacter()-1], wish.GetName())
	})
}

// withName does something that needs a name nobody has yet, and answers.
func (connection *connection) withName(request uint32, act func(context.Context, session.Account) error) *ending {
	server, account := connection.server, connection.seat.Account()
	if server.options.Saver.IsFailing() {
		return connection.refuseRequest(request, playv1alpha1.Refused_REASON_CANNOT_SAVE, 0)
	}
	// Counted before, so that many at the same time cannot pass, and given back
	// if it told nothing about others.
	if wait, ok := server.takenNames.Take(account, time.Now()); !ok {
		server.limited("character-names")
		return connection.refuseRequest(request, playv1alpha1.Refused_REASON_TOO_MANY_ATTEMPTS, wait)
	}
	err := act(connection.open, account)
	if !errors.Is(err, accounts.ErrNameTaken) {
		server.takenNames.Return(account)
	}
	reason := playv1alpha1.Refused_REASON_CANNOT_SAVE
	switch {
	case connection.open.Err() != nil:
		return nil // The reason comes from the reader.
	case err == nil:
		return connection.sendList(request)
	case errors.Is(err, accounts.ErrNameTaken):
		reason = playv1alpha1.Refused_REASON_NAME_TAKEN
	case errors.Is(err, accounts.ErrName):
		reason = playv1alpha1.Refused_REASON_NAME_NOT_ALLOWED
	case errors.Is(err, accounts.ErrTooMany):
		reason = playv1alpha1.Refused_REASON_TOO_MANY_CHARACTERS
	case errors.Is(err, accounts.ErrNotNameless):
		reason = playv1alpha1.Refused_REASON_UNSPECIFIED
	default:
		server.report("character.error", "a character could not be made or named")
	}
	return connection.refuseRequest(request, reason, 0)
}

// enterFromList enters with a character. If another one is in a fight, that one
// has to leave first.
func (connection *connection) enterFromList(wish *playv1alpha1.Enter) *ending {
	if number := wish.GetCharacter(); int64(number) <= int64(len(connection.list)) {
		if present, _ := connection.seat.Character(); present != 0 && present != connection.list[number-1] {
			wait, end := connection.waitToLeave(present)
			if end != nil {
				return end
			}
			if wait > 0 {
				// Nobody waits only to hear that a name is missing.
				all, err := connection.server.options.Accounts.Characters(connection.open, connection.seat.Account())
				if err != nil {
					return connection.storageFailed()
				}
				if slices.ContainsFunc(all, func(one accounts.Character) bool { return one.ID == connection.list[number-1] && one.Name == "" }) {
					return connection.refuseRequest(wish.GetRequest(), playv1alpha1.Refused_REASON_NAME_MISSING, 0)
				}
				connection.entering, connection.departure = wish, time.NewTimer(wait)
				return connection.sendLeaving(wish.GetRequest(), wait)
			}
		}
	}
	return connection.enterNow(wish)
}

func (connection *connection) enterNow(wish *playv1alpha1.Enter) *ending {
	reason := playv1alpha1.Refused_REASON_UNSPECIFIED
	if number := wish.GetCharacter(); int64(number) <= int64(len(connection.list)) {
		var end *ending
		if end, reason = connection.enter(connection.list[number-1]); end != nil || reason == noRefusal {
			return end
		}
	}
	return connection.refuseRequest(wish.GetRequest(), reason, 0)
}

// leave takes the character out of the world.
func (connection *connection) leave(wish *playv1alpha1.Leave) *ending {
	connection.server.options.Game.Leave(connection.visit)
	connection.visit, connection.isThere = nil, false
	connection.stopWaitingToLeave()
	connection.waitingRequests = 0 // Those get no answer.
	connection.seat.LeaveWorld()
	return connection.sendList(wish.GetRequest())
}

func (connection *connection) refuseRequest(request uint32, reason playv1alpha1.Refused_Reason, wait time.Duration) *ending {
	server := connection.server
	server.count("atrinik_requests_refused_total", 1, "reason", refusalLabel(reason))
	return connection.send(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Refused{
		Refused: &playv1alpha1.Refused{Request: request, Reason: reason, RetrySeconds: retrySeconds(wait)}}})
}

func retrySeconds(wait time.Duration) uint32 {
	return min(uint32(math.Ceil(wait.Seconds())), play.MaximumSeconds)
}

func refusalLabel(reason playv1alpha1.Refused_Reason) string {
	switch reason {
	case playv1alpha1.Refused_REASON_TOO_MANY_ATTEMPTS:
		return "too-many-attempts"
	case playv1alpha1.Refused_REASON_CANNOT_SAVE:
		return "cannot-save"
	case playv1alpha1.Refused_REASON_NAME_TAKEN:
		return "name-taken"
	case playv1alpha1.Refused_REASON_NAME_NOT_ALLOWED:
		return "name-not-allowed"
	case playv1alpha1.Refused_REASON_NAME_MISSING:
		return "name-missing"
	case playv1alpha1.Refused_REASON_TOO_MANY_CHARACTERS:
		return "too-many-characters"
	case playv1alpha1.Refused_REASON_STAYED:
		return "stayed"
	}
	for _, refusal := range refusals {
		if refusal.reason == reason && refusal.label != "" {
			return refusal.label
		}
	}
	return "other"
}

// tellSaving says that saving fails, or works again.
func (connection *connection) tellSaving() *ending {
	if connection.seat == nil {
		return nil
	}
	fails := connection.server.options.Saver.IsFailing()
	if fails == connection.toldFailing {
		return nil
	}
	connection.toldFailing = fails
	return connection.send(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Saving{Saving: &playv1alpha1.Saving{Failing: fails}}})
}

// Saver has what is not saved yet, and reads the rest from storage.
type Saver interface {
	Load(context.Context, session.Character) (character.State, error)
	Latest(session.Character) (character.State, bool)
	IsFailing() bool
	Unsaved() time.Duration
}
