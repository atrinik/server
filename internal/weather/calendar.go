// Package weather works out the time of the game, the weather and the snow and
// water on the ground. Nothing of it is saved: it follows from the time, a secret
// and the content. The rules are those of spec/play.md in atrinik/protocol, and
// decisions/0010-weather.md says why.
package weather

import "time"

const (
	// TicksPerSecond is that of the game.
	TicksPerSecond = 20
	ticksPerMinute = 60 * TicksPerSecond

	daysPerMonth  = 28
	hoursPerDay   = 24
	minutesPerDay = hoursPerDay * 60
	middle        = daysPerMonth / 2
)

// A Moment counts ticks since the calendars began. Ticks of the game begin with the
// server, and moments go on.
type Moment int64

// Seasons are the names of the seasons in the content, by their numbers.
var Seasons = [...]string{"winter", "spring", "summer", "autumn"}

// Month is a month of a calendar.
type Month struct {
	Name string
	// Season is an index into Seasons, and SeasonName what players read.
	Season     int
	SeasonName string
	// Temperature is that in the middle of the month, between noon and midnight.
	Temperature int64
}

// Calendar is the time on some planes. All calendars began at the same moment.
type Calendar struct {
	Began    time.Time
	DayTicks int64
	Months   []Month
	// FixedHour and FixedMonth are nil if they pass as usual. The date goes on.
	FixedHour, FixedMonth *int
}

// Date is a day of a calendar. Year, Month and Day count from 1.
type Date struct {
	Year         int64
	Month, Day   int
	Hour, Minute int
	// Midnight is when the day began.
	Midnight Moment
}

// At returns the date of a moment.
func (calendar *Calendar) At(moment Moment) Date {
	days := down(int64(moment), calendar.DayTicks)
	minute := (int64(moment) - days*calendar.DayTicks) * minutesPerDay / calendar.DayTicks
	months := down(days, daysPerMonth)
	years := down(months, int64(len(calendar.Months)))
	return Date{
		Year: years + 1, Month: int(months-years*int64(len(calendar.Months))) + 1, Day: int(days-months*daysPerMonth) + 1,
		Hour: int(minute / 60), Minute: int(minute % 60), Midnight: Moment(days * calendar.DayTicks),
	}
}

// When is the reverse of At, by year, month, day, hour and minute.
func (calendar *Calendar) When(date Date) Moment {
	days := ((date.Year-1)*int64(len(calendar.Months))+int64(date.Month-1))*daysPerMonth + int64(date.Day-1)
	// Rounded up, or it would still be the minute before.
	return Moment(days*calendar.DayTicks - down(-int64(date.Hour*60+date.Minute)*calendar.DayTicks, minutesPerDay))
}

// minute is the minute of the day that counts for creatures.
func (calendar *Calendar) minute(moment Moment) int {
	if calendar.FixedHour != nil {
		return *calendar.FixedHour * 60
	}
	date := calendar.At(moment)
	return date.Hour*60 + date.Minute
}

// month is the month that counts for season and temperature.
func (calendar *Calendar) month(moment Moment) *Month {
	if calendar.FixedMonth != nil {
		return &calendar.Months[*calendar.FixedMonth-1]
	}
	return &calendar.Months[calendar.At(moment).Month-1]
}

// hourDegrees is what each hour adds to the temperature of the day.
var hourDegrees = [hoursPerDay]int64{-4, -4, -3, -3, -2, -1, 0, 1, 2, 3, 3, 4, 4, 4, 3, 3, 2, 1, 0, -1, -2, -3, -3, -4}

// Temperature is that of a moment, in whole degrees.
func (calendar *Calendar) Temperature(moment Moment) int64 {
	date := calendar.At(moment)
	month, day, hour := date.Month-1, int64(date.Day-1), date.Hour
	if calendar.FixedHour != nil {
		hour = *calendar.FixedHour
	}
	if calendar.FixedMonth != nil {
		month, day = *calendar.FixedMonth-1, middle
	}
	count := len(calendar.Months)
	here := calendar.Months[month].Temperature
	if day < middle {
		before := calendar.Months[(month+count-1)%count].Temperature
		return down(before*(middle-day)+here*(middle+day), daysPerMonth) + hourDegrees[hour]
	}
	after := calendar.Months[(month+1)%count].Temperature
	return down(here*(daysPerMonth+middle-day)+after*(day-middle), daysPerMonth) + hourDegrees[hour]
}

// Hours are a part of the day, from one minute up to and with another. It can go
// past midnight.
type Hours struct{ From, To int }

// Has says whether a moment is within the hours.
func (hours Hours) Has(calendar *Calendar, moment Moment) bool {
	minute := calendar.minute(moment)
	if hours.From <= hours.To {
		return hours.From <= minute && minute <= hours.To
	}
	return minute >= hours.From || minute <= hours.To
}

// Next is the next time after a moment that the hours begin, or false if they
// never do.
func (hours Hours) Next(calendar *Calendar, moment Moment) (Moment, bool) {
	if calendar.FixedHour != nil {
		return 0, false
	}
	date := calendar.At(moment)
	date.Hour, date.Minute = hours.From/60, hours.From%60
	begins := calendar.When(date)
	if begins <= moment {
		begins += Moment(calendar.DayTicks)
	}
	return begins, true
}

// down divides and rounds down, also below 0. By must be positive.
func down(number, by int64) int64 {
	result := number / by
	if number%by < 0 {
		result--
	}
	return result
}
