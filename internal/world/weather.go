package world

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/weather"
	"github.com/seraphinastudios/tilewright-world/go/twpack"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

// The fields of zones and grounds that say what the weather does there. Browsers
// get them too.
const (
	areaField   = "weather_area"
	groundField = "weather_ground"
)

// climate is what the world says about seasons and weather. The zero value is a
// world without.
type climate struct {
	// usual is the calendar of planes that have no other one.
	usual     *weather.Calendar
	calendars map[string]*weather.Calendar // by plane
	areas     []weather.Area
	index     map[string]int // of the areas, by ID
	// shown are the areas in each piece that has any.
	shown map[Name][]int
	// open are the tiles of each area under the open sky, by chunk.
	open [][]openChunk
}

// openChunk has a bit for each tile that has nothing above it and is in no hidden
// room, by row and column.
type openChunk struct {
	plane     string
	level     int32
	x, y      int32 // of the chunk
	rows      [ChunkTiles]uint32
	openTiles int
}

// Outside is the weather that a tile has. The zero value is a tile without any.
type Outside struct {
	// Area is an index in WeatherAreas, counted from 1.
	Area  uint8
	Floor weather.Floor
}

const mostWeatherAreas = 255

// Outside returns the weather of a tile. Those under a roof have none, unless the climate
// says so. A tile in a hidden room has what whoever has found the room sees there.
func (level *Level) Outside(x, y int64) Outside {
	if area, index := level.area(x, y); area != nil && area.outside != nil {
		return area.outside[index]
	}
	return Outside{}
}

// Fires calls visit for each fire that warms, from tile (fromX, fromY) up to and with tile
// (toX, toY).
func (level *Level) Fires(fromX, fromY, toX, toY int64, visit func(x, y int64)) {
	for cy := fromY >> chunkBits; cy <= toY>>chunkBits; cy++ {
		for cx := fromX >> chunkBits; cx <= toX>>chunkBits; cx++ {
			area, _ := level.area(cx<<chunkBits, cy<<chunkBits)
			if area == nil {
				continue
			}
			for _, tile := range area.fires {
				if x, y := cx<<chunkBits+int64(tile)%ChunkTiles, cy<<chunkBits+int64(tile)/ChunkTiles; x >= fromX && x <= toX && y >= fromY && y <= toY {
					visit(x, y)
				}
			}
		}
	}
}

// Calendar is that of a plane, or nil in a world without one. Such a world has no
// weather and no hours either.
func (world *World) Calendar(plane string) *weather.Calendar {
	if calendar := world.climate.calendars[plane]; calendar != nil {
		return calendar
	}
	return world.climate.usual
}

// WeatherAreas are all parts of the world with a weather of their own. Without a
// calendar there are none.
func (world *World) WeatherAreas() []weather.Area {
	if world.climate.usual == nil {
		return nil
	}
	return world.climate.areas
}

// AreasIn are the areas that a browser finds in a piece, by their index in
// WeatherAreas.
func (world *World) AreasIn(name Name) []int { return world.climate.shown[name] }

// OpenTile returns any tile of an area under the open sky, if it has one. It is
// never in a hidden room.
func (world *World) OpenTile(area int, random *rand.Rand) (plane string, level, x, y int32, found bool) {
	all := 0
	for _, chunk := range world.climate.open[area] {
		all += chunk.openTiles
	}
	if all == 0 {
		return "", 0, 0, 0, false
	}
	left := random.IntN(all)
	for _, chunk := range world.climate.open[area] {
		if left >= chunk.openTiles {
			left -= chunk.openTiles
			continue
		}
		for row, columns := range chunk.rows {
			if count := bits.OnesCount32(columns); left >= count {
				left -= count
				continue
			}
			for ; left > 0; left-- {
				columns &= columns - 1
			}
			return chunk.plane, chunk.level, chunk.x*ChunkTiles + int32(bits.TrailingZeros32(columns)), chunk.y*ChunkTiles + int32(row), true
		}
	}
	return "", 0, 0, 0, false
}

// addWeatherRules lets browsers know the area of each zone and what snow and rain do on
// each ground, in a world that has areas. Older ones have none, and would be refused
// for a rule about a field that nothing has.
func addWeatherRules(ctx context.Context, pack *twpack.Pack, rules *twpiece.Rules) error {
	hasAreas := false
	for _, err := range pack.DefinitionsOfType(ctx, "weather_area") {
		if err != nil {
			return err
		}
		hasAreas = true
	}
	if !hasAreas {
		return nil
	}
	rules.Zones.Fields = append(rules.Zones.Fields, areaField)
	for index := range rules.Show {
		if rules.Show[index].Tag == "ground" {
			rules.Show[index].Fields = append(rules.Show[index].Fields, groundField)
		}
	}
	return nil
}

// readWeather reads calendars, climates and areas.
func (surveyor *surveyor) readWeather() error {
	into := &surveyor.world.climate
	into.calendars, into.index, into.shown = make(map[string]*weather.Calendar), make(map[string]int), make(map[Name][]int)
	if err := surveyor.each("calendar", func(id string, document []byte) error {
		calendar, planes, isUsual, err := readCalendar(document)
		if err != nil {
			return err
		}
		if isUsual {
			if into.usual != nil {
				return errors.New("the world has two calendars of its own")
			}
			into.usual = calendar
		}
		for _, plane := range planes {
			if into.calendars[plane] != nil {
				return fmt.Errorf("plane %q has two calendars", plane)
			}
			into.calendars[plane] = calendar
		}
		return nil
	}); err != nil {
		return err
	}
	for plane, calendar := range into.calendars {
		if into.usual == nil || !calendar.Began.Equal(into.usual.Began) {
			return fmt.Errorf("the calendar of plane %q does not begin with that of the world", plane)
		}
	}
	climates := make(map[string]*weather.Climate)
	if err := surveyor.each("climate", func(id string, document []byte) (err error) {
		climates[id], err = readClimate(document)
		return err
	}); err != nil {
		return err
	}
	type kind struct {
		Climate, Follows string
		IsGentle         bool `json:"is_gentle"`
	}
	kinds := make(map[string]kind)
	if err := surveyor.each("weather_area", func(id string, document []byte) error {
		var read kind
		if err := json.Unmarshal(document, &read); err != nil {
			return err
		}
		if climates[read.Climate] == nil {
			return errors.New("the climate is missing")
		}
		if len(id) > play.MaximumTextBytes {
			return errors.New("the name is longer than browsers can be told")
		}
		kinds[id] = read
		into.index[id] = len(into.areas)
		area := weather.Area{ID: id, Source: id, Climate: climates[read.Climate]}
		if !read.IsGentle {
			area.Effects = area.Climate.Effects
		}
		// A town follows the area around it, so what somebody calls out there stays there.
		area.CanBeCalled = read.Follows == "" && !read.IsGentle && !area.Climate.IsInsideToo && !area.Climate.CannotBeCalled
		into.areas = append(into.areas, area)
		return nil
	}); err != nil {
		return err
	}
	for index := range into.areas {
		area := &into.areas[index]
		for steps := 0; kinds[area.Source].Follows != ""; steps++ {
			next := kinds[area.Source].Follows
			if _, isThere := kinds[next]; !isThere || steps > len(kinds) || climates[kinds[next].Climate] != area.Climate {
				return fmt.Errorf("weather area %q follows one that is not there, has another climate or follows itself", area.ID)
			}
			area.Source = next
		}
	}
	if len(into.areas) > mostWeatherAreas {
		return errors.New("the world has too many weather areas")
	}
	into.open = make([][]openChunk, len(into.areas))
	return nil
}

// each calls read for all definitions of a type.
func (surveyor *surveyor) each(kind string, read func(id string, fields []byte) error) error {
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, kind) {
		if err != nil {
			return err
		}
		var document struct {
			Fields json.RawMessage `json:"fields"`
		}
		if err := json.Unmarshal([]byte(row.Document), &document); err != nil {
			return err
		}
		if err := read(row.ID, document.Fields); err != nil {
			return fmt.Errorf("%s %q: %w", kind, row.ID, err)
		}
	}
	return nil
}

func readCalendar(document []byte) (made *weather.Calendar, planes []string, isUsual bool, err error) {
	var read struct {
		DayMinutes int64             `json:"day_minutes"`
		Began      time.Time         `json:"year_1_began"`
		Seasons    map[string]string `json:"seasons"`
		Months     []struct {
			Name, Season string
			Temperature  int64
		} `json:"months"`
		FixedHour  *int     `json:"fixed_hour"`
		FixedMonth *int     `json:"fixed_month"`
		Planes     []string `json:"planes"`
		IsUsual    bool     `json:"is_of_the_world"`
	}
	if err := json.Unmarshal(document, &read); err != nil {
		return nil, nil, false, err
	}
	made = &weather.Calendar{Began: read.Began, DayTicks: read.DayMinutes * 60 * weather.TicksPerSecond, FixedHour: read.FixedHour, FixedMonth: read.FixedMonth}
	isWithin := func(number *int, least, most int) bool { return number == nil || *number >= least && *number <= most }
	if made.DayTicks < play.MinimumDayTicks || read.DayMinutes > play.MaximumDayTicks/60/weather.TicksPerSecond || len(read.Months) < 1 || len(read.Months) > play.MaximumMonths ||
		!isWithin(read.FixedHour, 0, play.HoursPerDay-1) || !isWithin(read.FixedMonth, 1, len(read.Months)) || read.Began.IsZero() {
		return nil, nil, false, errors.New("a day, the months, the beginning, or a fixed hour or month is out of bounds")
	}
	for _, month := range read.Months {
		season := slices.Index(weather.Seasons[:], month.Season)
		if season < 0 || !isDegrees(month.Temperature) || max(len(month.Name), len(read.Seasons[month.Season])) > play.MaximumTextBytes {
			return nil, nil, false, errors.New("a month has a wrong season or temperature, or too long a name")
		}
		made.Months = append(made.Months, weather.Month{Name: month.Name, Season: season, SeasonName: read.Seasons[month.Season], Temperature: month.Temperature})
	}
	return made, read.Planes, read.IsUsual, nil
}

func isDegrees(number int64) bool {
	return number >= -play.MaximumDegrees && number <= play.MaximumDegrees
}

func readClimate(document []byte) (*weather.Climate, error) {
	var read struct {
		Warmer       int64                           `json:"warmer"`
		SpellPercent map[string]int64                `json:"spell_percent"`
		FogPercent   map[string]int64                `json:"fog_percent"`
		Always       struct{ Rain, Snow, Fog uint8 } `json:"always"`
		IsInsideToo  bool                            `json:"is_inside_too"`
		Refuses      bool                            `json:"cannot_be_called"`
		Effects      struct {
			SnowSlows   bool `json:"snow_slows"`
			LimitsSight bool `json:"limits_sight"`
			Chills      bool `json:"chills"`
			ChangesHarm bool `json:"changes_harm"`
		} `json:"effects"`
	}
	if err := json.Unmarshal(document, &read); err != nil {
		return nil, err
	}
	made := &weather.Climate{Warmer: read.Warmer, IsInsideToo: read.IsInsideToo, CannotBeCalled: read.Refuses, Effects: weather.Effects(read.Effects),
		Always: [weather.Wind]uint8{weather.Rain: read.Always.Rain, weather.Snow: read.Always.Snow, weather.Fog: read.Always.Fog}}
	if !isDegrees(read.Warmer) || slices.Max(made.Always[:]) > play.MaximumStrength {
		return nil, errors.New("a temperature or strength is out of bounds")
	}
	for _, percents := range []map[string]int64{read.SpellPercent, read.FogPercent} {
		for season, percent := range percents {
			if !slices.Contains(weather.Seasons[:], season) || percent < 0 || percent > 100 {
				return nil, errors.New("a percentage is out of bounds or of an unknown season: " + strconv.Quote(season))
			}
		}
	}
	for season, name := range weather.Seasons {
		made.SpellPercent[season], made.FogPercent[season] = read.SpellPercent[name], read.FogPercent[name]
	}
	return made, nil
}

// findSky finds the areas in each piece, and which tiles have nothing above them. It
// goes by the pieces that everybody may have, so that server and browser agree: what is above
// a tile only in a hidden room does not count for anybody.
func (surveyor *surveyor) findSky() error {
	world := surveyor.world
	if len(world.climate.areas) == 0 {
		return nil
	}
	places := make([]twpiece.Position, 0, len(world.chunks))
	for at := range world.chunks {
		places = append(places, at)
	}
	// From the top down, so that what covers a tile comes first.
	slices.SortFunc(places, func(a, b twpiece.Position) int { return comparePlaces(b, a) })
	type column struct {
		plane string
		x, y  int64
	}
	covered := make(map[column]*[ChunkTiles * ChunkTiles]bool)
	// roofs are what else is above for those who have found a room.
	type roomColumn struct {
		plane string
		x, y  int64
		room  int
	}
	roofs := make(map[roomColumn]*[ChunkTiles * ChunkTiles]bool)
	for _, at := range places {
		above := covered[column{at.Plane, at.CX, at.CY}]
		if above == nil {
			above = new([ChunkTiles * ChunkTiles]bool)
			covered[column{at.Plane, at.CX, at.CY}] = above
		}
		here := *above
		type roomPiece struct {
			*twpiece.Piece
			zones []int
			room  int
		}
		var rooms []roomPiece
		for _, placed := range world.chunks[at] {
			piece, err := twpiece.Decode(world.pieces[placed.name].Plain)
			if err != nil {
				return err
			}
			zones, err := world.areasOf(piece, placed.name)
			if err != nil {
				return err
			}
			if err := world.useCalendar(at.Plane, zones); err != nil {
				return err
			}
			if placed.room != ordinary {
				rooms = append(rooms, roomPiece{piece, zones, placed.room})
				continue
			}
			for _, thing := range piece.Things {
				if piece.Looks[thing.Look].Roof {
					above[thing.Tile], here[thing.Tile] = true, true
				}
			}
			for tile, zone := range piece.ZoneGrid {
				if !hasGround(piece, uint16(tile)) {
					continue
				}
				above[tile] = true
				if zone == 0 || zones[zone-1] < 0 {
					continue
				}
				if _, isHidden := world.cut.RoomAt(tileOf(at, tile)); isHidden {
					continue
				}
				isOpen := !here[tile] && surveyor.isOpen(piece.Zones[zone-1])
				if isOpen {
					world.climate.add(zones[zone-1], at, tile)
				}
				if isOpen || world.climate.areas[zones[zone-1]].Climate.IsInsideToo {
					world.expose(at, tile, zones[zone-1], piece)
				}
			}
		}
		for _, piece := range rooms {
			above := roofs[roomColumn{at.Plane, at.CX, at.CY, piece.room}]
			if above == nil {
				above = new([ChunkTiles * ChunkTiles]bool)
				roofs[roomColumn{at.Plane, at.CX, at.CY, piece.room}] = above
			}
			for _, thing := range piece.Things {
				above[thing.Tile] = above[thing.Tile] || piece.Looks[thing.Look].Roof
			}
			for tile, zone := range piece.ZoneGrid {
				if room, isHidden := world.cut.RoomAt(tileOf(at, tile)); !isHidden || room != piece.room || !hasGround(piece.Piece, uint16(tile)) {
					continue
				}
				if zone != 0 && piece.zones[zone-1] >= 0 && (!here[tile] && !above[tile] && surveyor.isOpen(piece.Zones[zone-1]) ||
					world.climate.areas[piece.zones[zone-1]].Climate.IsInsideToo) {
					world.expose(at, tile, piece.zones[zone-1], piece.Piece)
				}
				above[tile] = true
			}
		}
	}
	return nil
}

func tileOf(at twpiece.Position, tile int) twpiece.Tile {
	return twpiece.Tile{Plane: at.Plane, Layer: at.Layer, X: at.CX*ChunkTiles + int64(tile)%ChunkTiles, Y: at.CY*ChunkTiles + int64(tile)/ChunkTiles}
}

var floors = map[string]weather.Floor{"soil": weather.Soil, "hard": weather.Hard, "snow": weather.Snowy}

// expose notes the weather of a tile. What lies on top of its ground counts, if it
// says what snow does there.
func (world *World) expose(at twpiece.Position, tile, weatherArea int, piece *twpiece.Piece) {
	chunk := world.planes[at.Plane][at.Layer].areas[[2]int32{int32(at.CX), int32(at.CY)}]
	if chunk == nil {
		return
	}
	if chunk.outside == nil {
		chunk.outside = new([ChunkTiles * ChunkTiles]Outside)
	}
	outside := Outside{Area: uint8(weatherArea + 1)}
	look := func(look *twpiece.Look) {
		if kind, _ := look.Fields[groundField].(string); kind != "" {
			outside.Floor = floors[kind]
		}
	}
	for _, grid := range piece.Ground {
		if grid[tile] != 0 {
			look(&piece.Looks[grid[tile]-1])
		}
	}
	first, _ := slices.BinarySearchFunc(piece.Things, uint16(tile), func(thing twpiece.Thing, tile uint16) int { return cmp.Compare(thing.Tile, tile) })
	for _, thing := range piece.Things[first:] {
		if thing.Tile != uint16(tile) {
			break
		}
		look(&piece.Looks[thing.Look])
	}
	chunk.outside[tile] = outside
}

func comparePlaces(a, b twpiece.Position) int {
	return cmp.Or(cmp.Compare(a.Layer, b.Layer), strings.Compare(a.Plane, b.Plane), cmp.Compare(a.CY, b.CY), cmp.Compare(a.CX, b.CX))
}

// isOpen says whether a zone has the sky above it.
func (surveyor *surveyor) isOpen(zone map[string]twpiece.Value) bool {
	own := fields{}
	for name, value := range zone {
		own[name] = value
	}
	return slices.ContainsFunc(surveyor.rules.Zones.OpenSky, func(condition twpiece.Condition) bool { return own.match(condition, nil) })
}

// areasOf returns the area of each zone in a piece, or -1, and remembers them.
func (world *World) areasOf(piece *twpiece.Piece, name Name) ([]int, error) {
	areas := make([]int, len(piece.Zones))
	var shown []int
	for index, zone := range piece.Zones {
		areas[index] = -1
		id, _ := zone[areaField].(string)
		if id == "" {
			continue
		}
		area, isThere := world.climate.index[id]
		if !isThere {
			return nil, errors.New("a zone is in a weather area that is not there: " + strconv.Quote(id))
		}
		if areas[index] = area; !slices.Contains(shown, area) {
			shown = append(shown, area)
		}
	}
	if len(shown) > 0 {
		slices.Sort(shown)
		world.climate.shown[name] = shown
	}
	return areas, nil
}

// useCalendar gives areas the calendar of the plane where they are.
func (world *World) useCalendar(plane string, areas []int) error {
	calendar := world.Calendar(plane)
	for _, index := range areas {
		if index < 0 {
			continue
		}
		area := &world.climate.areas[index]
		if area.Calendar != nil && area.Calendar != calendar {
			return fmt.Errorf("weather area %q is on planes with different calendars", area.ID)
		}
		area.Calendar = calendar
	}
	return nil
}

// checkAreas gives areas that are nowhere the calendar of the world, and refuses those
// that follow one with another calendar.
func (world *World) checkAreas() error {
	areas := world.climate.areas
	for index := range areas {
		if areas[index].Calendar == nil {
			areas[index].Calendar = world.climate.usual
		}
	}
	for _, area := range areas {
		if areas[world.climate.index[area.Source]].Calendar != area.Calendar {
			return fmt.Errorf("weather area %q follows one with another calendar", area.ID)
		}
	}
	return nil
}

func (climate *climate) add(area int, at twpiece.Position, tile int) {
	chunks := climate.open[area]
	if last := len(chunks) - 1; last < 0 || chunks[last].plane != at.Plane || chunks[last].level != at.Layer || int64(chunks[last].x) != at.CX || int64(chunks[last].y) != at.CY {
		chunks = append(chunks, openChunk{plane: at.Plane, level: at.Layer, x: int32(at.CX), y: int32(at.CY)})
		climate.open[area] = chunks
	}
	chunk := &chunks[len(chunks)-1]
	chunk.rows[tile/ChunkTiles] |= 1 << (tile % ChunkTiles)
	chunk.openTiles++
}
