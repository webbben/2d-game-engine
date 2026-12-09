package world

import (
	"fmt"
	"math"
	"slices"
	"sync/atomic"

	"github.com/webbben/2d-game-engine/audio"
	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/combat"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/crashreport"
	"github.com/webbben/2d-game-engine/data/datamanager"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/data/state"
	"github.com/webbben/2d-game-engine/entity"
	"github.com/webbben/2d-game-engine/entity/player"
	"github.com/webbben/2d-game-engine/internal/debug"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/quest"
	"github.com/webbben/2d-game-engine/screen"
	"github.com/webbben/2d-game-engine/ui/overlay"
	"github.com/webbben/2d-game-engine/utils"
	activemap "github.com/webbben/2d-game-engine/world/activeMap"
	"github.com/webbben/2d-game-engine/world/guard"
	"github.com/webbben/2d-game-engine/world/npc"
	"github.com/webbben/2d-game-engine/worldgraph"
)

// The World represents the overall game world (or "universe" as I sometimes call it).
// It has all the important state data about things like which NPCs are where, what their current tasks are, etc.
// It also knows about what is in the current map that the player is in.
type World struct {
	// Screens

	// we just keep this here to pass to the active map. TODO: should we just keep screen ID instead?
	playerMenu screen.Screen

	// Data managers and contexts

	Dataman   *datamanager.DataManager
	Audioman  *audio.AudioManager
	EventBus  *pubsub.EventBus
	Screenman *screen.ScreenManager
	Questman  *quest.QuestManager
	GameCtx   defs.GameContext

	OverlayManager *overlay.OverlayManager

	// General world information

	Clock *clock.Clock

	WorldGraph *worldgraph.WorldGraph

	// Characters in the World

	Player             *player.Player
	BlockPlayerChanges bool
	NPCs               map[id.CharacterStateID]*npc.NPC

	// simulation

	SimPaused        atomic.Bool // set this as the flag to get the simulation to pause
	SimPauseEffected atomic.Bool // if true, then the sim has successfully paused and is no longer processing NPC simulation updates.

	// time lapse - for things like sleeping or waiting in-game.

	AwaitingTimeLapse atomic.Bool                    // when a time lapse action comes in, set this flag and then wait until sim pause has been effected before doing time lapse.
	TimeLapseTo       atomic.Pointer[clock.GameTime] // the time we should lapse to

	// Map Information

	ActiveMap *activemap.ActiveMap

	// previousMapID is the map the player was in before the current one. Captured in setupNewMap
	// just before the old active map is closed, and carried on EventVisitMap so consumers (dialog
	// moments especially) can react to the transition itself -- "came FROM the forest" is a fact
	// only the event knows. Not saved; after a load it is simply empty until the next transition.
	previousMapID id.MapID

	// tracks which NPCs are in which maps; this is what is checked to determine if an NPC should show up in an ActiveMap or not.
	MapOccupancy map[id.MapID][]id.CharacterStateID

	// Ongoing fights. See combat.go. A slice with a linear scan, since simultaneous fights should be
	// rare and the alternative (a membership index) would be a second copy of the same fact.
	combatSessions   []*combat.CombatSession
	combatSessionSeq uint64

	// Manages guard systems in the world
	GuardSystemManager *guard.Manager
}

type NewWorldParams struct {
	AssignGuardPosts bool
}

// NewWorld returns a World that is ready to run. Assumes that all data definitions and player state has already been loaded/created.
func NewWorld(
	initTime clock.GameTime,
	dataman *datamanager.DataManager,
	audioman *audio.AudioManager,
	eventBus *pubsub.EventBus,
	screenman *screen.ScreenManager,
	questman *quest.QuestManager,
	gameCtx defs.GameContext,
	playerMenu screen.Screen,
	params NewWorldParams,
) *World {
	w := &World{
		Dataman:            dataman,
		Audioman:           audioman,
		EventBus:           eventBus,
		Screenman:          screenman,
		Questman:           questman,
		GameCtx:            gameCtx,
		playerMenu:         playerMenu, // TODO: this probably doesn't need to be directly recorded here, right? why not use the screen manager?
		OverlayManager:     &overlay.OverlayManager{},
		GuardSystemManager: guard.NewManager(dataman),
	}

	// no need to setup things like lighting or post events; active map doesn't exist yet,
	// and those things are handled at the time of creating the active map.
	w.Clock = clock.NewClock(
		config.HourSpeed,
		initTime.Hour,
		initTime.Minute,
		initTime.Season,
		initTime.DayOfSeason,
		initTime.Year,
		config.DaysInSeason,
	)

	// Let the crash reporter dump the active map's state alongside any crash report. Registered here rather
	// than in the active map package because this is the only place that holds the current map, and it also
	// covers the crash-reporting code without crashreport having to know what a map is.
	//
	// A nil map is normal, not an error: the main menu, loading screens, and the moment between maps are all
	// legitimate times for a crash to happen, and there's simply no world state to report.
	//
	// NOTE: w.ActiveMap is an unsynchronized pointer, so a dump triggered from a background goroutine races
	// with map changes. That is acceptable here for the same reason the object list is (see crashdump.go):
	// the game is already crashing, and a wrong-but-readable map is better than no dump. snapshot
	// gathering is itself panic-guarded.
	crashreport.RegisterStateProvider(func() (any, error) {
		if w.ActiveMap == nil {
			return nil, nil
		}
		return w.ActiveMap.BuildCrashStateSnapshot(), nil
	})

	playerEnt := entity.LoadCharacterStateIntoEntity(id.PlayerStateID, w.Dataman, w.Audioman, w.EventBus)
	p := player.NewPlayer(w.Dataman, w.EventBus, playerEnt)
	w.Player = &p

	// this ensures all map states exist, and also effectively that all NPC states exist, since everytime it encounters a bed for an NPC it ensures that NPC's state
	// has been created too.
	// Note: this does NOT handle map generators; those are built as they are found during the world graph building process (below).
	for id, def := range w.Dataman.MapDefs.All() {
		if def.IsMapGenTemplate {
			// don't initialize a map state for template map defs; they aren't directly representing a specific map
			continue
		}
		w.EnsureMapStateExists(id)
	}

	for id, def := range w.Dataman.ShopkeeperDefs.All() {
		if !w.Dataman.ShopkeeperDefs.Exists(id) {
			w.Dataman.ShopkeeperStates.Load(state.NewShopKeeperState(*def))
		}
	}

	// Build world graph and guard posts/systems
	// Note: guard systems will be created as posts of the same system ID are found
	w.BuildWorldGraph()
	if w.WorldGraph == nil {
		panic("world graph was nil")
	}

	w.populateNPCMap()

	if params.AssignGuardPosts {
		w.assignGuardPosts()
	}

	w.startNpcSimulation()

	w.EventBus.SubscribeToWorldEvents("WORLD", w.OnEvent)

	return w
}

func (w *World) populateNPCMap() {
	w.NPCs = make(map[id.CharacterStateID]*npc.NPC)
	w.MapOccupancy = make(map[id.MapID][]id.CharacterStateID)

	for charID, charState := range w.Dataman.CharacterStates.All() {
		if charID == id.PlayerStateID {
			// we don't want to make an NPC for the player
			continue
		}
		if _, exists := w.NPCs[charID]; exists {
			logz.Println("World", charID)
			logz.Panicln("World", "loading NPC, but an existing NPC with the same ID was found...")
		}
		if charState.Temp {
			// don't use temp char states, since those are just for scenarios
			continue
		}

		npcParams := npc.NPCParams{
			CharStateID:             charID,
			SpeechBubbleTileset:     config.SpeechBubbleBox.TilesetSrc,
			SpeechBubbleOriginIndex: config.SpeechBubbleBox.OriginIndex,
			SpeechBubbleFont:        config.SpeechBubbleFont,
			QuestManager:            w.Questman,
			GameDialogContext:       w,
		}
		n := npc.NewNPC(npcParams, w.Dataman, w.Audioman, w.EventBus, w)
		w.NPCs[charID] = n

		currentMap := charState.CurrentMap
		if currentMap == "" {
			logz.Println("World", charID)
			logz.Panicln("World", "charState didn't have a current map")
		}
		w.MapOccupancy[currentMap] = append(w.MapOccupancy[currentMap], charID)
	}
}

func (w *World) assignGuardPosts() {
	w.GuardSystemManager.ResetAllAssignments()

	// map roleIDs to their guard system ID
	guardSystemIDs := make(map[defs.RoleID]id.GuardSystemID)
	for sysID, sys := range w.Dataman.GuardSystemDefs.All() {
		guardSystemIDs[sys.RoleID] = sysID
	}

	for charID, charState := range w.Dataman.CharacterStates.All() {
		if charID == id.PlayerStateID {
			continue
		}
		if charState.Temp {
			// temp (scenario) characters cant be assigned guard posts
			continue
		}

		// check if this character has a role ID associated with a guard system
		for roleID := range charState.Roles {
			sysID, exists := guardSystemIDs[roleID]
			if !exists {
				continue
			}

			gs, exists := w.GuardSystemManager.GetGuardSystem(sysID)
			if !exists {
				logz.Panicln("assignGuardPosts", "guard system not found:", sysID)
			}

			// find nearest open post for this guard system
			openPosts := gs.OpenPosts()
			if len(openPosts) == 0 {
				// there are no posts available for this guard... are there too many guards for this guard system?
				logz.Warnln("assignGuardPosts", "no open posts found:", gs.ID, charID)
				break
			}

			// we calculate by distance from character's bed to the guard post
			bedObj, found := w.WorldGraph.FindObject(charState.HomeMapID, charState.HomeMapBedID)
			if !found {
				logz.Panicln("assignGuardPosts", "bed object not found:", charState.HomeMapID, charState.HomeMapBedID)
			}

			from := worldgraph.MapPoint{
				MapID:  charState.HomeMapID,
				Coords: utils.ConvertPxToTilePos(bedObj.X, bedObj.Y),
			}

			closestDist := math.MaxInt
			var closestPostID id.GuardPostID
			for _, post := range openPosts {
				to := worldgraph.MapPoint{
					MapID:  post.MapID,
					Coords: post.Coords,
				}
				dist, pathFound := w.WorldGraph.GetDistance(from, to)
				if !pathFound {
					logz.Silent("assignGuardPosts", "path not found from guard's bed to guard post:", from, to, charID, sysID)
					continue
				}
				if dist < closestDist {
					closestDist = dist
					closestPostID = post.ID
				}
			}

			// if no post has been found by this point, I guess no path was able to be found from the guard's home to an open post?
			if closestPostID == "" {
				logz.Panicln("assignGuardPosts", "no post found?", sysID, charID, from)
			}
			gs.Assign(charID, closestPostID)
			logz.Println("assignGuardPosts", "guard assigned to post:", sysID, charID, closestPostID)
			break
		}
	}
}

func (w *World) EnterMapAtPosition(mapID id.MapID, x, y float64, doTransition bool) {
	loadFunc := func(ctx defs.GameContext) {
		w.setupNewMap(mapID, 0)
		w.ActiveMap.PlacePlayerAtPosition(w.Player, x, y)
		w.publishVisitMap()

		// only unpause simulation if we aren't in a scenario (simulation doesn't run in scenarios)
		if !w.ActiveMap.InScenario {
			w.SimPaused.Store(false)
		}
	}

	w.SimPaused.Store(true)

	if doTransition {
		w.GameCtx.StartLoadScreen(loadFunc)
	} else {
		loadFunc(w.GameCtx)
	}
}

// EnterMap sets up a map and puts the player in it at the given position. meant for use once player already exists in game state
func (w *World) EnterMap(mapID id.MapID, playerSpawnIndex int, doTransition bool) {
	loadFunc := func(ctx defs.GameContext) {
		logz.Println("EnterMap", "start")
		w.setupNewMap(mapID, playerSpawnIndex)
		w.ActiveMap.PlacePlayerAtSpawnPoint(w.Player, playerSpawnIndex)
		w.publishVisitMap()

		// only unpause simulation if we aren't in a scenario (simulation doesn't run in scenarios)
		if !w.ActiveMap.InScenario {
			w.SimPaused.Store(false)
		}
		logz.Println("EnterMap", "end")
	}

	// pause the simulation while loading
	w.SimPaused.Store(true)

	if doTransition {
		// block player changes so they can't accidentally enter the same map twice
		w.BlockPlayerChanges = true
		w.GameCtx.StartLoadScreen(loadFunc)
	} else {
		loadFunc(w.GameCtx)
	}
}

func (w *World) setupNewMap(mapID id.MapID, followerSpawnIndex int) {
	if !w.SimPaused.Load() {
		logz.Panicln("setupNewMap", "setting up new map, but simulation isn't paused.")
	}
	if !w.SimPauseEffected.Load() {
		logz.Warnln("setupNewMap", "setting up new map, but simulation pause doesn't seem to have taken effect yet")
	}

	debug.StartTimer("setupNewMap")
	logz.Println("WORLD", "setting up map:", mapID)
	if w.ActiveMap != nil {
		// remember where the player just came from before closing the old map; EventVisitMap
		// carries this so moment rules can react to the transition, not just the destination
		w.previousMapID = w.ActiveMap.MapID
		w.CloseMap()
	} else {
		w.previousMapID = ""
	}

	w.ActiveMap = activemap.NewActiveMap(
		w.Dataman,
		w.Audioman,
		w.EventBus,
		w.Screenman,
		w.Questman,
		w.OverlayManager,
		w.GameCtx,
		w,
		mapID,
		w.playerMenu,
		false,
	)

	// Keep the player's CurrentMap in sync. Unlike NPCs, the player is not in MapOccupancy, so nothing
	// else updates this. Followers use it to locate their leader across maps, and it is saved with the
	// character state.
	if w.Player != nil {
		if playerState, ok := w.Dataman.CharacterStates.Lookup(id.PlayerStateID); ok {
			playerState.CurrentMap = mapID
		}
	}

	// initialize day light and send out hour event
	// skip NPC check since that is handled below in the NPC loading functions
	currentTime := w.Clock.GetCurrentGameTime()
	w.OnHourChange(currentTime.Hour, true, true, true)

	// figure out which NPCs should be added to the map
	// check if a scenario should be loaded into the map
	mapState := w.Dataman.MapStates.Get(mapID)
	if len(mapState.QueuedScenarios) > 0 {
		scenarioID := mapState.QueuedScenarios[0]
		mapState.QueuedScenarios = mapState.QueuedScenarios[1:]
		scenarioDef := w.Dataman.ScenarioDefs.Get(scenarioID)
		w.loadScenario(scenarioDef)
	} else {
		w.loadRegularMapNPCs()
		// The player's followers travel with them. This runs after regular NPC loading, so a follower
		// already scheduled into this map is left where it is and simply picks the player up when it
		// next updates.
		w.bringFollowersIntoActiveMap(id.PlayerStateID, mapID, followerSpawnIndex)
	}

	debug.StopTimer("setupNewMap", false)
}

// publishVisitMap announces that the active map is fully assembled: regular NPCs and the player's
// followers are placed, and the player is in the map. This is the event moment rules should
// subscribe to for location-based behavior.
//
// EventVisitMap used to be published at the end of NewActiveMap -- mid construction, before NPCs
// were even added -- and only worked for NPC-level subscribers by accident of the bus deferring
// delivery until after the load sequence. Publishing from here makes the event's contract true at
// the source: the map is finished when it fires.
func (w *World) publishVisitMap() {
	if w.ActiveMap == nil {
		return
	}
	w.EventBus.Publish(defs.Event{
		Type: pubsub.EventVisitMap,
		Data: map[string]any{
			"MapID":          w.ActiveMap.MapID,
			"MapDisplayName": w.ActiveMap.DisplayName,
			// the map the player just left; empty on the very first map load. This is what makes
			// "came FROM map X" expressible in a moment's EventEval -- a fact only the transition
			// itself knows.
			"FromMapID": w.previousMapID,
		},
	})
}

// IsActiveMapScenario reports whether the current map is running a scripted scenario. Followers use
// this to avoid chasing a leader into a scenario map's scripted cast; they wait and rejoin later.
func (w *World) IsActiveMapScenario() bool {
	return w.ActiveMap != nil && w.ActiveMap.InScenario
}

// leaderMap returns the map a leader is currently in. The player is not in MapOccupancy, so while a
// map is loaded the active map is authoritative; otherwise (world startup, saves) fall back to the
// synced CharacterState.
func (w *World) leaderMap(leaderID id.CharacterStateID) (id.MapID, bool) {
	if leaderID == id.PlayerStateID {
		if active := w.GetActiveMapID(); active != "" {
			return active, true
		}
	}
	leaderState, ok := w.Dataman.CharacterStates.Lookup(leaderID)
	if !ok || leaderState.CurrentMap == "" {
		return "", false
	}
	return leaderState.CurrentMap, true
}

// followersOf returns the NPCs whose durable assignment names the given leader.
func (w *World) followersOf(leaderID id.CharacterStateID) []*npc.NPC {
	var followers []*npc.NPC
	for _, n := range w.NPCs {
		if n.CharacterStateRef.LeaderID == leaderID {
			followers = append(followers, n)
		}
	}
	return followers
}

// bringFollowersIntoActiveMap moves a leader's followers into the active map at the given spawn
// point. Followers already in the destination map are skipped: loadRegularMapNPCs loaded them, and
// their current task is already set up. Anyone else is taken out of combat (a fight must not cross
// maps with them) and re-established as a follower in the new map.
func (w *World) bringFollowersIntoActiveMap(leaderID id.CharacterStateID, mapID id.MapID, spawnIndex int) {
	if w.ActiveMap == nil || w.ActiveMap.MapID != mapID {
		logz.Panicln("bringFollowersIntoActiveMap", "active map does not match destination", mapID)
	}

	for _, n := range w.followersOf(leaderID) {
		if n.Entity.IsDead() {
			continue
		}
		if n.CharacterStateRef.CurrentMap == mapID {
			continue
		}
		from := n.CharacterStateRef.CurrentMap
		if from == "" {
			logz.Println("bringFollowersIntoActiveMap", "follower had no current map", n.WhoAmI())
			continue
		}

		w.LeaveCombat(n.ID())
		w.ChangeMapOccupancy(n.ID(), from, mapID, spawnIndex)

		// Recreate the follower task for the new map (a fight may have been current, in which case
		// the assignment is rejected and resumes after the fight through the task-decision loop).
		n.BeginFollowingLeader()
		if n.CurrentTask != nil {
			n.CurrentTask.SetupActiveState()
		}
	}
}

func (w *World) loadRegularMapNPCs() {
	if w.ActiveMap == nil {
		panic("map was nil")
	}
	debug.StartTimer("loadRegularMapNPCs")

	logz.Println("loadRegularMapNPCs", "loading regular NPCs for map:", w.ActiveMap.MapID)

	currentHour := w.Clock.GetCurrentGameTime()
	x0, y0, found := w.ActiveMap.GetSpawnPosition(0)
	if !found {
		logz.Panicln("loadRegularMapNPCs", "failed to find spawn point 0. all maps must have this spawn point index!")
	}
	spawnPoint0 := utils.ConvertPxToTilePos(x0, y0)

	for _, id := range w.MapOccupancy[w.ActiveMap.MapID] {
		// add an NPC to the map for this character, and then call its initial task state setter.
		// we can start by placing each NPC at the main spawn point (index=0).
		// if the initial task starter is successful, it should necessarily be moved somewhere else.
		n := w.NPCs[id]
		w.ActiveMap.AddNPCToMap(n, spawnPoint0)
		if n.CurrentTask == nil {
			n.SetupTaskState(currentHour, nil)
		}
		// We do this separately from SetupTaskState since SetupTaskState is also for initializing NPC tasks for background simulation
		if n.CurrentTask != nil {
			logz.Println("loadRegularMapNPCs", "NPC setting up task active state:", n.CurrentTask.GetID(), n.WhoAmI())
			n.CurrentTask.SetupActiveState()
		} else {
			logz.Warnln("loadRegularMapNPCs", "NPC has no active task:", n.WhoAmI())
		}
	}

	debug.StopTimer("loadRegularMapNPCs", false)
}

// CloseMap handles all work that should be done when an ActiveMap is left by the player.
// All runtime data that could possibly persist between active maps should be reset, to prevent bugs or unexpected behavior.
//
// Especially things like:
//   - event subscriptions for objects, NPCs, or anything else that is tied to this active map (to prevent future possible duplicate subscriptions)
//   - Player, NPC or other entity activity states, like sitting, sleeping, etc. (could affect NPC tasks, for example)
func (w *World) CloseMap() {
	logz.Println("CloseMap", w.ActiveMap.MapID)
	for _, n := range w.ActiveMap.NPCs {
		n.PrepareLeaveActiveMap()
	}
	for _, obj := range w.ActiveMap.Objects {
		obj.Destroy()
	}
	w.ActiveMap.StopBackgroundNPCManager()
	w.ActiveMap = nil
}

// OnHourChange handles any hourly changes that should occur; such as lighting, event publishing, etc.
// postEvent: this exists to suppress the event when we initialize the first time. the main reason being that the quest manager
// won't have its data set yet, and will panic if it receives events beforehand.
func (w *World) OnHourChange(hour int, skipFade, skipNpcCheck, postEvent bool) {
	if hour < 0 || hour > 23 {
		panic("invalid hour")
	}
	currentTime := w.Clock.GetCurrentGameTime()
	if hour != currentTime.Hour {
		logz.Println("OnHourChange", hour, "gameTime hour:", currentTime.Hour)
		logz.Panicln("OnHourChange", "given hour doesn't match actual game time")
	}

	if w.ActiveMap != nil {
		if w.ActiveMap.InScenario {
			logz.Panicln("OnHourChange", "Time is not supposed to pass while in scenarios.")
		}
		w.ActiveMap.OnHourChange(hour, skipFade)

		if !skipNpcCheck {
			// check if NPCs in the map need to change their current task due to their schedule
			for _, n := range w.ActiveMap.NPCs {
				if n == nil {
					panic("npc was nil?")
				}
				n.OnHourChange(hour)
			}
		}
	}

	if postEvent {
		w.EventBus.Publish(defs.Event{
			Type: pubsub.EventTimePass,
			Data: map[string]any{
				"hour":     hour, // we send the hour too, just because that's how we originally did it
				"gameTime": currentTime,
			},
		})
	}
}

func (w *World) SetPlayerName(name string) {
	if w.Player == nil {
		panic("player was nil")
	}
	if w.Player.Entity == nil {
		panic("player entity was nil")
	}
	if w.Player.CharacterStateRef == nil {
		panic("player character state was nil")
	}
	w.Player.CharacterStateRef.DisplayName = name
}

func (w *World) FindWorldPath(from, to id.MapID) (pathToGoal worldgraph.WorldPath, found bool) {
	if w.WorldGraph == nil {
		logz.Panicln("WORLD", "tried to get world path, but world graph was nil!")
	}
	return w.WorldGraph.FindPath(from, to)
}

func (w *World) FindClosestMapType(from id.MapID, mapType defs.MapType) (id.MapID, bool) {
	if w.WorldGraph == nil {
		logz.Panic("worldgraph was nil")
	}
	return w.WorldGraph.FindClosestMapType(from, mapType)
}

func (w *World) ChangeMapOccupancyEvent(charStateID id.CharacterStateID, from, to id.MapID, toSpawn int) {
	w.EventBus.SysChangeMapOccupancy(charStateID, from, to, toSpawn)
}

func (w *World) GetPlayerPosition() model.Coords {
	if w.Player == nil || w.Player.Entity == nil {
		return model.Coords{}
	}
	return w.Player.Entity.TilePos()
}

func (w *World) OnEvent(e defs.Event) {
	switch e.Type {
	case pubsub.SysEventEntityDied:
		charIDData, ok := e.Data["charID"]
		if !ok {
			logz.Panicln("WORLD", "SysEventEntityDied event data was missing charID")
		}
		charID, ok := charIDData.(id.CharacterStateID)
		if !ok {
			logz.Panicln("WORLD", "SysEventEntityDied charID could not be type asserted to CharacterStateID")
		}
		w.handleEntityDeath(charID)
	case sysEventCorpseExpired:
		charIDData, ok := e.Data["charID"].(string)
		if !ok {
			logz.Panicln("WORLD", "corpse expiry charID could not be type asserted to string")
		}
		w.handleCorpseExpired(id.CharacterStateID(charIDData))
	case pubsub.SysEventChangeMapOccupancy:
		if _, ok := e.Data["params"]; ok {
			params, ok := e.Data["params"].(pubsub.SysEventChangeMapOccupancyParams)
			if !ok {
				logz.Println("WORLD", e.Data)
				logz.Panicln("WORLD", "SysEventChangeMapOccupancy: event data couldn't be type asserted to params.")
			}
			w.ChangeMapOccupancy(params.CharacterStateID, params.From, params.To, params.ToSpawn)
		} else {
			logz.Println("WORLD", e.Data)
			logz.Panicln("WORLD", "SysEventChangeMapOccupancy: didn't find params in data.")
		}
	case pubsub.SysScheduledWorldEffect:
		effectType, ok := e.Data["type"]
		if !ok {
			logz.Println("SysScheduledWorldEffect", e.Data)
			logz.Panicln("SysScheduledWorldEffect", "event data was missing effect type.")
		}
		effectData, ok := e.Data["effect"]
		if !ok {
			logz.Println("SysScheduledWorldEffect", e.Data)
			logz.Panicln("SysScheduledWorldEffect", "event data was missing effect.")
		}

		var worldEffect defs.WorldEffect

		switch effectType {
		case "RemoveRoleEffect":
			removeRoleEffect, ok := effectData.(RemoveRoleEffect)
			if !ok {
				logz.Println("SysScheduledWorldEffect", effectType, effectData)
				logz.Panicln("SysScheduledWorldEffect", "effect is supposed to be removeRole, but failed to type assert.")
			}
			worldEffect = removeRoleEffect
		}

		if worldEffect == nil {
			logz.Panicln("SysScheduledWorldEffect", "worldEffect was nil")
		}

		worldEffect.Apply(w)
	case pubsub.SysShowScreen:
		if w.ActiveMap == nil {
			logz.Panicln("SysShowScreen", "received show screen event, but active map is nil!")
		}
		screenID, ok := e.Data["screen_id"].(defs.ScreenID)
		if !ok {
			logz.Println("SysShowScreen", e.Data)
			logz.Panicln("SysShowScreen", "screen_id data not found.")
		}
		screenParams := e.Data["params"]

		scr := w.Screenman.GetScreen(screenID)
		w.ShowMiscScreen(scr, screenParams)
	}
}

// ChangeMapOccupancy handles moving a character from one map to another, including:
//
// 1. update MapOccupancy map (determines which NPCs should load for which maps)
//
// 2. update character state 'currentMap' field
//
// 3. if entering the active map, also places the NPC in at the spawn point
func (w *World) ChangeMapOccupancy(charStateID id.CharacterStateID, from, to id.MapID, toSpawn int) {
	if from == "" {
		panic("from was empty!")
	}
	if to == "" {
		panic("to was empty!")
	}
	if from == to {
		logz.Println("ChangeMapOccupancy", to)
		logz.Panicln("ChangeMapOccupancy", "from and to were the same! whoever called this should've noticed that and handled it")
	}
	if _, exists := w.MapOccupancy[from]; !exists {
		// all from maps should have a map occupancy because, of course, a character is apparently already in that map...
		logz.Println("ChangeMapOccupancy", from)
		logz.Panicln("ChangeMapOccupancy", "MapOccupancy not defined for 'from' map")
	}
	if _, exists := w.MapOccupancy[to]; !exists {
		// it's not actually a problem if the 'to' doesn't exist yet. That could just mean that there are no
		// character beds in this map, so on initialization nobody was ever placed in it initially as their "home" map.
		w.MapOccupancy[to] = make([]id.CharacterStateID, 0)
	}

	logz.Printf("WORLD", "Change map occupancy (%s) %s -> %s", charStateID, from, to)

	found := false
	for i, id := range w.MapOccupancy[from] {
		if id == charStateID {
			fromOccupancy := w.MapOccupancy[from]
			originalLen := len(fromOccupancy)
			fromOccupancy = utils.RemoveIndexUnordered(fromOccupancy, i)
			// do a quick gut check and confirm the length decreased by 1
			if len(fromOccupancy) != originalLen-1 {
				logz.Println("ChangeMapOccupancy", from)
				logz.Panicln("ChangeMapOccupancy", "map occupancy length didn't decrease by 1 after removing character")
			}
			w.MapOccupancy[from] = fromOccupancy
			found = true
			break
		}
	}
	if !found {
		logz.Println("ChangeMapOccupancy", charStateID, "from mapID:", from)
		logz.Panicln("ChangeMapOccupancy", "didn't find character state ID in from map occupancy")
	}

	// ensure ID doesn't already exist in new map (before adding)
	// TODO: if this function ever becomes sufficiently "hot" then we can remove this if it proves to slow things down at all.
	// I don't think it'll be a problem, but maybe it could have some minor impact if maps start having really large numbers of occupants?
	if slices.Contains(w.MapOccupancy[to], charStateID) {
		fmt.Println("from:", w.MapOccupancy[from], "\nto:", w.MapOccupancy[to])
		logz.Println("ChangeMapOccupancy", charStateID, "to mapID:", to)
		logz.Panicln("ChangeMapOccupancy", "charStateID already exists in new map occupancy")
	}

	w.MapOccupancy[to] = append(w.MapOccupancy[to], charStateID)

	// update character state
	charState := w.Dataman.CharacterStates.Get(charStateID)
	charState.CurrentMap = to

	// handle placing at spawn point if NPC is entering active map
	if w.ActiveMap != nil && w.ActiveMap.MapID == to && toSpawn != -1 {
		// if toSpawn is set to -1, then that means the place calling this function doesn't expect the player to be in the map, or at least to have to place the
		// NPC in a specific spot. One reason could be, the game is setting up initial map occupancies for NPC's based on their scheduled task, and later on it will
		// actually run logic to place them at their active locations. Such as during a time lapse.

		// TODO: should we add some extra check to ensure that toSpawn is never "incorrectly" set to -1?
		// Maybe that's the job of the calling code?

		n := w.NPCs[charStateID]
		if n == nil {
			panic("npc was nil")
		}
		x, y, faceDir, found := w.ActiveMap.GetSpawnPointInfo(toSpawn)
		if !found {
			logz.Println("ChangeMapOccupancy", toSpawn)
			logz.Panicln("ChangeMapOccupancy", "spawn point not found")
		}
		startPos := utils.ConvertPxToTilePos(x, y)
		w.ActiveMap.AddNPCToMap(n, startPos)
		if faceDir != 0 {
			n.Entity.SetDirection(faceDir)
		}
	}

	// send event to notify map movement
	w.EventBus.Publish(defs.Event{
		Type: pubsub.EventMapOccupancyChange,
		Data: map[string]any{
			"charStateID": charStateID,
			"to":          to,
			"from":        from,
		},
	})
}

func (w *World) GetActiveMapID() id.MapID {
	if w.ActiveMap == nil {
		return ""
	}
	return w.ActiveMap.MapID
}

func (w *World) getNPC(id id.CharacterStateID) *npc.NPC {
	n, exists := w.NPCs[id]
	if !exists {
		logz.Println("WORLD", id)
		logz.Panicln("WORLD", "NPC not found")
	}
	return n
}

// AddNPCToActiveMap adds an NPC to the current active map. All it does is place the NPC into the map; it doesn't do any task active state setup or anything.
// This is because this function is used to allow NPCs to enter the map that the player is already in - so it's like they're walking into the map from the doorway.
func (w *World) AddNPCToActiveMap(charStateID id.CharacterStateID, spawnIndex int) {
	n := w.getNPC(charStateID)
	x, y, faceDir, found := w.ActiveMap.GetSpawnPointInfo(spawnIndex)
	if !found {
		logz.Println("AddNPCToActiveMap", spawnIndex, "mapID:", w.ActiveMap.MapID)
		logz.Panicln("AddNPCToActiveMap", "given spawn index doesn't exist in active map")
	}
	spawnPos := utils.ConvertPxToTilePos(x, y)

	w.ActiveMap.AddNPCToMap(n, spawnPos)
	if faceDir != 0 {
		n.Entity.SetDirection(faceDir)
	}
}

func (w *World) TogglePlayerMenu() {
	if w.playerMenu == nil {
		panic("player menu was nil")
	}
	w.ActiveMap.TogglePlayerMenu()
}

func (w *World) ShowMiscScreen(scr screen.Screen, params any) {
	if scr == nil {
		logz.Panic("screen was nil!")
	}
	w.ActiveMap.ShowMiscScreen(scr, params)
}

func (w *World) GetAssignedGuardPost(charID id.CharacterStateID) (guard.Post, bool) {
	return w.GuardSystemManager.GetAssignedPost(charID)
}
