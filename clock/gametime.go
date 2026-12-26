package clock

import (
	"fmt"
	"time"

	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/utils"
)

// GameTime represents a single instant of in-game time, in terms of SECONDS since the epoch (epoch = 0).
// A "second" is the smallest unit of game time. It lines up roughly with a single update tick at the
// default HourSpeed (one real-world minute per in-game hour), but it does not actually correlate to ticks,
// so never assume 1 second = 1 tick. Game time is used for everything from NPC task scheduling and future
// events down to smooth per-second effect application.
type GameTime int64

// GameDuration represents a duration of GameTime (in-game minutes)
type GameDuration int64

// purposely not making these configurable because some things could get weird if we go away from the 24 hour clock
// (like formatting AM and PM). Also, I can't really imagine a scenario where a game is gonna want to change these anyway.
const (
	SecondsPerMinute               = 60
	MinutesPerHour                 = 60
	HoursPerDay                    = 24
	HourSpeed        time.Duration = time.Minute
	DaysPerWeek                    = 7
	DaysPerSeason                  = 30
	SeasonsPerYear                 = 4

	// Second is the smallest unit of time in the game, roughly lining up to 1 update tick (when HourSpeed is one real-world minute).
	// **However**, it does not actually correlate to ticks, so don't assume 1 second = 1 tick.
	Second GameDuration = 1
	// Minute is effectively 1 real-world second (when HourSpeed is one real-world minute)
	Minute GameDuration = Second * GameDuration(SecondsPerMinute)
	Hour   GameDuration = Minute * GameDuration(MinutesPerHour)
	Day    GameDuration = Hour * GameDuration(HoursPerDay)
	Season GameDuration = Day * GameDuration(DaysPerSeason)
	Year   GameDuration = Season * GameDuration(SeasonsPerYear)
)

func NewGameTime(minute, hour, seasonDay, season, year int) GameTime {
	if hour < 0 || hour > 23 {
		panic("hour invalid")
	}
	if minute < 0 || minute > 59 {
		panic("minute invalid")
	}
	if year < 0 || year > 10000 {
		panic("year invalid")
	}
	if seasonDay < 0 || seasonDay > DaysPerSeason-1 {
		panic("season day invalid")
	}
	if season < 0 || season >= SeasonsPerYear {
		panic("season invalid")
	}

	var gt GameTime

	gt.AddTime(GameDuration(minute) * Minute)
	gt.AddTime(GameDuration(hour) * Hour)
	gt.AddTime(GameDuration(seasonDay) * Day)
	gt.AddTime(GameDuration(season) * Season)
	gt.AddTime(GameDuration(year) * Year)

	return gt
}

// Second returns the second value of the current minute.
func (gt GameTime) Second() int {
	return int(GameDuration(gt)/Second) % SecondsPerMinute
}

// Minute returns the minute **of the current hour**. E.g. at 10:25 AM, this returns 25.
func (gt GameTime) Minute() int {
	return int(GameDuration(gt)/Minute) % MinutesPerHour
}

func (gt GameTime) Hour() int {
	return int(GameDuration(gt)/Hour) % HoursPerDay
}

func (gt GameTime) DayOfSeason() int {
	return int(GameDuration(gt)/Day) % DaysPerSeason
}

func (gt GameTime) Season() int {
	return int(GameDuration(gt)/Season) % SeasonsPerYear
}

func (gt GameTime) Year() int {
	return int(GameDuration(gt) / Year)
}

func (gt GameTime) DayOfWeek() int {
	days := int(gt) / int(Day) // whole days since epoch
	return days % DaysPerWeek
}

func (gt GameTime) String() string {
	return fmt.Sprintf("%02d:%02d Y %v S %v DoS %v/%v", gt.Hour(), gt.Minute(), gt.Year(), gt.Season(), gt.DayOfSeason(), DaysPerSeason-1)
}

func (gt GameTime) GetTimeString(formatAmPm bool) string {
	if formatAmPm {
		// do AM/PM system with 12 hour clocks
		hour := gt.Hour()
		meridiem := "AM"
		if hour >= 12 {
			// noon (12:xx) is PM; midnight (0:xx) is AM
			meridiem = "PM"
		}
		hour %= 12
		if hour == 0 {
			// midnight and noon are both 12 o'clock
			hour = 12
		}
		return fmt.Sprintf("%v:%02d %s", hour, gt.Minute(), meridiem)
	}

	// do 24 hr clock
	return fmt.Sprintf("%v:%02d", gt.Hour(), gt.Minute())
}

func (gt GameTime) IsAfter(other GameTime) bool {
	return gt > other
}

func (gt GameTime) IsEqual(other GameTime) bool {
	return gt == other
}

// AddTime advances a GameTime by the given GameDuration.
// Panics if given a negative duration value.
func (gt *GameTime) AddTime(dur GameDuration) {
	if dur < 0 {
		logz.Panicln("AddTime", "cannot add a negative duration:", dur)
	}

	*gt += GameTime(dur)
}

func (gt *GameTime) SetHourOfDay(hour int) {
	utils.PanicAssert(hour >= 0 && hour < 24, "invalid hour")
	currentHour := gt.Hour()
	if currentHour == hour {
		return
	}

	diff := hour - currentHour
	*gt += GameTime(diff) * GameTime(Hour)
}

func (gt *GameTime) ForwardToHour(hour int) {
	if gt.Hour() < hour {
		gt.SetHourOfDay(hour)
		return
	}

	gt.AddTime(Day)
	gt.SetHourOfDay(hour)
}

// Ceiling advances the gametime to the start of the next hour. if at H:00:00, nothing changes
func (gt *GameTime) Ceiling() {
	into := GameDuration(*gt) % Hour
	if into == 0 {
		return
	}
	// round up to next hour
	gt.AddTime(Hour - into)
}

// Floor sets game time to the beginning of the current hour. if at H:00:00, nothing changes
func (gt *GameTime) Floor() {
	*gt -= GameTime(GameDuration(*gt) % Hour)
}
