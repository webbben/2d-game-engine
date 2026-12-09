package npc

import (
	"fmt"

	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/pubsub"
)

type StartDialogTask struct {
	TaskBase
	dialogProfileID defs.DialogProfileID
	openingResponse *defs.DialogResponse
	started         bool
	subID           string
}

type StartDialogTaskParams struct {
	ProfileID defs.DialogProfileID // the profile the dialog belongs to; required even for ad-hoc openings
	// OpeningResponse, when set, is the response the dialog opens with instead of the profile's
	// greeting. This is how dialog moments start a conversation at a specific authored line.
	OpeningResponse *defs.DialogResponse
}

func NewStartDialogTask(params StartDialogTaskParams, owner *NPC, def defs.TaskDef) *StartDialogTask {
	if params.ProfileID == "" {
		logz.Panicln("NewStartDialogTask", "profileID was empty!")
	}
	if def.TaskID != TaskStartDialog {
		panic("task def has wrong ID")
	}

	return &StartDialogTask{
		TaskBase:        NewTaskBase(def, "Start dialog", "Start dialog with the player", owner),
		dialogProfileID: params.ProfileID,
		openingResponse: params.OpeningResponse,
	}
}

func init() {
	registerTask(TaskStartDialog, taskMeta{
		build: func(def defs.TaskDef, owner *NPC) Task {
			params, ok := def.Params.(StartDialogTaskParams)
			if !ok {
				logz.Println("StartDialogTask", def.Params)
				logz.Panicln("StartDialogTask", "tried to run a start-dialog task, but the params could not be converted into StartDialogTaskParams. make sure you are using the right struct")
			}
			return NewStartDialogTask(params, owner, def)
		},
		validateParams: func(def defs.TaskDef) error {
			params, ok := def.Params.(StartDialogTaskParams)
			if !ok {
				return fmt.Errorf("StartDialogTask params must be StartDialogTaskParams, got %T", def.Params)
			}
			if params.ProfileID == "" {
				return fmt.Errorf("StartDialogTask params had no profileID set")
			}
			return nil
		},
	})
}

// Start launches the dialog and subscribes to its end event. It's called by the task manager when this task becomes current.
func (t *StartDialogTask) Start() {
	if t.started {
		panic("StartDialogTask was started twice")
	}
	if t.dialogProfileID != "" {
		if t.openingResponse != nil {
			t.Owner.ActiveMapCtx.StartDialogWithResponse(t.dialogProfileID, t.Owner.ID(), t.openingResponse)
		} else {
			t.Owner.ActiveMapCtx.StartDialog(t.dialogProfileID, t.Owner.ID())
		}
	} else {
		logz.Panicln("StartDialogTask", "no dialog profile ID set")
	}
	t.started = true
	t.subID = fmt.Sprintf("%s_%s", t.Owner.ID(), t.Def.TaskID)
	t.Owner.subscribeToEvent(t.subID, pubsub.EventDialogEnded, t.OnDialogEnd)
	t.TaskBase.Start()
}

// Finish unsubscribes the dialog-end event, then records the result. This guarantees the subscription is cleaned up
// whether the dialog ends naturally or the task is preempted.
func (t *StartDialogTask) Finish(result TaskResult) {
	t.unsubscribe()
	t.TaskBase.Finish(result)
}

// unsubscribe removes this task's dialog-ended subscription, if any. Safe to call more than once.
func (t *StartDialogTask) unsubscribe() {
	if t.subID == "" {
		logz.PanicCtx("StartDialogTask", "unsubscribe was called, but subID was empty", t.Owner.WhoAmI())
	}
	t.Owner.unsubscribe(t.subID)
	t.subID = ""
}

func (t *StartDialogTask) Update() {
	if t.IsDone() {
		return
	}
	// The dialog is launched in Start(); there's nothing to do on each tick until the dialog ends.
}

func (t *StartDialogTask) OnDialogEnd(e defs.Event) {
	if t.IsDone() {
		logz.PanicCtx("OnDialogEnd", "task is done, but event listener was still called. did we not unsubscribe yet?", t.Owner.WhoAmI())
	}
	if e.Type != pubsub.EventDialogEnded {
		return
	}
	profileID, ok := e.Data["profileID"]
	if !ok {
		panic("tried to get profileID, but data didn't include the key")
	}
	if profileID != t.dialogProfileID {
		logz.PanicCtx("OnDialogEnd", "dialogStartTask is listening for a dialog ended event, and one came - but it was the wrong profile ID.", profileID, t.dialogProfileID, t.Owner.WhoAmI())
	}

	t.Finish(TaskResult{Status: ResultSuccess})
}

func (t *StartDialogTask) SetupActiveState() {
	// this will never be implemented because this task should never be running in the background anyway.
	// it would only ever get triggered while the NPC is already in the active map.
	logz.Panic("this shouldn't be getting called!")
}
