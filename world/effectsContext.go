package world

import (
	"fmt"
	"slices"
	"time"

	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/state"
	"github.com/webbben/2d-game-engine/entity"
	characterstate "github.com/webbben/2d-game-engine/entity/characterState"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/tiled"
	"github.com/webbben/2d-game-engine/utils"
	"github.com/webbben/2d-game-engine/world/npc"
)

// This file holds all the actual implementations for the WorldEffectContext interface.
// This is where the logic goes for all those functions, which can then be used in world effects.

// World is the single implementation of the world-effect and world-info contracts. Game and
// DialogContext embed this context rather than re-declaring pass-through methods for each effect.
var (
	_ defs.WorldEffectContext = &World{}
	_ defs.GameDialogContext  = &World{}
)

func (w *World) GetCurrentGameTime() clock.GameTime {
	return w.Clock.GetCurrentGameTime()
}

func (w *World) GetMapID() id.MapID {
	return w.GetActiveMapID()
}

func (w *World) GetActiveMapDef() defs.MapDef {
	if w.ActiveMap == nil {
		logz.Panicln("GetActiveMapDef", "tried to get active map def, but active map is nil")
	}
	mapInfo, mapDef, _ := w.Dataman.GetAllMapData(w.ActiveMap.MapID)
	mapDef.Region = mapInfo.RegionID
	mapDef.DisplayName = mapInfo.DisplayName
	return mapDef
}

func (w *World) GetPlayerInfo() defs.PlayerInfo {
	if w.Player == nil {
		logz.Panicln("GetPlayerInfo", "tried to get player info, but player is nil")
	}
	return w.Player.GetPlayerInfo()
}

func (w *World) AddItem(itemID id.ItemID, quantity int) {
	if quantity <= 0 {
		logz.Panic("item quantity was <= 0")
	}
	playerCharState := w.Dataman.CharacterStates.Get(id.PlayerStateID)
	itemToAdd := w.Dataman.NewItemState(itemID, quantity)
	success, remaining := characterstate.AddItemToInventory(playerCharState, *itemToAdd, w.Dataman)
	addedQuantity := quantity - remaining.Quantity
	if !success {
		// inventory must be full
		w.EventBus.Publish(defs.Event{
			Type: pubsub.EventInventoryFull,
		})
		// drop the remaining items on the ground
		w.DropItemOnGround(itemID, remaining.Quantity, remaining.Durability)
	}

	if addedQuantity > 0 {
		w.EventBus.Publish(defs.Event{
			Type: pubsub.EventAddItem,
			Data: map[string]any{
				"itemID":   itemID,
				"quantity": addedQuantity,
			},
		})
	}
}

func (w *World) AddGold(amount int) {
	if amount == 0 {
		return
	}
	characterstate.EarnMoney(&w.Player.CharacterStateRef.StandardInventory, amount, w.Dataman)
	w.EventBus.Publish(defs.Event{
		Type: pubsub.EventGoldChange,
		Data: map[string]any{
			"amount": amount,
		},
	})
}

func (w *World) RemoveGold(amount int) {
	if amount == 0 {
		return
	}
	characterstate.SpendMoney(&w.Player.CharacterStateRef.StandardInventory, amount, w.Dataman)
	w.EventBus.Publish(defs.Event{
		Type: pubsub.EventGoldChange,
		Data: map[string]any{
			"amount": -amount,
		},
	})
}

func (w *World) AddRole(roleID id.RoleID) {
	if w.Player == nil {
		logz.Panic("Player was nil!")
	}
	w.Player.CharacterStateRef.Roles[roleID] = true
	w.EventBus.Publish(defs.Event{
		Type: pubsub.EventRoleAdded,
		Data: map[string]any{"roleID": roleID},
	})
}

func (w *World) RemoveRole(roleID id.RoleID) {
	if w.Player == nil {
		logz.Panic("Player was nil!")
	}
	delete(w.Player.CharacterStateRef.Roles, roleID)
	w.EventBus.Publish(defs.Event{
		Type: pubsub.EventRoleRemoved,
		Data: map[string]any{"roleID": roleID},
	})
}

func (w *World) BroadcastEvent(e defs.Event) {
	w.EventBus.Publish(e)
}

func (w *World) AssignTaskToNPC(charDefID id.CharacterDefID, taskDef defs.TaskDef, requireListener bool) {
	logz.Println("AssignTaskToNPC", "assigning task to NPC", charDefID, ":", taskDef.TaskID)
	// confirm this is the ID of a unique characterDef
	charDef := w.Dataman.CharacterDefs.Get(charDefID)
	if !charDef.Unique {
		logz.Panicln("AssignTaskToNPC", "characterDef of ID given is not unique; can only assign tasks to specific characters if they are unique.")
	}

	// Unique character defs get their def ID as their character state ID (see DataManager.GetNewCharStateID),
	// so the def ID is the state ID here by construction.
	w.EventBus.Publish(pubsub.NPCAssignTask(id.CharacterStateID(charDefID), taskDef))
}

// AssignFollower records the durable follower assignment and starts the follower task. The follower
// must be a regular in-world NPC; scenario temp characters are scripted and must not be recruited.
func (w *World) AssignFollower(followerCharStateID, leaderCharStateID id.CharacterStateID, followID string) {
	if followerCharStateID == "" {
		logz.Panicln("AssignFollower", "follower char state ID was empty")
	}
	if leaderCharStateID == "" {
		logz.Panicln("AssignFollower", "leader char state ID was empty")
	}
	if followerCharStateID == leaderCharStateID {
		logz.Panicln("AssignFollower", "a character cannot follow themselves:", followerCharStateID)
	}

	leaderState, ok := w.Dataman.CharacterStates.Lookup(leaderCharStateID)
	if !ok {
		logz.Panicln("AssignFollower", "leader does not exist:", leaderCharStateID)
	}
	if leaderState.Dead {
		logz.Panicln("AssignFollower", "leader is dead:", leaderCharStateID)
	}

	follower := w.getInWorldNPC(followerCharStateID)
	if follower == nil {
		logz.Panicln("AssignFollower", "follower is not a current in-world NPC:", followerCharStateID)
	}
	if follower.CharacterStateRef.Temp {
		logz.Panicln("AssignFollower", "cannot recruit a temporary scenario NPC:", followerCharStateID)
	}
	if follower.Entity.IsDead() {
		logz.Panicln("AssignFollower", "follower is dead:", followerCharStateID)
	}

	logz.Println("AssignFollower", follower.WhoAmI(), "now follows", leaderCharStateID)
	follower.CharacterStateRef.LeaderID = leaderCharStateID
	follower.CharacterStateRef.FollowID = followID
	follower.BeginFollowingLeader()
}

// DismissFollower clears the durable assignment; the running follower task notices on its next update
// and the NPC returns to its normal schedule.
func (w *World) DismissFollower(followerCharStateID id.CharacterStateID) {
	if followerCharStateID == "" {
		logz.Panicln("DismissFollower", "follower char state ID was empty")
	}
	follower := w.getInWorldNPC(followerCharStateID)
	if follower == nil {
		logz.Panicln("DismissFollower", "follower is not a current in-world NPC:", followerCharStateID)
	}
	logz.Println("DismissFollower", follower.WhoAmI())
	follower.StopFollowingLeader()
}

func (w *World) InitiateCombat(charStateID, targetCharStateID id.CharacterStateID) {
	npcRef := w.getInWorldNPC(charStateID)
	if npcRef == nil {
		logz.Panicln("InitiateCombat", "initiating NPC is not a current in-world NPC:", charStateID)
	}

	var targetEntity *entity.Entity
	if targetCharStateID == id.PlayerStateID {
		if w.Player == nil {
			logz.Panicln("InitiateCombat", "target is the player, but the player is nil")
		}
		targetEntity = w.Player.Entity
	} else {
		targetNPC := w.getInWorldNPC(targetCharStateID)
		if targetNPC == nil {
			logz.Panicln("InitiateCombat", "target NPC is not a current in-world NPC:", targetCharStateID)
		}
		targetEntity = targetNPC.Entity
	}

	taskDef := defs.TaskDef{
		TaskID:   npc.TaskFight,
		Priority: npc.Emergency,
		Params:   npc.FightTaskParams{TargetEntity: targetEntity},
	}

	// Record the fight before assigning the task, so that by the time the NPC starts fighting it's
	// already findable as a combatant. Note this can legitimately do nothing (if the initiator is
	// already fighting someone else) -- the task assignment below is unchanged either way.
	//
	// Both intents are hardcoded for now because nothing else has a reason to start a fight yet. The
	// initiator is assumed to mean it, and the target is assumed to be defending themselves; that's the
	// right reading for every caller today, which is NPCs reacting to an attack or a scripted world
	// effect. When a task starts a fight for its own reasons -- a robber's task confronting someone who
	// won't hand over their purse -- that's where IntentRob would come in, and the intent belongs on
	// that task rather than here. See defs.CombatIntent.
	session := w.StartCombat(charStateID, targetCharStateID, defs.IntentKill, defs.IntentSelfDefense)

	w.EventBus.Publish(pubsub.NPCAssignTask(charStateID, taskDef))

	// The target is now a combatant too, and needs to find that out. Without this they stand there as
	// a participant in a fight they never started until something lands a hit on them. StartCombat
	// returns nil only when both were already committed elsewhere, so a non-nil result means the
	// target was actually drawn in. OnDrawnIntoCombat re-runs StartCombat and finds nothing to do,
	// which is harmless, and its guards keep a second declaration from restarting a fight already
	// in progress. Note it deliberately goes through OnDrawnIntoCombat rather than OnAttacked:
	// nothing struck the target here, so they must not record the initiator as an attacker.
	if session != nil && targetCharStateID != id.PlayerStateID {
		if target := w.getInWorldNPC(targetCharStateID); target != nil {
			target.OnDrawnIntoCombat(npcRef.Entity)
		}
	}
}

// HasNPCSurrenderOffer returns whether an npc has a surrender offer pending. False if the npc isn't
// on the map (a dialog could still be closing out as the player changes maps).
func (w *World) HasNPCSurrenderOffer(charStateID id.CharacterStateID) bool {
	npcRef := w.getInWorldNPC(charStateID)
	if npcRef == nil {
		return false
	}
	return npcRef.IsOfferingSurrender()
}

// AcceptNPCSurrender ends the fight. The npc is flagged as surrendered so it won't take another
// surrender offer, and gets TaskDoNothing, which clears its current task; the task decision loop then
// picks up whatever this hour's schedule says next.
func (w *World) AcceptNPCSurrender(charStateID id.CharacterStateID) {
	npcRef := w.getInWorldNPC(charStateID)
	if npcRef == nil {
		logz.Panicln("AcceptNPCSurrender", "npc is not a current in-world NPC:", charStateID)
	}
	npcRef.MarkSurrendered()

	// Accepting ends this character's part in the fight: they've given it up and won't be attacked
	// again, so they stop being a combatant. Note the *other* side stays in the session -- they may
	// still be fighting someone else, or the fight may now be over, which LeaveCombat sorts out.
	w.LeaveCombat(charStateID)

	// Finish the surrender task rather than swapping in another one. Once it reports done, the task
	// decision loop picks this hour's schedule up on its own. Assigning TaskDoNothing instead would go
	// through clearTask, which nils the task without ever calling Finish -- so the task's dialog-ended
	// subscription would stay registered, and the next time any dialog with this npc closed it would
	// react and send them running for no reason.
	if surrenderTask, ok := npcRef.CurrentTask.(*npc.SurrenderTask); ok {
		surrenderTask.Finish(npc.TaskResult{Status: npc.ResultSuccess})
	}
}

// getInWorldNPC resolves an NPC by char state ID, first from the world's regular
// NPC registry, and falling back to temp scenario NPCs placed in the active map.
func (w *World) getInWorldNPC(charStateID id.CharacterStateID) *npc.NPC {
	if n, exists := w.NPCs[charStateID]; exists {
		return n
	}
	if w.ActiveMap != nil {
		for _, n := range w.ActiveMap.GetAllNPCs() {
			if n.CharacterStateRef.ID == charStateID {
				return n
			}
		}
	}
	return nil
}

func (w *World) QueueScenario(id defs.ScenarioID) {
	scenarioDef := w.Dataman.ScenarioDefs.Get(id)

	mapID := scenarioDef.MapID
	if mapID == "" {
		panic("mapID was empty")
	}

	w.EnsureMapStateExists(mapID)

	mapState := w.Dataman.MapStates.Get(mapID)

	// ensure this scenario is not already queued up
	for _, scenarioID := range mapState.QueuedScenarios {
		if scenarioID == id {
			logz.Println("QueueScenario", id)
			logz.Panicln("QueueScenario", "tried to queue a scenario, but its ID was already in the scenario queue for this map")
		}
	}

	mapState.QueuedScenarios = append(mapState.QueuedScenarios, id)

	logz.Println("Scenario Queued", "queued", id, "in map", mapID)
}

func (w *World) UnlockMapLock(mapID id.MapID, lockID string) {
	w.EnsureMapStateExists(mapID)

	mapState := w.Dataman.MapStates.Get(mapID)
	lockState, exists := mapState.MapLocks[lockID]
	if !exists {
		logz.Println("UnlockMapLock", mapID, "lockID:", lockID)
		logz.Panicln("UnlockMapLock", "given lock ID was not found in map")
	}
	lockState.Unlocked = true
	mapState.MapLocks[lockID] = lockState

	w.EventBus.Publish(defs.Event{
		Type: pubsub.EventUnlock,
		Data: map[string]any{
			"mapID":  mapID,
			"lockID": lockID,
		},
	})
}

func (w *World) SetMapLock(mapID id.MapID, lockID string, lockLevel int) {
	w.EnsureMapStateExists(mapID)

	mapState := w.Dataman.MapStates.Get(mapID)
	lockState, exists := mapState.MapLocks[lockID]
	if !exists {
		logz.Println("UnlockMapLock", mapID, "lockID:", lockID)
		logz.Panicln("UnlockMapLock", "given lock ID was not found in map")
	}
	// if lockLevel is 0, we just set the lock to the original value
	if lockLevel == 0 {
		lockLevel = lockState.OriginalLockLevel
	}
	lockState.LockLevel = lockLevel
	lockState.Unlocked = false

	mapState.MapLocks[lockID] = lockState

	w.EventBus.Publish(defs.Event{
		Type: pubsub.EventUnlock,
		Data: map[string]any{
			"mapID":  mapID,
			"lockID": lockID,
		},
	})
}

func (w *World) TravelToMap(mapID id.MapID, spawnIndex int, hours int) {
	// Basically, we just do an EnterMap followed by a timelapse.
	// Timelapse expects the player to be in a map, and handles changing the time and picking the correct NPCs to initialize in the map.

	loadFunc := func(ctx defs.GameContext) {
		w.EnterMap(mapID, spawnIndex, false)
		if hours > 0 {
			newTime := w.GetCurrentGameTime()
			newTime.AddTime(clock.GameDuration(hours) * clock.Hour)
			w.TimeLapse(newTime)
		}
		time.Sleep(time.Second) // since the time lapse might need to wait for background loop to pause, wait a second before ending the loading screen
	}

	// pause the simulation while loading
	w.SimPaused.Store(true)

	// block player changes so they can't accidentally enter the same map twice
	w.BlockPlayerChanges = true
	w.GameCtx.StartLoadScreen(loadFunc)
}

func (w *World) AddOpinionModifier(holder, subject id.CharacterStateID, mod defs.OpinionModifier) {
	characterstate.AddOpinionModifier(holder, subject, mod, w.Dataman)
}

func (w *World) GetDialogNPC() id.CharacterStateID {
	if w.ActiveMap == nil {
		return ""
	}
	return w.ActiveMap.GetDialogNPC()
}

func (w *World) DropItemOnGround(itemID id.ItemID, quantity int, durability float64) {
	utils.PanicAssert(itemID != "", "itemID was empty")
	utils.PanicAssert(quantity > 0, "quantity was <= 0")
	utils.PanicAssert(w.ActiveMap != nil, "active map is nil")
	utils.PanicAssert(w.Player != nil, "player was nil")

	w.EnsureMapStateExists(w.ActiveMap.MapID)

	mapState := w.Dataman.MapStates.Get(w.ActiveMap.MapID)

	// dropped items land on the player's tile
	playerTile := w.Player.Entity.GetEntityInfo().TilePos
	x := float64(playerTile.X * config.TileSize)
	y := float64(playerTile.Y * config.TileSize)

	expiresAt := w.Clock.GetFutureGameTime(24)
	st := state.MapItemState{
		ID:        nextRuntimeItemObjID(mapState, *w.ActiveMap.Map),
		X:         x,
		Y:         y,
		ExpiresAt: &expiresAt,
		Dropped:   true,
		ItemState: state.ItemState{
			DefID:      itemID,
			Quantity:   quantity,
			Durability: durability,
		},
	}
	st.ItemState.Validate()

	mapState.MapItems = append(mapState.MapItems, st)
	w.ActiveMap.AddDroppedItem(st)

	logz.Println("DropItemOnGround", "item dropped:", itemID, quantity)
	w.EventBus.Publish(defs.Event{
		Type: pubsub.EventDropItem,
		Data: map[string]any{
			"itemID":    itemID,
			"quantity":  quantity,
			"droppedBy": id.PlayerStateID,
		},
	})
}

func nextRuntimeItemObjID(ms *state.MapState, m tiled.Map) int {
	// TODO: if we get to the point that we want to support spawning tons of items at once, we should probably just track NextObjectID
	// on map state. that way we don't have to iterate over all map items each time.
	// for example, this could cause noticeable lag if we tried to spawn hundreds of items in a single tick. guessing that will never happen though.
	id := m.NextObjectID
	for _, is := range ms.MapItems {
		if is.ID >= id {
			id = is.ID + 1
		}
	}
	return id
}

func (w *World) RemoveItem(itemID id.ItemID, quantity int) {
	itemState := state.ItemState{
		DefID:    itemID,
		Quantity: quantity,
		// TODO: do we need to set durability? maybe it would be better to not pass item state to this function, since we just need an item ID and quantity.
	}
	succ, _ := characterstate.RemoveItemFromInventory(w.Player.CharacterStateRef, itemState, w.Dataman)
	if !succ {
		logz.PanicCtx("RemoveItem", "failed to remove item:", itemID, quantity)
	}
}

func (w *World) ConsumeItem(itemID id.ItemID) {
	itemDef := w.Dataman.ItemDefs.Get(itemID)
	if itemDef.Type != defs.TypeConsumable {
		logz.PanicCtx("ConsumeItem", "item was the wrong type:", itemDef.Type)
	}
	if len(itemDef.ConsumeEffects) == 0 {
		logz.PanicCtx("ConsumeItem", "item had no consume effects", itemID)
	}

	for _, effect := range itemDef.ConsumeEffects {
		w.ApplyEntityEffect(id.PlayerStateID, effect, fmt.Sprintf("item:%s", itemID), itemDef.Name)
	}
}

func (w *World) ApplyEntityEffect(target id.CharacterStateID, effect defs.EntityEffect, sourceID string, sourceName string) {
	var expiry *clock.GameTime = nil
	duration := effect.GetDuration()
	if duration != nil {
		futureTime := w.Clock.GetFutureGameTime(*duration)
		expiry = &futureTime
	}
	effectID := effect.GetID()

	effectState := state.EntityEffectState{
		EffectID:    effectID,
		SourceID:    sourceID,
		SourceName:  sourceName,
		ExpiresAt:   expiry,
		Payload:     effect.GetPayload(),
		Description: effect.Describe(),

		ActiveEffectMods: state.ActiveEffectMods{
			TempSkillMods:    make(map[id.SkillID]int),
			TempAttrMods:     make(map[id.AttributeID]int),
			PersSkillApplied: make(map[id.SkillID]float64),
			PersAttrApplied:  make(map[id.AttributeID]float64),
		},
	}

	// initialize temporary mods - the persistent ones are applied per second elsewhere
	for skillID, mod := range effectState.Payload.TemporaryMod.SkillMods {
		effectState.ActiveEffectMods.TempSkillMods[skillID] += mod
	}
	for attrID, mod := range effectState.Payload.TemporaryMod.AttrMods {
		effectState.ActiveEffectMods.TempAttrMods[attrID] += mod
	}

	charState := w.Dataman.CharacterStates.Get(target)

	// before adding to active effects, enforce stack policy
	add := false
	switch effect.GetStackPolicy() {
	case defs.StackAdd:
		add = true
	case defs.StackKeep:
		if !slices.ContainsFunc(charState.ActiveEffects, func(e *state.EntityEffectState) bool {
			return e.EffectID == effectID
		}) {
			// no existing effect ID match; so add it
			add = true
		}
	case defs.StackRefresh:
		// replace all existing effects of same ID with this one
		charState.ActiveEffects = slices.DeleteFunc(charState.ActiveEffects, func(e *state.EntityEffectState) bool {
			return e.EffectID == effectID
		})
		add = true
	default:
		logz.PanicCtx("ApplyEntityEffect", "unrecognized stack policy:", effect.GetStackPolicy())
	}

	if !add {
		// no effect was updated or added, so this is a no-op
		return
	}

	charState.ActiveEffects = append(charState.ActiveEffects, &effectState)
	w.Dataman.MarkCharacterLevelsDirty(target)

	w.EventBus.Publish(defs.Event{
		Type: pubsub.EventEntityEffectApplied,
		Data: map[string]any{
			"charID":      target,
			"effectID":    effectID,
			"sourceID":    sourceID,
			"sourceName":  sourceName,
			"description": effect.Describe(),
		},
	})
}

func (w *World) GainXP(skillID id.SkillID, xp int) {
	characterstate.AddSkillXP(id.PlayerStateID, skillID, xp, w.Dataman, w.EventBus)
}
