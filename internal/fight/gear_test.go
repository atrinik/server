package fight

import (
	"reflect"
	"testing"
)

// Every number of an item must count, also one that is new.
func TestAddCountsEverything(t *testing.T) {
	t.Parallel()
	one := Gear{Weapon: &Weapon{Damage: 7}}
	var fill func(value reflect.Value, number int64) int64
	fill = func(value reflect.Value, number int64) int64 {
		switch value.Kind() {
		case reflect.Int64:
			value.SetInt(number)
			number++
		case reflect.Struct:
			for index := range value.NumField() {
				number = fill(value.Field(index), number)
			}
		case reflect.Array:
			for index := range value.Len() {
				number = fill(value.Index(index), number)
			}
		}
		return number
	}
	fill(reflect.ValueOf(&one).Elem(), 1)
	var gear Gear
	gear.Add(&one)
	if gear != one {
		t.Fatalf("%+v, not %+v", gear, one)
	}
	gear.Add(&Gear{})
	if gear != one {
		t.Fatal("nothing changes something")
	}
	if gear.Add(&one); gear.Strength != 2*one.Strength || gear.Protection[1] != 2*one.Protection[1] {
		t.Fatalf("%+v", gear)
	}
}
