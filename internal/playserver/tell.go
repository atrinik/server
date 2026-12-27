package playserver

import (
	"errors"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

// tell passes on what the player is told.
func (connection *connection) tell() *ending {
	updates, err := connection.visit.Take()
	connection.server.dropped.Add(uint64(connection.visit.TakeDropped()))
	for index := range updates {
		if connection.visit == nil {
			return nil // The player has left after an answer.
		}
		if end := connection.sendUpdate(&updates[index]); end != nil {
			return end
		}
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, game.ErrSlow):
		connection.server.limited("slow-browser")
		return endSlow
	default:
		// The character is not in the world any more, and the player comes back
		// with what was saved of it.
		connection.seat.LeaveWorld()
		return endInternal
	}
}

// sendUpdate writes an update as the messages of the protocol.
func (connection *connection) sendUpdate(update *game.Update) *ending {
	listed := 0
	for _, chunk := range update.Chunks {
		listed += len(chunk.Names)
	}
	if listed > 0 {
		connection.server.count("atrinik_pieces_listed_total", listed)
	}
	connection.known.add(update)
	connection.isThere = connection.isThere || update.Arrived != nil
	for _, message := range messages(update, connection.server.options.World) {
		if end := connection.send(message); end != nil {
			return end
		}
	}
	if end := connection.sendLater(update.Later); end != nil || connection.visit == nil {
		return end
	}
	if update.Answer != nil {
		// Nothing about items comes after it, so the positions can be sooner.
		return connection.sendAnswer(update.Answer)
	}
	return nil
}

// mostMoved is how many positions fit into one message, however large their
// numbers are.
const mostMoved = 30

// messages says an update in the words of the protocol. What the player may
// know has been decided before.
func messages(update *game.Update, places *world.World) []*playv1alpha1.ServerMessage {
	messages := fightMessages(update, places)
	if arrived := update.Arrived; arrived != nil {
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Arrived{Arrived: &playv1alpha1.Arrived{
			Tick: update.Tick, Arrival: arrived.Self.Arrival, Plane: arrived.Self.Position.Plane, ChunkTiles: world.ChunkTiles,
			OwnId: arrived.Own, Self: self(&arrived.Self),
			Walking: &playv1alpha1.Walking{
				Radius: game.BodyRadius, Speed: arrived.Speed, MaxClimb: game.MaximumStep, ThingRadius: uint32(walk.Units(game.ThingRadius)),
			},
		}}})
	}
	if update.Calendar != nil {
		messages = append(messages, calendarMessage(update.Calendar))
	}
	if len(update.Chunks) > 0 || update.Arrived != nil {
		chunks := make([]*playv1alpha1.Chunk, len(update.Chunks))
		for index, chunk := range update.Chunks {
			names := make([][]byte, len(chunk.Names))
			for index := range chunk.Names {
				names[index] = chunk.Names[index][:]
			}
			chunks[index] = &playv1alpha1.Chunk{Level: chunk.Level, X: chunk.X, Y: chunk.Y, Names: names}
		}
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Pieces{Pieces: &playv1alpha1.Pieces{Chunks: chunks}}})
	}
	messages = append(messages, weatherMessages(update)...)
	if place := update.Place; place != nil {
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Place{Place: &playv1alpha1.Place{Name: place.Name, Music: place.Music}}})
	}
	if update.Sight != nil {
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Sight{Sight: sight(update.Tick, update.Sight, places)}})
	}
	messages = append(messages, itemMessages(update, places)...)
	moved, isFirst := others(update.Moved), true
	for ; isFirst && update.Self != nil || len(moved) > 0; isFirst = false {
		count := min(len(moved), mostMoved)
		positions := &playv1alpha1.Positions{Tick: update.Tick, Arrival: update.Arrival, Sights: update.Sights, Moved: moved[:count]}
		if isFirst && update.Self != nil {
			positions.Self = self(update.Self)
		}
		moved = moved[count:]
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Positions{Positions: positions}})
	}
	return messages
}

func others(others []game.Other) []*playv1alpha1.Moved {
	// In a crowd these are most of the work, so they are made all at once.
	moved := make([]*playv1alpha1.Moved, len(others))
	all := make([]struct {
		moved    playv1alpha1.Moved
		position playv1alpha1.Position
	}, len(others))
	for index := range others {
		other, one := &others[index], &all[index]
		one.position.Level, one.position.X, one.position.Y = other.Position.Level, other.Position.X, other.Position.Y
		one.moved.Id, one.moved.Position, one.moved.Facing = other.ID, &one.position, uint32(other.Facing)
		moved[index] = &one.moved
	}
	return moved
}

func position(position world.Position) *playv1alpha1.Position {
	return &playv1alpha1.Position{Level: position.Level, X: position.X, Y: position.Y}
}

func point(point game.Point) *playv1alpha1.Position {
	return &playv1alpha1.Position{Level: point.Level, X: point.X, Y: point.Y}
}

func self(self *game.Self) *playv1alpha1.Self {
	return &playv1alpha1.Self{LastStep: self.LastStep, Position: position(self.Position)}
}

func sight(tick uint32, sight *game.Sight, places *world.World) *playv1alpha1.Sight {
	message := &playv1alpha1.Sight{Tick: tick, Gone: sight.Gone}
	if own := sight.Own; own != nil && own.New {
		message.Things = []*playv1alpha1.Thing{{
			Id: own.ID, Kind: playv1alpha1.Thing_KIND_PLAYER, Position: position(own.Position), Facing: uint32(own.Facing),
			Name: own.Name, Image: places.Look(own.Look).Image, Animation: places.Look(own.Look).Animation,
			Figure: figure(own.Figure), Conditions: conditions(own.Conditions), Sitting: sitting(own.Sitting)}}
	} else if own != nil {
		message.Moved = []*playv1alpha1.Moved{{Id: own.ID, Position: position(own.Position), Facing: uint32(own.Facing)}}
	}
	for _, other := range sight.Others {
		// Players pass through each other, so no body is named.
		look := places.Look(other.Look)
		thing := &playv1alpha1.Thing{
			Id: other.ID, Kind: playv1alpha1.Thing_KIND_CREATURE, Position: point(other.Position), Facing: uint32(other.Facing),
			Name: look.Name, Image: look.Image, Animation: look.Animation,
			HealthPercent: uint32(other.Health), Danger: playv1alpha1.Thing_Danger(other.Danger), CanBeAttacked: other.CanBeAttacked, CanTalk: other.CanTalk,
			Figure: figure(other.Figure), Conditions: conditions(other.Conditions), Sitting: sitting(other.Sitting)}
		if other.IsPlayer {
			thing.Kind, thing.Name = playv1alpha1.Thing_KIND_PLAYER, other.Name
		}
		message.Things = append(message.Things, thing)
	}
	for _, one := range sight.Things {
		look := world.Look{Name: one.Name, Image: one.Image, Animation: one.Animation}
		if one.Kind != game.LooseItem {
			look = places.Look(one.Look)
		}
		message.Things = append(message.Things, &playv1alpha1.Thing{Id: one.ID, Kind: pileKinds[one.Kind], Position: point(one.Position), Facing: uint32(one.Facing),
			Name: look.Name, Image: look.Image, Animation: look.Animation, Opens: one.Opens, Count: one.Count, Others: one.Others})
	}
	for _, one := range sight.Health {
		message.Health = append(message.Health, &playv1alpha1.Health{Id: one.ID, Percent: uint32(one.Percent)})
	}
	if len(sight.Figures) > 0 {
		all := make([]playv1alpha1.NewFigure, len(sight.Figures))
		message.Figures = make([]*playv1alpha1.NewFigure, len(all))
		for index, one := range sight.Figures {
			all[index].Id, all[index].Figure = one.ID, figure(one.Figure)
			message.Figures[index] = &all[index]
		}
	}
	for _, one := range sight.Conditions {
		message.Conditions = append(message.Conditions, &playv1alpha1.NewConditions{Id: one.ID, Conditions: conditions(one.Conditions)})
	}
	for _, one := range sight.Sitting {
		message.Sitting = append(message.Sitting, &playv1alpha1.NewSitting{Id: one.ID, Sitting: sitting(one.Sitting)})
	}
	if speed := sight.Speed; speed != nil {
		message.Speed = &playv1alpha1.SpeedChange{FromStep: speed.From, Speed: speed.Speed}
	}
	message.Moved = append(message.Moved, others(sight.Moved)...)
	for _, state := range sight.Tiles {
		tile := &playv1alpha1.Tile{Level: state.Tile.Level, X: state.Tile.X, Y: state.Tile.Y, Blocked: state.Blocked, TakesAlong: state.TakesAlong}
		switch {
		case state.Open:
			tile.Door = playv1alpha1.Tile_DOOR_OPEN
		case state.Door:
			tile.Door = playv1alpha1.Tile_DOOR_CLOSED
		}
		message.Tiles = append(message.Tiles, tile)
	}
	return message
}

// figure returns nil for whoever has none, or for a page that does not know
// about them. One without parts is something else. Nobody may change the
// message, because many connections send the same one at once.
func figure(figure *items.Figure) *playv1alpha1.Figure {
	if figure == nil {
		return nil
	}
	return figure.Message(writeFigure).(*playv1alpha1.Figure)
}

func writeFigure(figure *items.Figure) any {
	message := &playv1alpha1.Figure{People: figure.People, Choices: figure.Choices, Parts: make([]*playv1alpha1.FigurePart, len(figure.Parts))}
	for index := range figure.Parts {
		part := &figure.Parts[index]
		told := &playv1alpha1.FigurePart{Slot: playv1alpha1.Slot(part.Slot), Name: part.Name, Magic: playv1alpha1.FigurePart_Magic(part.Glow)}
		for _, colour := range part.Colours[:part.Count] {
			told.Colours = append(told.Colours, uint32(colour))
		}
		message.Parts[index] = told
	}
	return message
}

func conditions(all game.Conditions) []playv1alpha1.Condition {
	var told []playv1alpha1.Condition
	for number := playv1alpha1.Condition(1); all>>number != 0; number++ {
		if all>>number&1 != 0 {
			told = append(told, number)
		}
	}
	return told
}

func directions(steps *playv1alpha1.Steps) []game.Direction {
	found := make([]game.Direction, len(steps.GetSteps()))
	for index, step := range steps.GetSteps() {
		found[index] = game.Direction{X: int8(step.GetX()), Y: int8(step.GetY())} // Within ±127, as was checked.
	}
	return found
}
