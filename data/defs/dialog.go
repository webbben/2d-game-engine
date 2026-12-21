// Package defs definitively defines definite definitions
package defs

import (
	"fmt"
	"regexp"

	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/logz"
)

type (
	TopicID                 string
	DialogProfileID         string
	DialogActionType        string
	DialogActionResultScope string
)

// DialogProfileDef represents a body of greetings, dialog topics, etc that can be assigned to an NPC.
// A dialog profile can be shared between entities or be entity-specific.
type DialogProfileDef struct {
	ProfileID       DialogProfileID
	Greeting        []DialogResponse
	TopicsIDs       []TopicID // default topics that the NPC can immediately discuss; doesn't require player knowledge
	KnowledgeTopics []TopicID // topics that require player knowledge; if the player doesn't know about this topic yet, it won't be available

	// Moments are event-driven opportunities for this profile's NPC to start a dialog with the player
	// on its own initiative. They are evaluated by the moment system rather than by a dialog session,
	// and are gated by the NPC's current task (see Task.DisableAmbientInteractions).
	Moments []DialogMomentDef

	// Speech bubbles aren't part of actual dialog, but defined here since it's related to speech

	PlayerNoticeReactions []SpeechBubbleReaction
	SpeechBubbles         []SpeechBubbleDef

	// CelebrationSpeechBubbles are said when this NPC wins a fight big enough to earn a celebration.
	//
	// A slot of its own rather than another entry in SpeechBubbles because it isn't triggered by a world
	// event: it's asked for by the celebration task, which knows it won. Going through the event bus
	// would mean publishing an event nobody else can meaningfully subscribe to.
	//
	// Tried in order and the first one that produces text wins, the same as the other bubble slots.
	CelebrationSpeechBubbles []SpeechBubbleReaction

	// combat surrender

	// SurrenderSpeechBubbles are said when this NPC offers to surrender, before the player has answered.
	//
	// A slot of its own like the celebration one, and for the same reason: the engine knows when an npc
	// gives up, but what it says about it is the game's to decide. A reaction that returns nothing simply
	// means this npc gives up quietly.
	SurrenderSpeechBubbles []SpeechBubbleReaction

	// SurrenderResponses are the player's side of an offer: what they see when they talk to an NPC while
	// it has one on the table.
	//
	// Chosen *instead of* Greeting while an offer is outstanding, so the conversation is the offer rather
	// than small talk about beds. An empty list falls back to Greeting, which is right for an npc that
	// never offers -- and leaves the player able to walk away from an offer without answering it, which
	// the surrender task reads as a refusal.
	//
	// Same first-passing-conditions rules as every other response list: entries are tried in order, so a
	// list of more than one needs an unconditional entry or chooseResponse panics when none match.
	SurrenderResponses []DialogResponse
}

// SpeechBubbleReaction is an interface meant for producing speech bubble text to show (if any)
// based on the given event data and any contextual info from SpeechBubbleContext.
type SpeechBubbleReaction interface {
	// Note: When used as a PlayerNoticeMessage, the event parameter of Reaction has no data.
	// this is because it's called directly from task logic code, not triggered via an event.
	// So, don't check the Event parameter when designing a SpeechBubbleReaction for PlayerNOticeMessages.
	Reaction(e Event, ctx SpeechBubbleContext) string
}

type SpeechBubbleDef struct {
	SubscribeEvents []EventType // the events we subscribe to
	Reaction        SpeechBubbleReaction
}

// DialogMomentDef is an authored opportunity for an NPC to start a dialog with the player.
//
// A moment is event-driven: when one of SubscribeEvents fires and all Conditions hold, the NPC opens
// a dialog at Response (rather than a normal greeting). Responses are the atomic unit of dialog, so a
// moment can carry world effects and NextTopics just like any
// other response.
type DialogMomentDef struct {
	// ID is an optional stable label used for logging and for identifying a pending moment.
	ID string

	SubscribeEvents []EventType // events that can trigger this moment
	// EventEval, when set, must return true for the event that is triggering this DialogMoment in
	// order for it to execute. It is the home for facts that only the event instance knows -- "the
	// player came FROM map X", "this pickup was a theft" -- anything that can't be derived later
	// from world state. Most world-state gating belongs in Conditions instead.
	//
	// Contract: evaluated exactly once, when a subscribed event arrives. A Required moment draining
	// from the pending queue never re-checks it (the event is long gone by then -- only Conditions
	// are re-checked). A failure is a pure skip: nothing fires or queues. Keep it pure: read the
	// event, return a bool; consequences belong in the Response's effects.
	EventEval func(e Event) bool

	Conditions []DialogCondition // all must hold (AND logic)
	Response   DialogResponse    // the line/response the NPC opens with

	// if true, this dialog moment cannot be stifled by an NPC task being too high priority (e.g. fight tasks).
	// Required moments are obligations rather than flavour: if a busy task would normally suppress
	// ambient dialog, a Required moment waits for the task to clear instead of being dropped. It still
	// waits out Emergency tasks (such as combat) rather than interrupting them.
	Required bool
}

func (dm DialogMomentDef) Validate() {
	if len(dm.SubscribeEvents) == 0 {
		logz.Panicln("DialogMomentDef", "moment has no subscribe events:", dm.ID)
	}
	dm.Response.Validate()
}

type SpeechBubbleContext interface {
	WorldInfoContext
}

// DialogTopic defines a specific dialog topic, and all the various ways that NPCs may discuss this topic.
// A semantic question or prompt the player can raise (e.g. "Rumors", "Background", "Little Advice")
type DialogTopic struct {
	ID         TopicID
	Prompt     string            // Text shown to the player
	Conditions []DialogCondition // Whether topic appears. AND logic.
	Responses  []DialogResponse  // NPC replies
}

func (dt DialogTopic) Validate() {
	if dt.ID == "" {
		logz.Panic("id was empty")
	}
	logz.Silent("DialogTopic", "validating:", dt.ID)
	if dt.Prompt == "" {
		logz.Panic("prompt was empty")
	}
	if len(dt.Responses) == 0 {
		logz.Panic("responses was empty")
	}
	for _, resp := range dt.Responses {
		resp.Validate()
	}
}

// DialogResponse defines a specific response to a topic prompt, according to an NPC's role or identity, a quest state, etc.
// It represents a single possible response that can be given to a topic/prompt, and defines the conditions for that response.
type DialogResponse struct {
	ID string // only needed if this dialog response is used in any sort of memory tracking; if you want to use the Only flag, this is required, otherwise it's okay to omit.
	// Notes:
	// - DONT centralize in definitions manager as independent DialogResponses. These are contextual and often one-off. not good for global re-use.

	Text         string
	Conditions   []DialogCondition // Whether this response is given to a topic. AND logic.
	Effects      []DialogEffect    // effects that only manipulate dialog state
	WorldEffects []WorldEffect     // effects that manipulate the game world outside of dialog
	NextTopics   []TopicID         // IDs to unlock/emphasize
	Once         bool              // if set, this response will only be possible to show once. after that, it is no longer eligible.
	Goodbye      bool              // if set, this response will only have a 'Goodbye' reply available, which ends the conversation.
	Exit         bool              // if set,  the dialog will exit immediately, without any 'Goodbye' reply prompt or anything

	Replies []DialogReply // if the response should pose possibly replies by the player, set them here.

	Action *DialogAction // if set, will fire first before any text or effects; can cause UI flows to happen, such as getting user text input.

	// if you want to weave another dialog response directly after this one, put it here.
	// ex: you want the first section of a speech to introduce some things, then you want the second section (the NextResponse) to actually
	// trigger effects, quest updates, etc. Allows for enhanced pacing and dramatic effect.
	NextResponse *DialogResponse
	// similar to NextResponse, but allows for different options based on conditions. You can use either NextResponse or this, but not both at the same time.
	NextResponseOptions []DialogResponse
}

func (dr DialogResponse) Validate() {
	if dr.Once && dr.ID == "" {
		logz.Panic("responses marked as Once must have an ID")
	}
	if dr.Text == "" && len(dr.WorldEffects) == 0 {
		// if text is empty, then this must be a grouper
		if len(dr.Conditions) == 0 {
			// the reason we don't allow a grouper with no conditions is, the logic flow would always go into it, even if the options below it were invalid.
			// in such a case, it's possible for the logic flow to miss valid options that were outside of the first grouper is encountered, railroading the dialog into
			// a bad direction.
			logz.Panic("is this supposed to be a grouper? no text is set, but no conditions are set either.")
		}
		if dr.NextResponse == nil && len(dr.NextResponseOptions) == 0 {
			logz.Panic("is this supposed to be a grouper? no text is set, but no next responses are set either.")
		}
	}
	if dr.Goodbye {
		if dr.NextResponse != nil {
			logz.Panic("goodbye response has next response linked")
		}
		if len(dr.NextResponseOptions) > 0 {
			logz.Panic("goodbye response has next response options set")
		}
		if len(dr.Replies) > 0 {
			logz.Panic("goodbye response has replies defined. goodbye responses will automatically define a single 'goodbye' reply, so don't create one yourself.")
		}
	}
	if dr.NextResponse != nil {
		dr.NextResponse.Validate()
		if len(dr.NextResponseOptions) > 0 {
			logz.Panic("has next response, but also has next response options")
		}
	} else {
		for _, nr := range dr.NextResponseOptions {
			nr.Validate()
		}
	}
	// next topics: next topics can be listed without corresponding '[...]' in the text, but all '[...]' in the text must have
	// a corresponding next topic.
	re := regexp.MustCompile(`\[([^\]]+)\]`)
	count := len(re.FindAllStringSubmatch(dr.Text, -1))
	if count > len(dr.NextTopics) {
		logz.Panicln("DialogResponse", "number of square bracket pairs exceeds the number of NextTopics; for any square bracket pairs put into the dialog, there must be a NextTopic there to match with it. response text:", dr.Text)
	}

	for _, reply := range dr.Replies {
		reply.Validate()
	}
}

// ReplyDecoration defines a decoration type for dialog replies
type ReplyDecoration string

const (
	ReplyDecoGood ReplyDecoration = "reply_deco_good" // a green border around the reply space
	ReplyDecoBad  ReplyDecoration = "reply_deco_bad"  // red border around the reply space
)

// InfoTextGen generates info text for the InfoText field of a dialog reply.
// Since many types of info won't be known until runtime, this has been made into an interface that takes condition context.
// we use condition context since conditions that choose if a reply can show in the first place use that context, so seems good enough to me.
type InfoTextGen interface {
	GetInfoText(ctx ConditionContext) string
}

// DialogReply is a reply the player can give to a certain dialog response.
type DialogReply struct {
	Text         string // The text for the reply option (which represents how the player is responding)
	Conditions   []DialogCondition
	Effects      []DialogEffect // effects that only manipulate dialog state
	WorldEffects []WorldEffect  // effects that manipulate the game world outside of dialog
	Goodbye      bool           // if set, this reply will cause dialog to end

	Decoration ReplyDecoration // if set, this reply will have a decoration around it (like a colored border)
	InfoText   InfoTextGen     // sub-text that shows below the main text, in a smaller font, that gives some context info about the reply.

	// once this reply is chosen, this is how the NPC reacts. If nil, no response is given by the NPC.
	NextResponse *DialogResponse

	// if set, these are the possible responses the NPC can give to this reply (for when there are multiple different possible answers)
	// this cannot be set at the same time as NextResponse
	NextResponseOptions []DialogResponse
}

func (dr DialogReply) info() string {
	return fmt.Sprintf("(DialogReply info: text=\"%s\")", dr.Text)
}

func (dr DialogReply) Validate() {
	if dr.Text == "" {
		panic("dialog replies must have text set")
	}
	if dr.Goodbye {
		if dr.NextResponse != nil {
			panic("goodbye reply has next response linked. " + dr.info())
		}
		if len(dr.NextResponseOptions) > 0 {
			panic("goodbye response has next response options set. " + dr.info())
		}
	}
	if dr.NextResponse != nil {
		dr.NextResponse.Validate()
		if len(dr.NextResponseOptions) > 0 {
			panic("has next response, but also has next response options. " + dr.info())
		}
	} else {
		for _, nr := range dr.NextResponseOptions {
			nr.Validate()
		}
	}
}

type DialogCondition interface {
	IsMet(ctx ConditionContext) bool
}

type ConditionContext interface {
	GetQuestStage(qid id.QuestID) (QuestStageDef, QuestStatus)
	GetNPCCharStateID() id.CharacterStateID
	GetNPCClassDef() ClassDef
	GetActiveMapDef() MapDef
	HasSeenTopic(id TopicID) bool
	HasMemory(key string) bool
	GetCharacterDef(id id.CharacterDefID) CharacterDef
	GetCharacterSocialRank(id id.CharacterStateID) SocialRank
	CharacterHasRole(id id.CharacterStateID, roleID id.RoleID) bool
	GetPlayerGold() int
	GetNPCDialogProfileID() DialogProfileID
	IsItemEquipped(itemID id.ItemID) bool
	PlayerHasKnowledge(topicID TopicID) bool
	PlayerHasItem(itemID id.ItemID) bool
	GetPlayerSkillLevel(skillID id.SkillID) int
	GetPlayerAttributeLevel(attrID id.AttributeID) int
	GetOpinionOfPlayer() int
	// GetNPCFollowerLeader returns the leader the npc in this dialog is following, or empty if they
	// are not following anyone.
	GetNPCFollowerLeader() (leaderID id.CharacterStateID, followID string)
	// IsNPCOfferingSurrender reports whether the npc this dialog is with currently has a surrender
	// offer on the table.
	IsNPCOfferingSurrender() bool

	PersuadeAttempt(Type PersuasionType, Arg any) bool

	GetGameTime() clock.GameTime
}

type MemoryCondition struct {
	Key  string
	Seen bool
}

// DialogEffect is for effects that only manipulate dialog state, such as memory.
type DialogEffect interface {
	Apply(ctx DialogEffectContext)
}

// DialogEffectContext is for effects that only impact in-dialog behavior (like recording dialog memory).
// For effects that influence other aspects of the game world, use WorldEffectContext.
type DialogEffectContext interface {
	RecordTopicSeen(id TopicID)
	RecordTopicUnlocked(id TopicID)
	RecordMiscDialogMemory(key string)
	// RecordTimedMemory records a dialog memory key that will expire after the given number of in-game hours.
	RecordTimedMemory(memoryKey string, hours int)
	RecordTopicRetired(id TopicID)
}

type SetMemoryEffect struct {
	Key  string
	Seen bool
}

// A DialogAction is something that interrupts the flow of a dialog to bring different UI elements, workflows, etc. Ex: getting user input in a modal.
type DialogAction struct {
	Type   DialogActionType
	Scope  DialogActionResultScope // what the action's result should be applied to.
	Params any                     // Params that are passed to the action's UI, modal, etc. You should be using an actual params struct defined for this Action type's UI.
}

// A PersuasionType defines a specific type of persuasion that can be used in dialog.
// Persuasions in dialog represent an attempt at the player to persuade an NPC.
// Persuasions are technically conditions in dialog, and are intended to return true if the persuasion attempt succeeds.
// But, when the condition is checked, scripting tied to the persuasion system will also run, which could have real world effects involved.
type PersuasionType string

type PersuasionSystem interface {
	// The player attempts to persuade an NPC. Arg is for passing any necessary contextual information (e.g. gold amount for a bribe)
	PersuadeAttempt(target id.CharacterStateID, persuasionType PersuasionType, arg any) bool
}
