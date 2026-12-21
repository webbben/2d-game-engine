package npc

import (
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/logz"
)

const (
	// SightDist is the distance that NPCs can see (in Tiles, not logical pixels)
	SightDist float64 = 8

	// SightBlockFactor is applied to visibility when line of sight is blocked.
	SightBlockFactor float64 = 0
)

type debug struct {
	lastDebugPrint time.Time
}

func (n *NPC) Draw(screen *ebiten.Image, offsetX, offsetY float64) {
	if n.Entity == nil {
		panic("tried to draw NPC that doesn't have an entity!")
	}
	if n.ActiveMapCtx == nil {
		logz.PanicCtx("NPC", "active map ctx is nil", n.WhoAmI())
	}
	n.Entity.Draw(screen, n.ActiveMapCtx.GetOverlayManager(), offsetX, offsetY)
}

func (n *NPC) Update() {
	// if time.Since(n.debug.lastDebugPrint) > 10*time.Second {
	// 	n.debug.lastDebugPrint = time.Now()
	// 	logz.Println(string(n.ID()), "== DEBUG PRINT ==")
	// 	logz.Println(string(n.ID()), "IsActive:", n.IsActive())
	// 	if n.CurrentTask != nil {
	// 		logz.Println(string(n.ID()), "Current Task:", n.CurrentTask.GetName())
	// 		logz.Println(string(n.ID()), "Status:", n.CurrentTask.GetStatus())
	// 	}
	// }

	n.npcUpdates()
	n.Entity.Update()
}

func (mgmt *TaskMGMT) Update(n *NPC) {
	// NOTE: as of now, this function doesn't really do anything besides check for next tasks and/or run the next scheduled task.

	current := mgmt.getCurrentTask()

	// A live task outranks a queued celebration. That is usually the swing that felled the last enemy
	// still resolving itself, and cutting across it would strand the attack -- so waiting is all this
	// does. The celebration gets picked up on a later tick, once the task reports done.
	if current != nil && !current.IsDone() {
		return
	}

	var owner *NPC
	if current != nil {
		owner = current.GetOwner()

		// 1. an explicitly chained task (e.g. from a quest) runs before anything else.
		if nextTask := current.GetNextTaskDef(); nextTask != nil {
			mgmt.RunTask(*nextTask, owner)
			return
		}
	}

	// 2. a victory celebration earned by the fight that just ended. This sits below the chained task
	// above, so quest scripting still wins over it, and above the schedule below, so the fight's
	// winners don't walk off to work before they've had their moment.
	if n.hasPendingVictoryCelebration() {
		if !n.victoryCelebrationReady() {
			// Waiting out this npc's stagger. It stands where it is until the celebration is due.
			return
		}
		n.clearVictoryCelebration()
		mgmt.RunTask(defs.TaskDef{
			TaskID:   TaskCelebrate,
			Priority: Emergency,
		}, n)
		return
	}

	// 3. a follower re-asserts its follow task before the schedule: this is what resumes following
	//    after a fight/flee/surrender/celebration preempts it, and it keeps the schedule from walking
	//    a recruited NPC off to work. The durable assignment lives on CharacterState.LeaderID. This
	//    also recovers a follower that was left taskless by a rebuild which could not resolve the
	//    leader's map yet.
	if n.CharacterStateRef.LeaderID != "" {
		n.BeginFollowingLeader()
		return
	}

	if current == nil {
		// Nothing to chain into, no celebration owed, no follower assignment, and no task that just
		// finished. A taskless npc stays taskless until something assigns one.
		return
	}

	// 4. otherwise, decide what to do next. Everyone else returns to the hourly schedule, or resumes a
	//    task that was preempted earlier. The hourly schedule wins; a preempted task is only resumed
	//    for NPCs that have no scheduled task for this hour.
	hour := n.WorldCtx.GetCurrentGameTime().Hour()
	if taskDef, ok := mgmt.Schedule.Hourly[hour]; ok && taskDef.TaskID != "" {
		mgmt.clearInterruptedTask()
		mgmt.RunTask(taskDef, owner)
		return
	}
	if taskDef := mgmt.takeInterruptedTask(); taskDef != nil {
		mgmt.RunTask(*taskDef, owner)
		return
	}

	// 4. nothing to chain, schedule, or resume: just clear the task (do nothing).
	mgmt.clearTask()
}

// OnHourChange handles NPC updates that should occur on hour change. mainly consideration about if scheduled tasks should run.
func (n *NPC) OnHourChange(hour int) {
	// A corpse stays dead; don't put it back to work on the hour.
	if n.Entity.IsDead() {
		return
	}
	// A follower's schedule is suspended while they follow someone. The follower task survives the
	// hour boundary, exactly like it survives task preemption and time lapse.
	if n.CharacterStateRef.LeaderID != "" {
		return
	}
	nextHourTask := n.Schedule.Hourly[hour]
	if n.CurrentTask == nil || !n.CurrentTask.GetDef().Equals(nextHourTask) {
		logz.Println("OnHourChange", "NPC is changing scheduled task.", n.WhoAmI())
		n.RunScheduleTask(hour, n)
	}
}

func (mgmt *TaskMGMT) RunScheduleTask(hour int, n *NPC) {
	mgmt.clearTask()

	taskDef := mgmt.Schedule.Hourly[hour]

	mgmt.RunTask(taskDef, n)
}

// RunTask is where a task is run for an NPC. These are "top level" tasks that define a fully fleshed chain of logic.
//
// Still considering if we should allow "sub tasks" to be run here.
// On one hand, it's good to only do tasks that are designed to be flexible and have fallback behavior.
// On the other hand, some quests or scenarios might make use of assigning smaller tasks one at a time to get a sequence of behaviors.
// Like how the prison ship scenario goes, where a guard is assigned the Goto task, startdialog task, and goto tasks as a series of chained tasks.
func (mgmt *TaskMGMT) RunTask(taskDef defs.TaskDef, n *NPC) {
	if taskDef.TaskID == TaskDoNothing {
		// do nothing tasks are just a way for the schedule to tell an NPC to... do nothing. be frozen in one spot.
		// Decision: keep the nil shortcut rather than a hollow "do nothing" task. A nil current task naturally
		// falls through to the decision loop (schedule/resume/interrupted) each tick, which is exactly the
		// "frozen" behavior the schedule wants, with no extra task type to maintain.
		mgmt.clearTask()
		return
	}

	mgmt.switchTask(mgmt.buildTask(taskDef, n))
}

// buildTask constructs a task from its def via the registry, without running it. This lets callers that need the
// built task's start map (e.g. NPC placement in initializeNpcWorldState) build once, resolve, place, and then run
// the same task. RunTask is builtTask + switchTask.
func (mgmt *TaskMGMT) buildTask(taskDef defs.TaskDef, n *NPC) Task {
	if taskDef.TaskID == "" {
		panic("taskID was empty. if this is a 'do nothing' task, use the task ID for that.")
	}

	meta, ok := taskRegistry[taskDef.TaskID]
	if !ok {
		logz.Println("TaskMGMT", taskDef.TaskID)
		logz.Panicln("TaskMGMT", "unknown task ID (not registered, or a child-only task like ROUTE/FOLLOW/ACTIVATE_OBJECT)")
	}
	t := meta.build(taskDef, n)

	if t.GetOwner() == nil {
		logz.Panicln("SetTask", "task owner was empty; it should've been set in the task creation function")
	}
	return t
}

// switchTask makes t the NPC's current task, ending any task currently in progress.
//
// This is the single place task switching happens. It holds taskStateMu for the whole transition
// (priority comparison, finishing the old task, starting the new one, and the pointer swap), so
// the background jobs goroutine can never observe a torn switch or a half-started/finished task.
//
// Concurrency contract:
//   - The main game loop is the only writer of CurrentTask, interruptedTask, task Status/Result,
//     and all NPC/entity/character state.
//   - The background jobs goroutine's only entry points into task state are GetCurrentTaskForBgAssist
//     (an RLock-protected pointer read) and Task.BackgroundAssist. BackgroundAssist may read only
//     atomic slots (TaskBase.child, FollowTask.pathRequest/pathResult) and must never read or write
//     task Status/Result or NPC/entity state; anything else that crosses threads should use an atomic
//     mailbox in the FollowTask style.
//   - Known residual reads (pre-existing, not part of this pass): a few bg assists still read
//     main-owned fields directly, e.g. RouteTask.pathCalculated / CharacterStateRef.CurrentMap
//     (RouteTask/SleepTask bg assist) and ActivateObjectTask's set-once gotoTask pointer. These are
//     set-once or single-header reads that don't tear in practice; proper hardening of character-state
//     access belongs to a follow-up pass.
//
// Lock discipline for task callbacks:
//   - The Finish() and Start() calls below run while taskStateMu is write-locked, so neither may call
//     anything that acquires taskStateMu. StartDialogTask.Start() once did, via
//     GetGreeting -> IsNPCOfferingSurrender -> getCurrentTask, and deadlocked the whole game loop.
//   - Main-loop task introspection therefore goes through getCurrentTask(), which is unlocked.
//   - The single exception is GetCurrentTaskForBgAssist(), the only accessor that takes the read lock.
//     It exists for the background jobs goroutine, and no task's Start()/Finish() may call it.
//
// Returns true if the switch happened; false if the current task has a higher priority and the
// new task was rejected.
func (mgmt *TaskMGMT) switchTask(t Task) bool {
	mgmt.taskStateMu.Lock()
	defer mgmt.taskStateMu.Unlock()

	if mgmt.CurrentTask != nil && !mgmt.CurrentTask.IsDone() {
		currentTaskPriority := mgmt.CurrentTask.GetPriority()
		if currentTaskPriority > t.GetPriority() {
			// can't override current task; it has higher priority
			logz.Warnln("TaskMGMT", "unable to run task; existing task has higher priority. existing task:", mgmt.CurrentTask.GetID(), "task to run:", t.GetID())
			return false
		}
		prevDef := mgmt.CurrentTask.GetDef()
		// The follower task is a projection of CharacterState.LeaderID, not a task to resume. If it
		// were recorded here, dismissing a follower on an hour with no schedule could fall through to
		// "resume the preempted task" and start following again. It is always re-derived from the
		// durable assignment instead.
		if prevDef.TaskID != TaskFollower {
			mgmt.interruptedTask = &prevDef
		}
		mgmt.CurrentTask.Finish(TaskResult{Status: ResultAborted, Reason: "preempted by " + string(t.GetID())})
	}

	t.Start()
	mgmt.CurrentTask = t
	logz.Println(string(t.GetOwner().ID()), "setting task:", t.GetID())
	return true
}

// getCurrentTask returns the current task pointer, or nil.
//
// Deliberately unlocked. The main game loop is the only writer of CurrentTask, and it writes under the
// write lock, so a main-loop read needs no lock of its own. That is not just an optimisation: switchTask
// holds taskStateMu write-locked while it calls Start() and Finish() on tasks, and StartDialogTask.Start()
// reaches this accessor through GetGreeting -> IsNPCOfferingSurrender. sync.RWMutex is not reentrant, so
// taking RLock here from a task callback would be a re-entrant acquire on a mutex the same goroutine
// already write-locks, which deadlocks the whole game loop with no panic (other goroutines stay alive,
// so the runtime deadlock detector never fires).
//
// MAIN-LOOP ONLY. The background jobs goroutine must use GetCurrentTaskForBgAssist instead, which is the
// one accessor that does take the read lock.
func (mgmt *TaskMGMT) getCurrentTask() Task {
	return mgmt.CurrentTask
}

// TryGetCurrentTaskForDump is getCurrentTask without the blocking read lock, for use by a crash dump.
//
// A dump can run on a goroutine that is already unwinding from a panic, and a panic escaping clearTask()
// leaves taskStateMu write-locked forever (that function unlocks on the normal path only, not via defer).
// A blocking RLock on that mutex would hang the process instead of reporting the crash, so this gives up
// immediately and reports failure instead.
//
// The bool reports whether the lock was acquired, not whether there is a current task: a nil Task with ok
// true means the NPC is simply between tasks.
func (mgmt *TaskMGMT) TryGetCurrentTaskForDump() (Task, bool) {
	if !mgmt.taskStateMu.TryLock() {
		return nil, false
	}
	defer mgmt.taskStateMu.Unlock()
	return mgmt.CurrentTask, true
}

// clearTask nils out the current task. Main-loop only.
//
// Like switchTask, the Finish() call below runs while taskStateMu is write-locked, so a task's Finish()
// must not acquire taskStateMu (see the lock discipline note on switchTask).
func (mgmt *TaskMGMT) clearTask() {
	mgmt.taskStateMu.Lock()
	defer mgmt.taskStateMu.Unlock()

	// first, do finish cleanup for current task so nothing leaks
	if mgmt.CurrentTask != nil && !mgmt.CurrentTask.IsDone() {
		mgmt.CurrentTask.Finish(TaskResult{
			Status: ResultAborted,
			Reason: "task cleared",
		})
	}

	mgmt.CurrentTask = nil
}

// clearInterruptedTask clears any recorded preempted-task def. Main-loop only.
func (mgmt *TaskMGMT) clearInterruptedTask() {
	mgmt.taskStateMu.Lock()
	mgmt.interruptedTask = nil
	mgmt.taskStateMu.Unlock()
}

// takeInterruptedTask atomically returns and clears the recorded preempted-task def (if any).
// Main-loop only.
func (mgmt *TaskMGMT) takeInterruptedTask() *defs.TaskDef {
	mgmt.taskStateMu.Lock()
	defer mgmt.taskStateMu.Unlock()
	taskDef := mgmt.interruptedTask
	mgmt.interruptedTask = nil
	return taskDef
}

// Updates related to NPC behavior or tasks
func (n *NPC) npcUpdates() {
	// A corpse doesn't act. Without this the decision loop below keeps handing a dead NPC whatever its
	// schedule says, and its old task would keep running to completion -- which is how dead NPCs end up
	// wandering around a map. Death cleanup (see World.handleEntityDeath) clears the current task, and
	// this stops anything being assigned to take its place.
	if n.Entity.IsDead() {
		return
	}

	if time.Until(n.waitUntil) > 0 {
		return
	}
	if n.waitUntilDoneMoving {
		if n.Entity.IsMoving() {
			return
		}
		n.waitUntilDoneMoving = false
	}

	n.updateVisibility()

	// if there is no task, or if the task allows it, do default speech bubble behavior
	if n.CurrentTask == nil || !n.CurrentTask.DisableAmbientInteractions() {
		if n.initialPlayerSightingThisTick {
			n.initialPlayerSightingSpeechBubble()
		} else {
			// TODO: add logic here if we want to show "sees player again" speech bubble
		}
	}

	// moments: drain pending Required moments (or time out a stalled flavor walk-up)
	n.updateMomentRuntime()

	n.TaskMGMT.Update(n)

	if n.IsActive() {
		if n.CurrentTask == nil {
			panic("NPC is marked as active, but there is no current task set")
		}

		n.HandleTaskUpdate()

		if n.ActiveMapCtx == nil || !n.inActiveMap() {
			// NPC may have just left the active map this tick
			return
		}

		// Watch for NPCs competing for the same next waypoint. Detection only -- nothing acts on it
		// yet. Runs after the task update so the entity's movement reflects this tick's decisions.
		n.logContestedClaim()
	}
}
