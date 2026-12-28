package game

import (
	"maps"
	"strings"

	saved "github.com/atrinik/server/internal/character"
)

// fieldPierced and the name of a place say that it is pierced. That is for good.
const fieldPierced = "is_pierced."

// isPierced says whether jewellery can be worn at a place that needs a hole.
func (one *character) isPierced(place string) bool {
	if one.state.Self == nil {
		return false
	}
	is, _ := one.state.Self.Fields[fieldPierced+place].(bool)
	return is
}

// pierce makes the hole. Nobody else is told.
func (one *character) pierce(place string) {
	self := saved.Self{At: saved.Place(one.position())}
	if one.state.Self != nil {
		self = *one.state.Self
	}
	self.Fields = with(self.Fields, fieldPierced+place, true)
	one.state.Self = &self
}

// withHoles returns these fields with all holes that the character has now,
// because it has paid for them.
func (one *character) withHoles(fields saved.Fields) saved.Fields {
	if one.state.Self != nil {
		for name, value := range one.state.Self.Fields {
			if strings.HasPrefix(name, fieldPierced) {
				fields = with(fields, name, value)
			}
		}
	}
	return fields
}

// with returns a copy, because what was saved is shared.
func with(fields saved.Fields, name string, value any) saved.Fields {
	after := maps.Clone(fields)
	if after == nil {
		after = make(saved.Fields)
	}
	after[name] = value
	return after
}
