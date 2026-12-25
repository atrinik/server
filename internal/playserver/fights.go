package playserver

import (
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/world"
)

// fightRequest translates a request in a fight. It returns nil if the message is
// something else.
func fightRequest(message *playv1alpha1.ClientMessage) *game.Request {
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ClientMessage_Target:
		return &game.Request{Number: kind.Target.GetRequest(), Act: game.Aim, Thing: kind.Target.GetThing(), Attack: kind.Target.GetAttack()}
	case *playv1alpha1.ClientMessage_Shoot:
		return &game.Request{Number: kind.Shoot.GetRequest(), Act: game.Shoot}
	case *playv1alpha1.ClientMessage_Cast:
		return &game.Request{Number: kind.Cast.GetRequest(), Act: game.Cast}
	case *playv1alpha1.ClientMessage_SetQuickSlot:
		return &game.Request{Number: kind.SetQuickSlot.GetRequest(), Act: game.SetQuickSlot}
	}
	return nil
}

// fightMessages say what has happened. They come before all else in an update,
// with the numbers that the player knows so far.
func fightMessages(update *game.Update, places *world.World) []*playv1alpha1.ServerMessage {
	var messages []*playv1alpha1.ServerMessage
	if fight := update.Fight; fight != nil {
		message := &playv1alpha1.Fight{Tick: update.Tick}
		for _, hit := range fight.Hits {
			message.Hits = append(message.Hits, &playv1alpha1.Hit{By: hit.By, On: hit.On, Result: playv1alpha1.Hit_Result(hit.Result), Amount: hit.Amount, Damage: hit.Damage})
		}
		for _, one := range fight.Strikers {
			message.Acts = append(message.Acts, &playv1alpha1.Act{Thing: one, Kind: playv1alpha1.Act_KIND_STRIKE})
		}
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Fight{Fight: message}})
	}
	if died := update.Died; died != nil && !died.IsLate {
		messages = append(messages, diedMessage(died, places))
	}
	return messages
}

func diedMessage(died *game.Died, places *world.World) *playv1alpha1.ServerMessage {
	by := died.By
	if by == "" {
		by = places.Look(died.Look).Name
	}
	return &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Died{Died: &playv1alpha1.Died{By: by}}}
}

func progress(progress *game.Progress) *playv1alpha1.Progress {
	return &playv1alpha1.Progress{Level: size32(progress.Level), Experience: uint64(progress.Experience), LevelFrom: uint64(progress.From), NextLevel: uint64(progress.Next)}
}

// ownMessages say what is new about the player's character.
func ownMessages(update *game.Update, places *world.World) []*playv1alpha1.ServerMessage {
	var messages []*playv1alpha1.ServerMessage
	if own := update.Own; own != nil {
		message := &playv1alpha1.Own{IsStart: own.IsStart, BusyTicks: uint32(own.Busy), EffectsGone: own.Gone, Facts: facts(own.Facts)}
		if vitals := own.Vitals; vitals != nil {
			message.Vitals = &playv1alpha1.Vitals{Health: vitals.Health, MaxHealth: vitals.MaxHealth, Mana: vitals.Mana, MaxMana: vitals.MaxMana}
		}
		if own.Progress != nil {
			message.Progress = progress(own.Progress)
		}
		for index := range own.Skills {
			skill := &own.Skills[index]
			message.Skills = append(message.Skills, &playv1alpha1.Skill{Id: skill.ID, Name: skill.Name, Image: skill.Image, Progress: progress(&skill.Progress)})
		}
		for _, effect := range own.Effects {
			message.Effects = append(message.Effects, &playv1alpha1.Effect{Id: effect.ID, Kind: playv1alpha1.Effect_Kind(effect.Kind), Name: effect.Name,
				Description: effect.Description, Image: effect.Image, Seconds: effect.Seconds, IsHarmful: true})
		}
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Own{Own: message}})
	}
	if died := update.Died; died != nil && died.IsLate {
		messages = append(messages, diedMessage(died, places))
	}
	if target := update.Targeted; target != nil {
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Targeted{Targeted: &playv1alpha1.Targeted{Thing: target.ID, Attacks: target.Attacks}}})
	}
	return messages
}

func facts(facts []items.Fact) []*playv1alpha1.Fact {
	var messages []*playv1alpha1.Fact
	for _, fact := range facts {
		if fact.Text != "" {
			messages = append(messages, &playv1alpha1.Fact{Name: fact.Name, Value: &playv1alpha1.Fact_Text{Text: fact.Text}})
		} else {
			messages = append(messages, &playv1alpha1.Fact{Name: fact.Name, Value: &playv1alpha1.Fact_Number{Number: fact.Number}})
		}
	}
	return messages
}

// waitToLeave asks how long a character has to stay because of a fight.
func (connection *connection) waitToLeave(id session.Character) (time.Duration, *ending) {
	select {
	case wait := <-connection.server.options.Game.WaitToLeave(id):
		return wait, nil
	case <-connection.server.stopping:
		return 0, endShuttingDown
	case <-connection.open.Done():
		return 0, endUnsure
	}
}

func (connection *connection) sendLeaving(request uint32, wait time.Duration) *ending {
	return connection.send(&playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Leaving{Leaving: &playv1alpha1.Leaving{Request: request, Seconds: retrySeconds(wait)}}})
}

// leaveOrWait leaves the world, or later if the character was just in a fight.
func (connection *connection) leaveOrWait() *ending {
	id, _ := connection.seat.Character()
	wait, end := connection.waitToLeave(id)
	if end != nil {
		return end
	}
	if wait == 0 {
		return connection.leave(connection.leaving)
	}
	connection.departure = time.NewTimer(wait)
	return connection.sendLeaving(connection.leaving.GetRequest(), wait)
}

// depart does what had to wait.
func (connection *connection) depart() *ending {
	leaving, entering := connection.leaving, connection.entering
	connection.stopWaitingToLeave()
	if entering != nil {
		return connection.enterNow(entering)
	}
	return connection.leave(leaving)
}

func (connection *connection) stopWaitingToLeave() {
	if connection.departure != nil {
		connection.departure.Stop()
	}
	connection.departure, connection.leaving, connection.entering = nil, nil, nil
}
