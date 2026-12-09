package npc

import (
	"fmt"

	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/logz"
)

// FollowerTask is the durable "this character follows somebody" behavior. The durable fact is
// CharacterState.LeaderID; this task is a projection of it that every recovery path can rebuild
// (see the follower hooks in TaskMGMT.Update, OnHourChange, and World.initializeNpcWorldState).
//
// In the leader's map it delegates to the existing child-only FollowTask, inheriting its
// pathfinding, waypoint contention, and closed-gate handling. In another map it routes there with
// RouteTask, so it also works while the follower is being simulated in the background.
type FollowerTask struct {
	TaskBase

	LeaderID id.CharacterStateID

	// Distance is how many tiles behind the leader to stand: 0 means the tile directly behind
	// (FollowTask's own convention). See FollowTask for details.
	Distance int
}

type FollowerTaskParams struct {
	LeaderID id.CharacterStateID
	Distance int
}

var _ Task = (*FollowerTask)(nil)

func NewFollowerTask(leaderID id.CharacterStateID, distance int, owner *NPC, def defs.TaskDef) *FollowerTask {
	if leaderID == "" {
		panic("leader ID was empty")
	}
	if owner == nil {
		panic("owner was nil")
	}
	if owner.ID() == leaderID {
		panic("a character cannot follow themselves")
	}
	if def.TaskID != TaskFollower {
		logz.Panicln("NewFollowerTask", "task def has wrong ID", string(def.TaskID))
	}
	if distance < 0 {
		panic("follow distance was negative")
	}

	return &FollowerTask{
		TaskBase: NewTaskBase(def, "Follower", "Follow a leader and travel with them", owner),
		LeaderID: leaderID,
		Distance: distance,
	}
}

func init() {
	registerTask(TaskFollower, taskMeta{
		build: func(def defs.TaskDef, owner *NPC) Task {
			params, ok := def.Params.(FollowerTaskParams)
			if !ok {
				logz.Println("FollowerTask", def.Params)
				logz.Panicln("FollowerTask", "tried to run a follower task, but the params could not be converted into FollowerTaskParams")
			}
			// The def is passed through whole so Params survive into TaskBase and therefore into any
			// preemption record (the FollowerTask must still be rebuildable after a fight preempts it).
			return NewFollowerTask(params.LeaderID, params.Distance, owner, def)
		},
		validateParams: func(def defs.TaskDef) error {
			params, ok := def.Params.(FollowerTaskParams)
			if !ok {
				return fmt.Errorf("FollowerTask params must be FollowerTaskParams, got %T", def.Params)
			}
			if params.LeaderID == "" {
				return fmt.Errorf("FollowerTask params has an empty LeaderID")
			}
			if params.Distance < 0 {
				return fmt.Errorf("FollowerTask params has a negative Distance")
			}
			return nil
		},
	})
}

func (t *FollowerTask) Start() {
	if t.Owner == nil {
		panic("no owner set")
	}
	if t.LeaderID == "" {
		panic("no leader set")
	}
	t.Status = TaskInProg
}

func (t *FollowerTask) Update() {
	t.Status = TaskInProg

	if !t.assignmentStillCurrent() {
		return
	}

	leaderMap, ok := t.leaderMap()
	if !ok {
		// The leader exists but has no current map (usually mid-initialization). Wait a tick; the
		// recovery hooks will re-derive this task once placement is settled.
		return
	}

	if t.Owner.CharacterStateRef.CurrentMap != leaderMap {
		// Do not chase a leader into a scenario map. Scenario casts are scripted, and the follower
		// waits for the player to come back out. Recovery happens naturally on the next map change.
		if t.LeaderID == id.PlayerStateID && t.Owner.WorldCtx.IsActiveMapScenario() {
			return
		}

		// Route on foot. SimulationUpdate is used when this follower is itself outside the active
		// map; Update is correct when it is in the active map and the leader is elsewhere.
		if !t.routeToLeader(leaderMap, !t.InActiveMap()) {
			return
		}
	}

	if !t.InActiveMap() {
		// Same map, but both are outside the active map. There is nothing to simulate within a
		// background map; the two are already co-located for simulation purposes. Active-map
		// persistence is re-established by SetupActiveState when the player enters the map.
		if t.HasChild() {
			t.EndChild()
		}
		return
	}

	t.ensureFollowChild()
	if t.IsDone() {
		return
	}
	t.TaskBase.Update()
}

func (t *FollowerTask) SimulationUpdate() {
	// Background simulation only drives routing and waiting. Active-map following is owned by the
	// main loop: once the follower reaches the active map it is added to that map and its Update
	// runs there instead. This keeps entity/path state off the simulation goroutine.
	t.Status = TaskInProg

	if !t.assignmentStillCurrent() {
		return
	}

	leaderMap, ok := t.leaderMap()
	if !ok || t.Owner.CharacterStateRef.CurrentMap == leaderMap {
		// Leader has no map yet, or both characters are in the same background map. There is
		// nothing to simulate within a background map; active-map persistence is re-established by
		// SetupActiveState when the player enters the map.
		if t.HasChild() {
			t.EndChild()
		}
		return
	}

	// Do not chase a leader into a scenario map. Scenario casts are scripted, and the follower waits
	// for the player to come back out. Recovery happens on the next map change.
	if t.LeaderID == id.PlayerStateID && t.Owner.WorldCtx.IsActiveMapScenario() {
		return
	}

	t.routeToLeader(leaderMap, true)
}

func (t *FollowerTask) SetupActiveState() {
	// Called when the NPC has just been added to the active map.
	if t.Owner.CharacterStateRef.LeaderID != t.LeaderID {
		return
	}
	leaderMap, ok := t.leaderMap()
	if !ok {
		return
	}
	if t.Owner.CharacterStateRef.CurrentMap != leaderMap {
		// Still routing; the route child owns the active-map state.
		t.TaskBase.SetupActiveState()
		return
	}
	if !t.InActiveMap() {
		return
	}

	t.ensureFollowChild()
	if t.IsDone() {
		return
	}
	// FollowTask has no active-map state of its own; this is a harmless no-op that keeps the
	// composite setup path consistent.
	t.TaskBase.SetupActiveState()
}

func (t *FollowerTask) DisableAmbientInteractions() bool {
	// Followers are the flagship users of dialog moments: the whole point of following someone is
	// being able to speak up while doing it (farewells, tavern offers, and the like). So this task
	// allows ambient interactions; the once-per-map greeting bubble it also re-enables is harmless
	// (and arguably fitting) since a follower is always near the player anyway.
	//
	// Emergency tasks (fight/flee) still suppress moments via their own overrides, and Required
	// moments override every soft gate regardless.
	return false
}

// assignmentStillCurrent reports whether this task still matches the durable LeaderID and whether
// the leader is still alive. It finishes the task (and clears the assignment when the leader is
// gone) rather than leaving a stale follower task running.
func (t *FollowerTask) assignmentStillCurrent() bool {
	if t.Owner.CharacterStateRef.LeaderID != t.LeaderID {
		t.Finish(TaskResult{Status: ResultAborted, Reason: "follow assignment changed or ended"})
		return false
	}

	leaderState, ok := t.Owner.dataman.CharacterStates.Lookup(t.LeaderID)
	if !ok || leaderState.Dead {
		logz.Println("FollowerTask", "leader is dead or gone; ending follow", t.Owner.WhoAmI(), "leader:", t.LeaderID)
		t.Owner.CharacterStateRef.LeaderID = ""
		t.Finish(TaskResult{Status: ResultAborted, Reason: "leader is dead or gone"})
		return false
	}

	return true
}

func (t *FollowerTask) leaderMap() (id.MapID, bool) {
	leaderState, ok := t.Owner.dataman.CharacterStates.Lookup(t.LeaderID)
	if !ok {
		return "", false
	}

	// The player is not in MapOccupancy, so while a map is loaded the active map is authoritative.
	// Before the first map loads (world startup/saves), fall back to the synced CharacterState.
	if t.LeaderID == id.PlayerStateID {
		if active := t.Owner.WorldCtx.GetActiveMapID(); active != "" {
			return active, true
		}
	}

	if leaderState.CurrentMap == "" {
		return "", false
	}
	return leaderState.CurrentMap, true
}

// routeToLeader drives the route child toward the leader's current map. A route is only valid while it
// points at that map: if the leader moved, or if a follow child is still set from when both were in
// the same map, it is ended first so RouteToMap can create a fresh RouteTask. Without this, RouteToMap
// would keep updating the stale child and could panic when it finishes at a map the leader has left,
// and a leftover FollowTask child would stop a route from ever being created.
func (t *FollowerTask) routeToLeader(leaderMap id.MapID, simulation bool) bool {
	if child := t.loadChild(); child != nil && !child.IsDone() {
		route, isRoute := child.(*RouteTask)
		if !isRoute || route.DestinationMapID != leaderMap {
			t.EndChild()
		}
	}
	return t.RouteToMap(leaderMap, simulation)
}

// ensureFollowChild makes the FollowTask child match the leader entity. It is idempotent: the child
// is reused while it is still pointed at the same leader.
//
// A nil entity here is not an error. The caller has already established that the leader is alive and
// in this follower's map, so nil means the active map is still being loaded (loadRegularMapNPCs runs
// before the player is placed). Waiting a tick is correct; the assignment is only dropped once the
// leader is actually dead or gone, which assignmentStillCurrent decides.
func (t *FollowerTask) ensureFollowChild() {
	leaderEntity := t.Owner.WorldCtx.EntityFor(t.LeaderID)
	if leaderEntity == nil {
		return
	}

	if child := t.loadChild(); child != nil {
		if follow, ok := child.(*FollowTask); ok && !child.IsDone() && follow.targetEntity == leaderEntity {
			return
		}
		t.EndChild()
	}

	t.RunChild(NewFollowTask(leaderEntity, t.Distance, t.Owner, t.GetPriority(), nil))
}
