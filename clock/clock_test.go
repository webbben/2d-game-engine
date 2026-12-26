package clock

import (
	"testing"
)

// assertPanics fails the test unless fn panics.
func assertPanics(t *testing.T, name string, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s: expected a panic, but none occurred", name)
		}
	}()
	fn()
}

// The calendar as constants define it: 60 sec/min, 60 min/hr, 24 hr/day,
// 7 days/week, 30 days/season, 4 seasons/year.
func TestDurationConstants(t *testing.T) {
	if Minute != Second*60 {
		t.Errorf("Minute = %v, want %v", Minute, Second*60)
	}
	if Hour != Minute*60 {
		t.Errorf("Hour = %v, want %v", Hour, Minute*60)
	}
	if Day != Hour*HoursPerDay {
		t.Errorf("Day = %v, want %v", Day, Hour*HoursPerDay)
	}
	if Season != Day*DaysPerSeason {
		t.Errorf("Season = %v, want %v", Season, Day*DaysPerSeason)
	}
	if Year != Season*SeasonsPerYear {
		t.Errorf("Year = %v, want %v", Year, Season*SeasonsPerYear)
	}
}

func TestNewGameTimeRoundTrip(t *testing.T) {
	cases := []struct {
		minute, hour, seasonDay, season, year int
	}{
		{0, 0, 0, 0, 0},        // the epoch itself
		{30, 12, 14, 2, 762},   // a typical date
		{59, 23, 29, 3, 10000}, // the maximum valid moment
		{1, 1, 1, 1, 1},        // minimum non-zero everything
		{0, 18, 0, 0, 762},     // the game's canonical start time
	}
	for _, c := range cases {
		gt := NewGameTime(c.minute, c.hour, c.seasonDay, c.season, c.year)
		if got := gt.Second(); got != 0 {
			t.Errorf("NewGameTime(%v): Second() = %v, want 0", c, got)
		}
		if got := gt.Minute(); got != c.minute {
			t.Errorf("NewGameTime(%v): Minute() = %v, want %v", c, got, c.minute)
		}
		if got := gt.Hour(); got != c.hour {
			t.Errorf("NewGameTime(%v): Hour() = %v, want %v", c, got, c.hour)
		}
		if got := gt.DayOfSeason(); got != c.seasonDay {
			t.Errorf("NewGameTime(%v): DayOfSeason() = %v, want %v", c, got, c.seasonDay)
		}
		if got := gt.Season(); got != c.season {
			t.Errorf("NewGameTime(%v): Season() = %v, want %v", c, got, c.season)
		}
		if got := gt.Year(); got != c.year {
			t.Errorf("NewGameTime(%v): Year() = %v, want %v", c, got, c.year)
		}
	}
}

func TestNewGameTimeValidation(t *testing.T) {
	invalid := []struct {
		minute, hour, seasonDay, season, year int
	}{
		{60, 0, 0, 0, 0},    // minute too big
		{-1, 0, 0, 0, 0},    // negative minute
		{0, 24, 0, 0, 0},    // hour too big
		{0, 0, 30, 0, 0},    // season day too big
		{0, 0, 0, 4, 0},     // season too big
		{0, 0, 0, 0, 10001}, // year too big
	}
	for _, c := range invalid {
		assertPanics(t, "NewGameTime validation", func() { NewGameTime(c.minute, c.hour, c.seasonDay, c.season, c.year) })
	}
}

func TestSecondRollover(t *testing.T) {
	// build 23:59:59 on the last day of the last season of year 5 -
	// one second before a year boundary
	gt := NewGameTime(0, 23, 29, 3, 5)
	gt.AddTime(59*Minute + 59*Second)
	if gt.Minute() != 59 || gt.Second() != 59 {
		t.Fatalf("setup: got %02d:%02d, want 23:59:59", gt.Hour(), gt.Minute())
	}
	gt.AddTime(Second)

	if got := gt.Second(); got != 0 {
		t.Errorf("Second() = %v, want 0", got)
	}
	if got := gt.Minute(); got != 0 {
		t.Errorf("Minute() = %v, want 0", got)
	}
	if got := gt.Hour(); got != 0 {
		t.Errorf("Hour() = %v, want 0", got)
	}
	if got := gt.DayOfSeason(); got != 0 {
		t.Errorf("DayOfSeason() = %v, want 0", got)
	}
	if got := gt.Season(); got != 0 {
		t.Errorf("Season() = %v, want 0", got)
	}
	if got := gt.Year(); got != 6 {
		t.Errorf("Year() = %v, want 6", got)
	}
}

func TestSecondWithinMinute(t *testing.T) {
	gt := NewGameTime(0, 0, 0, 0, 0)
	gt.AddTime(45 * Second)
	if got := gt.Second(); got != 45 {
		t.Errorf("Second() = %v, want 45", got)
	}
	if got := gt.Minute(); got != 0 {
		t.Errorf("Minute() = %v, want 0", got)
	}
	gt.AddTime(15 * Second)
	if got := gt.Second(); got != 0 {
		t.Errorf("Second() = %v, want 0 (rollover into next minute)", got)
	}
	if got := gt.Minute(); got != 1 {
		t.Errorf("Minute() = %v, want 1", got)
	}
}

func TestDayOfWeek(t *testing.T) {
	// epoch day 0 is defined as the first day of the week
	gt := NewGameTime(0, 0, 0, 0, 0)
	if got := gt.DayOfWeek(); got != 0 {
		t.Errorf("DayOfWeek() on epoch = %v, want 0", got)
	}
	gt.AddTime(Day)
	if got := gt.DayOfWeek(); got != 1 {
		t.Errorf("DayOfWeek() after 1 day = %v, want 1", got)
	}
	// a full week cycles back
	gt.AddTime(6 * Day)
	if got := gt.DayOfWeek(); got != 0 {
		t.Errorf("DayOfWeek() after 7 days = %v, want 0", got)
	}
}

func TestComparisons(t *testing.T) {
	earlier := NewGameTime(0, 10, 0, 0, 762)
	later := NewGameTime(0, 11, 0, 0, 762)
	sameAsEarlier := NewGameTime(0, 10, 0, 0, 762)

	if !later.IsAfter(earlier) {
		t.Error("later should be after earlier")
	}
	if earlier.IsAfter(later) {
		t.Error("earlier should not be after later")
	}
	if later.IsAfter(sameAsEarlier) && !earlier.IsEqual(sameAsEarlier) {
		t.Error("same instants should be equal and not after each other")
	}
	// sub-minute precision: one second later
	gt := NewGameTime(30, 10, 0, 0, 762)
	gtPlus := gt
	gtPlus.AddTime(Second)
	if !gtPlus.IsAfter(gt) {
		t.Error("one second later should compare as after")
	}
}

func TestAddTimeNegativePanics(t *testing.T) {
	gt := NewGameTime(0, 0, 0, 0, 0)
	assertPanics(t, "AddTime negative duration", func() { gt.AddTime(-Second) })
}

func TestCeilingFloor(t *testing.T) {
	// 10:30:45
	gt := NewGameTime(30, 10, 5, 1, 3)
	gt.AddTime(45 * Second)

	ceiled := gt
	ceiled.Ceiling()
	if ceiled.Hour() != 11 || ceiled.Minute() != 0 || ceiled.Second() != 0 {
		t.Errorf("Ceiling() from 10:30:45 = %02d:%02d:%02d, want 11:00:00",
			ceiled.Hour(), ceiled.Minute(), ceiled.Second())
	}

	floored := gt
	floored.Floor()
	if floored.Hour() != 10 || floored.Minute() != 0 || floored.Second() != 0 {
		t.Errorf("Floor() from 10:30:45 = %02d:%02d:%02d, want 10:00:00",
			floored.Hour(), floored.Minute(), floored.Second())
	}

	// exact hour boundaries are unchanged
	exact := NewGameTime(0, 10, 5, 1, 3)
	exactCeil := exact
	exactCeil.Ceiling()
	if !exactCeil.IsEqual(exact) {
		t.Error("Ceiling() at an exact hour should be a no-op")
	}
	exactFloor := exact
	exactFloor.Floor()
	if !exactFloor.IsEqual(exact) {
		t.Error("Floor() at an exact hour should be a no-op")
	}

	// seconds within the hour still count: 10:00:45 ceils to 11:00:00
	mostlyExact := NewGameTime(0, 10, 5, 1, 3)
	mostlyExact.AddTime(45 * Second)
	mostlyExact.Ceiling()
	if mostlyExact.Hour() != 11 || mostlyExact.Minute() != 0 || mostlyExact.Second() != 0 {
		t.Errorf("Ceiling() from 10:00:45 = %02d:%02d:%02d, want 11:00:00",
			mostlyExact.Hour(), mostlyExact.Minute(), mostlyExact.Second())
	}
}

func TestSetHourOfDayAndForwardToHour(t *testing.T) {
	// SetHourOfDay sets the hour, keeping minute and second
	gt := NewGameTime(30, 10, 5, 1, 3)
	gt.AddTime(45 * Second)
	gt.SetHourOfDay(6)
	if gt.Hour() != 6 || gt.Minute() != 30 || gt.Second() != 45 {
		t.Errorf("SetHourOfDay(6) from 10:30:45 = %02d:%02d:%02d, want 06:30:45",
			gt.Hour(), gt.Minute(), gt.Second())
	}

	// ForwardToHour: moving forward within the same day keeps the day
	gt = NewGameTime(30, 10, 5, 1, 3)
	gt.ForwardToHour(14)
	if gt.Hour() != 14 || gt.DayOfSeason() != 5 {
		t.Errorf("ForwardToHour(14) from day 5 10:30 = day %v %02d:%02d, want day 5 14:30",
			gt.DayOfSeason(), gt.Hour(), gt.Minute())
	}

	// ForwardToHour when already at/past the target rolls to the next day
	gt = NewGameTime(30, 14, 5, 1, 3)
	gt.ForwardToHour(14)
	if gt.Hour() != 14 || gt.DayOfSeason() != 6 {
		t.Errorf("ForwardToHour(14) from day 5 14:30 = day %v %02d, want day 6 14:30",
			gt.DayOfSeason(), gt.Hour())
	}
}

func TestGetTimeString(t *testing.T) {
	cases := []struct {
		hour, minute int
		amPm         bool
		want         string
	}{
		{9, 5, true, "9:05 AM"},
		{13, 5, true, "1:05 PM"},
		{0, 15, true, "12:15 AM"},  // midnight
		{12, 30, true, "12:30 PM"}, // noon
		{23, 59, true, "11:59 PM"},
		{9, 5, false, "9:05"},
		{23, 59, false, "23:59"},
		{0, 0, false, "0:00"},
	}
	for _, c := range cases {
		gt := NewGameTime(c.minute, c.hour, 0, 0, 762)
		if got := gt.GetTimeString(c.amPm); got != c.want {
			t.Errorf("GetTimeString(%v) at %02d:%02d = %q, want %q",
				c.amPm, c.hour, c.minute, got, c.want)
		}
	}
}
