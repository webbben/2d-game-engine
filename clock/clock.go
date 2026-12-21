// Package clock defines the internal game clock
package clock

import (
	"fmt"
	"sync"
	"time"
)

type Clock struct {
	mu          sync.RWMutex
	currentTime GameTime

	lastMinuteTick time.Time
	minuteSpeed    time.Duration
}

func (c *Clock) String() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return fmt.Sprintf("%02d:%02d Y %v S %v DoS %v/%v DoW %v/%v",
		c.currentTime.Hour(),
		c.currentTime.Minute(),
		c.currentTime.Year(),
		c.currentTime.Season(),
		c.currentTime.DayOfSeason(),
		DaysPerSeason-1,
		c.currentTime.DayOfWeek(),
		DaysPerWeek-1,
	)
}

func (c *Clock) GetTimeString(formatAmPm bool) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.currentTime.GetTimeString(formatAmPm)
}

// triggers a regular "tick" of the games clock, advancing the game time by the smallest unit (a minute).
func (c *Clock) tickTock() {
	c.lastMinuteTick = time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()

	c.currentTime.AddTime(Minute)
}

func (c *Clock) GetCurrentGameTime() GameTime {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.currentTime
}

func (c *Clock) IsTimePast(gt GameTime) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.currentTime.IsAfter(gt)
}

func (c *Clock) GetFutureGameTime(dur GameDuration) GameTime {
	c.mu.RLock()
	defer c.mu.RUnlock()
	gt := c.currentTime

	gt.AddTime(dur)
	return gt
}

func (c *Clock) PassTime(dur GameDuration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.currentTime.AddTime(dur)
}

func (c *Clock) SetGameTime(gt GameTime) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.currentTime = gt
}

// SetDateAndTime sets the exact date and time of the clock.
// Basically just a wrapper around NewGameTime.
// For passing time in the game, you can use PassTime instead.
func (c *Clock) SetDateAndTime(hour, minute, seasonDay, season, year int) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.currentTime = NewGameTime(minute, hour, seasonDay, season, year)
}

func NewClock(initTime GameTime) *Clock {
	c := Clock{
		minuteSpeed: HourSpeed / time.Duration(MinutesPerHour),
	}

	c.currentTime = initTime

	return &c
}

func (c *Clock) Update() (hourChanged bool) {
	// update time
	if time.Since(c.lastMinuteTick) < c.minuteSpeed {
		return false
	}

	beforeTickHour := c.GetCurrentGameTime().Hour()
	c.tickTock()
	// check if the hour changed, to pass back to caller
	return beforeTickHour != c.GetCurrentGameTime().Hour()
}
