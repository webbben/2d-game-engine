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

	lastSecondTick time.Time
	secondSpeed    time.Duration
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

// triggers a regular "tick" of the games clock, advancing the game time by the smallest unit (a second).
func (c *Clock) tickTock() {
	elapsed := time.Since(c.lastSecondTick)

	if elapsed >= time.Second {
		// updates to clock must have been paused for some time, so ignore this call
		// and reset lastSecondTick so that normal time progress can resume without "skipping ahead"
		c.lastSecondTick = time.Now()
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	// since in-game "seconds" are close to the same amount of time per ebiten tick, we have to
	// carefully calculate the "real" elapsed game-time seconds and make sure there are no rounding errors.

	due := int(elapsed / c.secondSpeed)
	if due <= 0 {
		return // not a full game second yet; the remainder carries over
	}

	// Advance the anchor by exactly the time consumed - NOT time.Now().
	// This is so sub-second remainders accumulate instead of being discarded.
	// (Ticking at 17ms with secondSpeed 16.7ms; each call consumes 16.7ms, the 0.3 remainder builds up,
	// and every ~5th call catches up 2 seconds. No long-run drift.)
	c.lastSecondTick = c.lastSecondTick.Add(time.Duration(due) * c.secondSpeed)

	c.currentTime.AddTime(GameDuration(due) * Second)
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
		secondSpeed: HourSpeed / time.Duration(MinutesPerHour*SecondsPerMinute),
	}

	c.currentTime = initTime

	return &c
}

func (c *Clock) Update() (hourChanged bool) {
	// update time
	elapsed := time.Since(c.lastSecondTick)
	if elapsed < c.secondSpeed {
		return false
	}

	beforeTickHour := c.GetCurrentGameTime().Hour()
	c.tickTock()
	// check if the hour changed, to pass back to caller
	return beforeTickHour != c.GetCurrentGameTime().Hour()
}
