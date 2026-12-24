package playserver

import (
	"errors"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

// tell passes on what the player is told.
func (connection *connection) tell() *ending {
	updates, err := connection.visit.Take()
	for index := range updates {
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
		return endInternal
	}
}

// sendUpdate writes an update as the messages of the protocol. What the
// player may know has been decided before.
func (connection *connection) sendUpdate(update *game.Update) *ending {
	var messages []*playv1alpha1.ServerMessage
	if arrived := update.Arrived; arrived != nil {
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Arrived{Arrived: &playv1alpha1.Arrived{
			Tick: update.Tick, Arrival: arrived.Self.Arrival, Plane: arrived.Self.Position.Plane, ChunkTiles: world.ChunkTiles,
			OwnId: arrived.Own, Self: self(&arrived.Self),
			Walking: &playv1alpha1.Walking{
				Radius: game.BodyRadius, Speed: game.StepTiles, MaxClimb: game.MaximumStep, ThingRadius: uint32(walk.Units(game.ThingRadius)),
			},
		}}})
	}
	if len(update.Chunks) > 0 || update.Arrived != nil {
		chunks, listed := make([]*playv1alpha1.Chunk, len(update.Chunks)), 0
		for index, chunk := range update.Chunks {
			names := make([][]byte, len(chunk.Names))
			for index := range chunk.Names {
				names[index] = chunk.Names[index][:]
			}
			listed += len(names)
			chunks[index] = &playv1alpha1.Chunk{Level: chunk.Level, X: chunk.X, Y: chunk.Y, Names: names}
		}
		connection.server.count("atrinik_pieces_listed_total", listed)
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Pieces{Pieces: &playv1alpha1.Pieces{Chunks: chunks}}})
	}
	if place := update.Place; place != nil {
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Place{Place: &playv1alpha1.Place{Name: place.Name, Music: place.Music}}})
	}
	if update.Sight != nil {
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Sight{Sight: sight(update.Tick, update.Sight)}})
	}
	if update.Self != nil {
		messages = append(messages, &playv1alpha1.ServerMessage{Message: &playv1alpha1.ServerMessage_Positions{Positions: &playv1alpha1.Positions{
			Tick: update.Tick, Arrival: update.Self.Arrival, Sights: update.Self.Sights, Self: self(update.Self),
		}}})
	}
	for _, message := range messages {
		if end := connection.send(message); end != nil {
			return end
		}
	}
	return nil
}

func position(position world.Position) *playv1alpha1.Position {
	return &playv1alpha1.Position{Level: position.Level, X: position.X, Y: position.Y}
}

func self(self *game.Self) *playv1alpha1.Self {
	return &playv1alpha1.Self{LastStep: self.LastStep, Position: position(self.Position)}
}

func sight(tick uint32, sight *game.Sight) *playv1alpha1.Sight {
	message := &playv1alpha1.Sight{Tick: tick}
	if own := sight.Own; own != nil && own.New {
		message.Things = []*playv1alpha1.Thing{{
			Id: own.ID, Kind: playv1alpha1.Thing_KIND_PLAYER, Position: position(own.Position), Facing: uint32(own.Facing)}}
	} else if own != nil {
		message.Moved = []*playv1alpha1.Moved{{Id: own.ID, Position: position(own.Position), Facing: uint32(own.Facing)}}
	}
	for _, state := range sight.Tiles {
		tile := &playv1alpha1.Tile{Level: state.Tile.Level, X: state.Tile.X, Y: state.Tile.Y, Blocked: state.Blocked}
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

func directions(steps *playv1alpha1.Steps) []game.Direction {
	found := make([]game.Direction, len(steps.GetSteps()))
	for index, step := range steps.GetSteps() {
		found[index] = game.Direction{X: int8(step.GetX()), Y: int8(step.GetY())} // Within ±127, as was checked.
	}
	return found
}
