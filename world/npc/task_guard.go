package npc

import (
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/utils"
	"github.com/webbben/2d-game-engine/world/guard"
)

type GuardTask struct {
	TaskBase

	post    guard.Post
	hasPost bool
	atPost  bool
}

var _ Task = (*GuardTask)(nil)

func NewGuardTask(owner *NPC, def defs.TaskDef) *GuardTask {
	utils.PanicAssert(def.TaskID == TaskGuard, "def had wrong task ID")

	return &GuardTask{
		TaskBase: NewTaskBase(
			def,
			"Guard",
			"NPC goes to their assigned guard post and stands watch",
			owner,
		),
	}
}

func init() {
	registerTask(TaskGuard, taskMeta{
		build: func(def defs.TaskDef, owner *NPC) Task {
			return NewGuardTask(owner, def)
		},
	})
}

func (t *GuardTask) resolvePost() {
	if t.hasPost {
		return
	}

	post, ok := t.Owner.WorldCtx.GetAssignedGuardPost(t.Owner.CharacterStateRef.ID)
	if !ok {
		// for now, we will panic. But maybe there should be different behavior in the future for guards who don't have a specific post.
		logz.PanicCtx("GuardTask", "guard had no post", t.Owner.WhoAmI())
	}

	t.post = post
	t.hasPost = true
}

func (t *GuardTask) ResolveStartMap(anchor id.MapID) id.MapID {
	t.resolvePost()
	return t.post.MapID
}

func (t *GuardTask) Update() {
	if t.IsDone() {
		return
	}
	t.Status = TaskInProg

	t.resolvePost()

	if !t.RouteToMap(t.post.MapID, false) {
		return
	}

	if t.atPost {
		// already at the post; nothing to do
		return
	}

	if t.Owner.Entity.TilePos().Equals(t.post.Coords) {
		t.arriveAtPost()
		return
	}

	// in the guard post's map, but not at the right position yet. walk to the guard post.
	if !t.HasChild() {
		t.RunChild(NewGotoTask(
			GotoTaskParams{
				TileX: t.post.Coords.X,
				TileY: t.post.Coords.Y,
			},
			t.Owner,
			defs.TaskDef{
				TaskID:   TaskGoto,
				Priority: t.GetPriority(),
			},
		))
	}

	if !t.ChildDone() {
		t.TaskBase.Update()
		return
	}

	result := t.ChildResult()
	t.EndChild()

	if result.Status != ResultSuccess {
		logz.Warnln(
			"GuardTask",
			"failed to reach guard post",
			t.Owner.WhoAmI(),
			t.post.MapID,
			t.post.Coords,
			result.Reason,
		)
	}
}

func (t *GuardTask) arriveAtPost() {
	utils.PanicAssert(t.Owner.CharacterStateRef.CurrentMap == t.post.MapID, "guard is not at his guard post map")
	t.atPost = true
	t.Owner.Entity.SetDirection(t.post.Facing)
}

func (t *GuardTask) SetupActiveState() {
	t.resolvePost()

	if t.Owner.CharacterStateRef.CurrentMap != t.post.MapID {
		t.RouteToMapSetupActiveState(t.post.MapID)
		return
	}

	t.EndChild()

	pos, ok := t.Owner.getNearestOpenTile(t.post.Coords, 3, false)
	if !ok {
		logz.PanicCtx(
			"GuardTask",
			"no open tile near guard post",
			t.Owner.WhoAmI(),
			t.post.Coords,
		)
	}

	t.Owner.Entity.SetPosition(pos)
	t.Owner.Entity.SetDirection(t.post.Facing)
	t.atPost = true
}

func (t *GuardTask) SimulationUpdate() {
	if t.IsDone() {
		return
	}
	t.resolvePost()
	t.RouteToMap(t.post.MapID, true)
}

func (t *GuardTask) BackgroundAssist() {
	t.TaskBase.BackgroundAssist()
}

func (t *GuardTask) DisableDefaultSpeechBubbles() bool {
	return true
}
