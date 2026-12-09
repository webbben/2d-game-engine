package npc

import (
	"fmt"
	"slices"
	"time"

	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/dialogv2"
	characterstate "github.com/webbben/2d-game-engine/entity/characterState"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/utils"
)

const (
	// momentDirectDialogDistance is how close (in tiles) the player must be for a non-required
	// moment to skip the walk-up and open its dialog directly. Required moments always pop directly,
	// regardless of distance.
	momentDirectDialogDistance = 2.0

	// momentApproachTimeout is how long a non-required moment's walk-up (Goto -> StartDialog) may
	// chase the player before it gives up. Required moments never use the walk-up, so they never
	// time out.
	momentApproachTimeout = 15 * time.Second
)

// SetupMoments subscribes this NPC's dialog moment rules to their events. Called by the active map
// when the NPC is added, alongside SetupSpeechBubbleReactions.
//
// Moment state is intentionally preserved across map changes: pending moments survive
// PrepareLeaveActiveMap (only the in-flight dialog does not), and re-running this on a later map
// only re-adds subscriptions.
func (n *NPC) SetupMoments() {
	if n.momentsSetup {
		return
	}
	n.momentsSetup = true
	if n.dialogProfileID == "" {
		return
	}
	// Scenario casts are scripted; they don't do ambient moments on top of their scenario behavior.
	if n.CharacterStateRef.Temp {
		return
	}
	profileDef := n.dataman.DialogProfiles.Get(n.dialogProfileID)
	if len(profileDef.Moments) == 0 {
		return
	}

	// subscribe once per unique event type across all moments; OnMomentEvent dispatches to the
	// individual moment defs itself.
	eventTypes := make(map[defs.EventType]bool)
	for _, m := range profileDef.Moments {
		for _, ev := range m.SubscribeEvents {
			eventTypes[ev] = true
		}
	}
	for ev := range eventTypes {
		subID := fmt.Sprintf("%s_moment_%s", n.ID(), ev)
		n.subscribeToEvent(subID, ev, n.OnMomentEvent)
	}
}

// OnMomentEvent is the shared subscription handler for all of this NPC's moment rules.
func (n *NPC) OnMomentEvent(e defs.Event) {
	if n.dialogProfileID == "" {
		return
	}
	profileDef := n.dataman.DialogProfiles.Get(n.dialogProfileID)
	for i := range profileDef.Moments {
		m := &profileDef.Moments[i]
		if !slices.Contains(m.SubscribeEvents, e.Type) {
			continue
		}
		n.evaluateMoment(m, e)
	}
}

// evaluateMoment runs the gate stack for one moment: the event's own facts (EventEval), then the
// world-state Conditions, then the interruptibility gates. If everything passes, the moment fires;
// a blocked Required moment pends; a blocked flavor moment is dropped until a later matching event.
//
// Firing frequency is deliberately the def's own concern -- there is no hidden cooldown here. Every
// matching event is a fresh offer. If a moment shouldn't re-offer, author it: a memory/cooldown
// condition on the moment, or a TimedMemory key written by its response.
func (n *NPC) evaluateMoment(m *defs.DialogMomentDef, e defs.Event) {
	if !n.momentEventEval(m, e) {
		// this specific event isn't this moment's; nothing fires or queues
		return
	}
	if !n.momentConditionsMet(m) {
		// a pending Required moment is invalidated by its own conditions
		n.removePendingMoment(m)
		return
	}
	if n.canStartMoment(m) {
		if n.startMoment(m) {
			n.removePendingMoment(m)
		}
		return
	}
	if m.Required {
		// A Required moment is an obligation: it is never dropped, only postponed. It pends here
		// and drains the moment the gates clear (see updateMomentRuntime).
		n.queuePendingMoment(m)
	}
	// A non-required moment blocked by a gate is dropped for now. A later matching event
	// re-offers it while its conditions hold.
}

// canStartMoment reports whether the moment may open its dialog right now. Required moments
// override the task-level ambient gate, but never interrupt an Emergency task (combat) or an
// open dialog: those are waited out via the pending queue instead.
func (n *NPC) canStartMoment(m *defs.DialogMomentDef) bool {
	if n.momentInFlight != nil {
		return false
	}
	if n.Entity == nil || n.Entity.IsDead() {
		return false
	}
	if n.ActiveMapCtx == nil || !n.inActiveMap() {
		return false
	}
	if n.ActiveMapCtx.IsDialogActive() {
		return false
	}
	if n.WorldCtx.IsInCombat(n.ID()) {
		return false
	}
	if current := n.getCurrentTask(); current != nil {
		if current.GetPriority() >= Emergency {
			// Emergency tasks are waited out even by Required moments: yanking an npc out of a
			// live combat session (or opening a dialog over one) is worse than a short delay.
			return false
		}
		if current.DisableAmbientInteractions() && !m.Required {
			return false
		}
	}
	return true
}

// startMoment opens the moment's dialog, either directly (Required moments, or the player is
// already close) or via a Goto -> StartDialog walk-up chain that gives the player a chance to
// decline a flavor moment by simply moving away.
//
// Returns false if the task switch was rejected (e.g. an Emergency task appeared mid-tick); the
// moment stays armed/pending in that case, so it retries later.
func (n *NPC) startMoment(m *defs.DialogMomentDef) bool {
	// subscribe to the dialog end before starting anything, so the in-flight flag is cleared no
	// matter how the dialog ends.
	subID := fmt.Sprintf("%s_moment_dialog_end", n.ID())
	n.subscribeToEvent(subID, pubsub.EventDialogEnded, n.OnMomentDialogEnd)
	n.momentDialogEndSubID = subID
	n.momentInFlight = m
	n.momentApproachDeadline = time.Time{}

	dialogDef := defs.TaskDef{
		TaskID:   TaskStartDialog,
		Priority: Assign,
		Params: StartDialogTaskParams{
			ProfileID:       n.dialogProfileID,
			OpeningResponse: &m.Response,
		},
	}

	taskDef := dialogDef
	if !m.Required {
		playerPos := n.WorldCtx.GetPlayerPosition()
		if utils.EuclideanDistCoords(playerPos, n.Entity.TilePos()) > momentDirectDialogDistance {
			taskDef = defs.TaskDef{
				TaskID:   TaskGoto,
				Priority: Assign,
				Params:   GotoTaskParams{TileX: playerPos.X, TileY: playerPos.Y},
				NextTask: &dialogDef,
			}
			n.momentApproachDeadline = time.Now().Add(momentApproachTimeout)
		}
	}

	task := n.TaskMGMT.buildTask(taskDef, n)
	if !n.TaskMGMT.switchTask(task) {
		// the switch was rejected; roll back so the moment can retry from a clean state
		n.clearMomentInFlight()
		return false
	}
	return true
}

// OnMomentDialogEnd clears the in-flight moment when the dialog it opened ends. Event data carries
// the charStateID so shared profiles can't cross-talk between NPCs.
func (n *NPC) OnMomentDialogEnd(e defs.Event) {
	if n.momentInFlight == nil {
		return
	}
	charStateID, _ := e.Data["charStateID"].(id.CharacterStateID)
	if charStateID != n.ID() {
		return
	}
	n.clearMomentInFlight()
}

// clearMomentInFlight rolls back the in-flight bookkeeping. Safe to call more than once.
func (n *NPC) clearMomentInFlight() {
	if n.momentDialogEndSubID != "" {
		// leaving the active map unsubscribes everything (unsubscribeAll), so only unsubscribe if
		// we're still on the bus -- asking to remove us again would panic.
		if n.activeMapSubscriptionIDs[n.momentDialogEndSubID] {
			n.unsubscribe(n.momentDialogEndSubID)
		}
		n.momentDialogEndSubID = ""
	}
	n.momentInFlight = nil
	n.momentApproachDeadline = time.Time{}
}

// updateMomentRuntime is the per-tick moment pump. A moment in flight is watched for a walk-up
// timeout; otherwise pending Required moments re-check their gates and drain when clear.
func (n *NPC) updateMomentRuntime() {
	if n.momentInFlight != nil {
		n.checkMomentApproachTimeout()
		return
	}
	n.drainPendingMoments()
}

// checkMomentApproachTimeout gives up on a flavor moment's walk-up that has taken too long. The
// player has effectively declined by moving away. Required moments never walk up, so they are
// exempt by construction.
func (n *NPC) checkMomentApproachTimeout() {
	m := n.momentInFlight
	if m == nil || m.Required {
		return
	}
	// once the dialog itself is open, there is nothing to time out; the dialog-end subscription
	// handles the rest.
	if n.ActiveMapCtx != nil && n.ActiveMapCtx.IsDialogActive() {
		return
	}
	if n.momentApproachDeadline.IsZero() || time.Now().Before(n.momentApproachDeadline) {
		return
	}
	n.clearMomentInFlight()
	// abort the walk-up if it is still running, so the chained StartDialog task never fires
	if current := n.getCurrentTask(); current != nil && !current.IsDone() && current.GetID() == TaskGoto {
		n.clearTask()
	}
}

// drainPendingMoments re-checks pending Required moments each tick: conditions that stopped
// holding invalidate them, and gates that cleared let them fire.
func (n *NPC) drainPendingMoments() {
	if len(n.pendingMoments) == 0 {
		return
	}
	for i := 0; i < len(n.pendingMoments); {
		m := n.pendingMoments[i]
		// EventEval is not re-checked: it already passed for the event that pended this moment,
		// and the event is long gone by now. Conditions are live world state, so those ARE
		// re-checked -- a pending moment is invalidated only by its own conditions going false.
		if !n.momentConditionsMet(m) {
			n.pendingMoments = slices.Delete(n.pendingMoments, i, i+1)
			continue
		}
		if n.canStartMoment(m) && n.startMoment(m) {
			n.pendingMoments = slices.Delete(n.pendingMoments, i, i+1)
			// startMoment switched tasks mid-tick; let the next tick continue draining
			return
		}
		i++
	}
}

func (n *NPC) momentEventEval(m *defs.DialogMomentDef, e defs.Event) bool {
	if m.EventEval == nil {
		return true
	}
	return m.EventEval(e)
}

// momentConditionsMet evaluates a moment's conditions against a session-less condition context.
func (n *NPC) momentConditionsMet(m *defs.DialogMomentDef) bool {
	if len(m.Conditions) == 0 {
		return true
	}
	ctx := n.momentConditionContext()
	for _, cond := range m.Conditions {
		if !cond.IsMet(ctx) {
			return false
		}
	}
	return true
}

// momentConditionContext builds a DialogContext for evaluating dialog conditions outside of a
// dialog session. The NPC this context is "about" is this moment's owner, so NPC-bound conditions
// (ConditionFollower, ConditionClass, ...) answer for the right character.
func (n *NPC) momentConditionContext() dialogv2.DialogContext {
	profileDef := n.dataman.DialogProfiles.Get(n.dialogProfileID)
	profileState := n.dataman.DialogProfileStates.Get(n.dialogProfileID)
	ctx := dialogv2.NewDialogContext(n.ID(), profileState, *profileDef, n.gameDialogCtx, n.eventBus, n.dataman, n.questman)
	// dialog sessions compute opinion as part of their setup; moment evaluation does it inline.
	playerState := n.dataman.CharacterStates.Get(id.PlayerStateID)
	_, opinion := characterstate.CalculateOpinion(n.CharacterStateRef, playerState, n.WorldCtx.GetCurrentGameTime(), n.dataman)
	ctx.SetOpinion(opinion)
	return ctx
}

// ---- pending/armed bookkeeping ----

func (n *NPC) queuePendingMoment(m *defs.DialogMomentDef) {
	for _, p := range n.pendingMoments {
		if p == m {
			return
		}
	}
	n.pendingMoments = append(n.pendingMoments, m)
}

func (n *NPC) removePendingMoment(m *defs.DialogMomentDef) {
	for i, p := range n.pendingMoments {
		if p == m {
			n.pendingMoments = slices.Delete(n.pendingMoments, i, i+1)
			return
		}
	}
}
