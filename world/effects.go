package world

import (
	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/utils"
)

// Effects are used in places like dialogs and quests. They represent an interface of core effects
// that can be applied to the game world, and have centralized logic here.

// AddItemEffect adds an item to the player's inventory.
// TODO: if the player's inventory is full, then the item just appears on the ground next to the player
type AddItemEffect struct {
	ItemID   id.ItemID
	Quantity *int // if unset, defaults to 1. use this to enable giving larger quantities.
}

func (e AddItemEffect) Apply(ctx defs.WorldEffectContext) {
	utils.PanicAssert(e.ItemID != "", "item ID empty")
	quantity := 1
	if e.Quantity != nil {
		quantity = *e.Quantity
		if quantity <= 0 {
			panic("custom quantity was <= 0")
		}
	}
	ctx.AddItem(e.ItemID, quantity)
}

type RemoveItemEffect struct {
	ItemID   id.ItemID
	Quantity *int // defaults to 1
}

func (e RemoveItemEffect) Apply(ctx defs.WorldEffectContext) {
	utils.PanicAssert(e.ItemID != "", "item ID empty")
	quantity := 1
	if e.Quantity != nil {
		quantity = *e.Quantity
		if quantity <= 0 {
			panic("quantity was <= 0")
		}
	}
	ctx.RemoveItem(e.ItemID, quantity)
}

type ConsumeItemEffect struct {
	ItemID id.ItemID
}

func (e ConsumeItemEffect) Apply(ctx defs.WorldEffectContext) {
	ctx.ConsumeItem(e.ItemID)
}

type AddRoleEffect struct {
	RoleID id.RoleID
}

func (e AddRoleEffect) Apply(ctx defs.WorldEffectContext) {
	ctx.AddRole(e.RoleID)
}

type RemoveRoleEffect struct {
	RoleID id.RoleID
}

func (e RemoveRoleEffect) Apply(ctx defs.WorldEffectContext) {
	ctx.RemoveRole(e.RoleID)
}

// ScheduleFutureEventEffect is for scheduling a future event. Events can be used to schedule certain world effects too, but only very specific ones
// where it seems likely to want to "undo" a current effect. For example, you can use the AddRole effect, then schedule an event to undo that via an event
// that triggers the RemoveRole effect. I'll try to fill these out with more world effect support as the need arises.
//
// Supported world effects so far:
//   - RemoveRole
//
// Q: Why not add functionality for scheduling future effects? Then, you don't need to worry about adding event infrastructure for each effect type, right?
//   - A: True, but the messy part is saving and loading scheduled effects. Effects are an interface type, so we would need a way to preserve knowledge of the original
//     Data type/struct. Without that, the implementation of Apply is lost. Not that crazy hard to do, but would require a lot of infrastructure to ensure saving
//     and loading these effects is handled right. Also, I anticipate only a handful of world effects will actually ever need to be scheduled for the future, like role stuff.
type ScheduleFutureEventEffect struct {
	Event               defs.Event
	SpecificDate        *clock.GameTime // you can optionally define a specific, hard-coded time. otherwise, this event uses relative times.
	WaitDays, WaitHours int             // for waiting relative times; can wait either a specific number of days, or a specific number of hours (but not both)
	// for use either by itself, or with 'WaitDays' only; If used with WaitDays, it will schedule the event for the number of days in the future, at this specific hour.
	// useful for scheduling events that are a relative number of days, but should fire at a certain time of day, like "tomorrow at 9AM"
	UntilHour *int
}

func (e ScheduleFutureEventEffect) Apply(ctx defs.WorldEffectContext) {
	gt := e.SpecificDate
	if gt == nil {
		if e.WaitDays != 0 && e.WaitHours != 0 {
			panic("cannot use relative wait times of days and hours at the same time")
		}

		currentTime := ctx.GetCurrentGameTime()
		gt = &currentTime
		if e.WaitDays != 0 {
			gt.AddTime(clock.GameDuration(e.WaitDays) * clock.Day)
			if e.UntilHour != nil {
				gt.SetHourOfDay(*e.UntilHour)
			}
		} else if e.WaitHours != 0 {
			gt.AddTime(clock.GameDuration(e.WaitHours) * clock.Hour)
		} else if e.UntilHour != nil {
			gt.ForwardToHour(*e.UntilHour)
		} else {
			logz.Println("ScheduleFutureEventEffect", e)
			logz.Panicln("ScheduleFutureEventEffect", "time parameters for future event were invalid.")
		}
	}

	if gt == nil {
		logz.Println("ScheduleFutureEventEffect", e.Event.Type)
		logz.Panicln("ScheduleFutureEventEffect", "gametime was nil")
	}

	ctx.BroadcastEvent(defs.Event{
		Type: pubsub.EventScheduleFutureEvent,
		Data: map[string]any{
			"event": e.Event,
			"time":  *gt,
		},
	})
}

// StartCustomLoadScreenEffect causes a load screen (transition + execute load script) to occur in a dialog.
// Using this effect will cause dialog to end.
type StartCustomLoadScreenEffect struct {
	TransitionScreenID              id.ScreenID
	OpenTransition, CloseTransition defs.Transition
	LoadFunction                    func(ctx defs.GameContext)
}

type StartLoadScreenEffect struct {
	LoadFunction func(ctx defs.GameContext)
}

type AddGoldEffect struct {
	Amount int
}

func (e AddGoldEffect) Apply(ctx defs.WorldEffectContext) {
	ctx.AddGold(e.Amount)
}

type RemoveGoldEffect struct {
	Amount int
}

func (e RemoveGoldEffect) Apply(ctx defs.WorldEffectContext) {
	ctx.RemoveGold(e.Amount)
}

type EventEffect struct {
	Event defs.Event
}

func (e EventEffect) Apply(ctx defs.WorldEffectContext) {
	ctx.BroadcastEvent(e.Event)
}

type AssignTaskEffect struct {
	CharDefID         id.CharacterDefID
	TaskDef           defs.TaskDef
	PanicIfNoListener bool // if no NPC receives this assign task event, set this to trigger a panic
}

func (e AssignTaskEffect) Apply(ctx defs.WorldEffectContext) {
	ctx.AssignTaskToNPC(e.CharDefID, e.TaskDef, e.PanicIfNoListener)
}

type QueueScenarioEffect struct {
	ScenarioID defs.ScenarioID
}

func (a QueueScenarioEffect) Apply(ctx defs.WorldEffectContext) {
	ctx.QueueScenario(a.ScenarioID)
}

type UnlockEffect struct {
	MapLock defs.MapLock
}

func (a UnlockEffect) Apply(ctx defs.WorldEffectContext) {
	ctx.UnlockMapLock(a.MapLock.MapID, a.MapLock.LockID)
}

type TravelToMapEffect struct {
	MapID        id.MapID
	ToSpawnIndex int
	Hours        int
}

func (e TravelToMapEffect) Apply(ctx defs.WorldEffectContext) {
	logz.Println("world effect", "travel to map:", e.MapID, e.ToSpawnIndex)
	ctx.TravelToMap(e.MapID, e.ToSpawnIndex, e.Hours)
}

type AddOpinionModEffect struct {
	Mod      defs.OpinionModifier
	RelHours int                 // set this to use a relative "Until", rather than an explicit GameTime like OpinionModifier has
	Holder   id.CharacterStateID // if left empty, assumed to be an NPC in a dialog
	Subject  id.CharacterStateID // if left empty, assumed to be the player
}

func (e AddOpinionModEffect) Apply(ctx defs.WorldEffectContext) {
	if e.Holder == "" {
		e.Holder = ctx.GetDialogNPC()
		if e.Holder == "" {
			logz.Println("AddOpinionModEffect", e.Mod)
			logz.Panicln("AddOpinionModEffect", "Holder was empty, so we tried to get the current dialog NPC, but that came back as empty too. Holder should only be empty if being called from a dialog")
		}
	}
	if e.Subject == "" {
		e.Subject = id.PlayerStateID
	}
	if e.RelHours > 0 {
		if e.Mod.Until != nil {
			logz.Println("AddOpinionModEffect", e.Mod)
			logz.Panicln("AddOpinionModEffect", "RelHours was set, but Mod also had an Until set... which one should we use?")
		}
		currentTime := ctx.GetCurrentGameTime()
		currentTime.AddTime(clock.GameDuration(e.RelHours) * clock.Hour)
		e.Mod.Until = &currentTime
	}
	ctx.AddOpinionModifier(e.Holder, e.Subject, e.Mod)
}

type InitiateCombatEffect struct {
	CharStateID       id.CharacterStateID // if left empty, assumed to be the NPC in a dialog
	TargetCharStateID id.CharacterStateID // if left empty, assumed to be the player
}

func (e InitiateCombatEffect) Apply(ctx defs.WorldEffectContext) {
	if e.CharStateID == "" {
		e.CharStateID = ctx.GetDialogNPC()
		if e.CharStateID == "" {
			logz.Println("InitiateCombatEffect", e)
			logz.Panicln("InitiateCombatEffect", "CharStateID was empty, so we tried to get the current dialog NPC, but that came back as empty too. CharStateID should only be empty if being called from a dialog")
		}
	}
	if e.TargetCharStateID == "" {
		e.TargetCharStateID = id.PlayerStateID
	}
	ctx.InitiateCombat(e.CharStateID, e.TargetCharStateID)
}

// AcceptSurrenderEffect ends a fight because the npc surrendered and the player took the deal. The npc
// stops fighting and control returns to whatever this hour's schedule says next.
//
// The reward itself (gold or a valuable item, transferred out of the npc's inventory) is a later
// phase; this transfers nothing.
type AcceptSurrenderEffect struct {
	CharStateID id.CharacterStateID // if left empty, assumed to be the NPC in the current dialog
}

func (e AcceptSurrenderEffect) Apply(ctx defs.WorldEffectContext) {
	if e.CharStateID == "" {
		e.CharStateID = ctx.GetDialogNPC()
		if e.CharStateID == "" {
			logz.Println("AcceptSurrenderEffect", e)
			logz.Panicln("AcceptSurrenderEffect", "CharStateID was empty, so we tried to get the current dialog NPC, but that came back as empty too. CharStateID should only be empty if being called from a dialog")
		}
	}
	ctx.AcceptNPCSurrender(e.CharStateID)
}

// AssignFollowerEffect recruits an NPC as a follower of a leader (the player by default). Use it from a
// dialog topic once the opinion/persuasion gate has been satisfied.
type AssignFollowerEffect struct {
	FollowID      string              // set this to give the follower relationship a specific ID. useful when an NPC can be engaged in more than one type of follower relationship.
	CharStateID   id.CharacterStateID // the follower; if left empty, assumed to be the NPC in a dialog
	LeaderStateID id.CharacterStateID // if left empty, assumed to be the player
}

func (e AssignFollowerEffect) Apply(ctx defs.WorldEffectContext) {
	if e.CharStateID == "" {
		e.CharStateID = ctx.GetDialogNPC()
		if e.CharStateID == "" {
			logz.Println("AssignFollowerEffect", e)
			logz.Panicln("AssignFollowerEffect", "CharStateID was empty, so we tried to get the current dialog NPC, but that came back as empty too. CharStateID should only be empty if being called from a dialog")
		}
	}
	if e.LeaderStateID == "" {
		e.LeaderStateID = id.PlayerStateID
	}
	ctx.AssignFollower(e.CharStateID, e.LeaderStateID, e.FollowID)
}

// DismissFollowerEffect ends an NPC's follower assignment; the NPC returns to their schedule.
type DismissFollowerEffect struct {
	CharStateID id.CharacterStateID // if left empty, assumed to be the NPC in a dialog
}

func (e DismissFollowerEffect) Apply(ctx defs.WorldEffectContext) {
	if e.CharStateID == "" {
		e.CharStateID = ctx.GetDialogNPC()
		if e.CharStateID == "" {
			logz.Println("DismissFollowerEffect", e)
			logz.Panicln("DismissFollowerEffect", "CharStateID was empty, so we tried to get the current dialog NPC, but that came back as empty too. CharStateID should only be empty if being called from a dialog")
		}
	}
	ctx.DismissFollower(e.CharStateID)
}

type GainXPEffect struct {
	SkillID id.SkillID
	XP      int
}

func (e GainXPEffect) Apply(ctx defs.WorldEffectContext) {
	ctx.GainXP(e.SkillID, e.XP)
}
