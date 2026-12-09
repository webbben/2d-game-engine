package dialogv2

import (
	"fmt"
	"slices"
	"strings"

	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/data/datamanager"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/state"
	characterstate "github.com/webbben/2d-game-engine/entity/characterState"
	"github.com/webbben/2d-game-engine/item"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/quest"
	"github.com/webbben/2d-game-engine/utils"
)

const (
	TopicSeenKey    string = "TOPIC_SEEN"
	ResponseSeenKey string = "RESPONSE_SEEN"
)

type DialogContext struct {
	Exit        bool // if set, the DialogSession will see it and apply it up there too, causing the dialog to end.
	CharStateID id.CharacterStateID
	Profile     *state.DialogProfileState
	ProfileDef  defs.DialogProfileDef
	// The embedded GameDialogContext supplies the WorldEffectContext and WorldInfoContext methods.
	// They're promoted through this field, so there are no per-method delegation stubs here.
	defs.GameDialogContext
	eventBus *pubsub.EventBus
	dataman  *datamanager.DataManager
	questman *quest.QuestManager
	opinion  int
	culture  defs.CultureDef

	retiredTopics   map[defs.TopicID]bool // topics that have been retired and are no longer able to be shown
	seenTopics      map[defs.TopicID]bool // topics the player has already discussed before (with this NPC)
	knowledgeTopics map[defs.TopicID]bool // topics which both the player and NPC have knowledge of
	seenResponses   map[string]bool
}

// DialogContext satisfies the dialog condition context, as well as the full game dialog context
// (the latter via the embedded GameState interface).
var (
	_ defs.ConditionContext  = &DialogContext{}
	_ defs.GameDialogContext = &DialogContext{}
)

func NewDialogContext(charStateID id.CharacterStateID, profile *state.DialogProfileState, profDef defs.DialogProfileDef, gameState defs.GameDialogContext, eventBus *pubsub.EventBus, dataman *datamanager.DataManager, questman *quest.QuestManager) DialogContext {
	if profile == nil {
		panic("profile was nil")
	}
	if gameState == nil {
		panic("gameState was nil")
	}
	if charStateID == "" {
		panic("charStateID was empty")
	}
	if dataman == nil {
		panic("dataman was nil")
	}
	ds := DialogContext{
		CharStateID:       charStateID,
		Profile:           profile,
		ProfileDef:        profDef,
		GameDialogContext: gameState,
		eventBus:          eventBus,
		dataman:           dataman,
		questman:          questman,
	}
	ds.seenTopics = make(map[defs.TopicID]bool)
	ds.knowledgeTopics = make(map[defs.TopicID]bool)
	ds.seenResponses = make(map[string]bool)

	// parse out data from memory map
	for k := range ds.Profile.Memory {
		parts := strings.Split(k, ":")
		// if a memory key doesn't have parts, it's probably just a misc memory key used for random dialog purposes.
		if len(parts) == 2 {
			// found a key:value combo
			key := parts[0]
			value := parts[1]
			switch key {
			case TopicSeenKey:
				ds.seenTopics[defs.TopicID(value)] = true
			case ResponseSeenKey:
				ds.seenResponses[value] = true
			}
		}
	}

	// find intersection of knowledge topics that both the player and NPC know about
	playerCharState := dataman.CharacterStates.Get(id.PlayerStateID)
	for _, topicID := range profDef.KnowledgeTopics {
		if playerCharState.Knowledge[topicID] {
			ds.knowledgeTopics[topicID] = true
		}
	}

	// get retired topics from player state
	if playerCharState.RetiredDialogTopics == nil {
		playerCharState.RetiredDialogTopics = make(map[defs.TopicID]bool)
	}
	// map is a pointer, so it doesn't need to be synced up later
	ds.retiredTopics = playerCharState.RetiredDialogTopics

	return ds
}

func (ctx *DialogContext) RecordTopicRetired(topicID defs.TopicID) {
	utils.PanicAssert(topicID != "", "topic ID empty")
	charState := ctx.dataman.CharacterStates.Get(id.PlayerStateID)
	charState.RetiredDialogTopics[topicID] = true
	ctx.retiredTopics[topicID] = true
}

func (ctx *DialogContext) RecordTopicSeen(topicID defs.TopicID) {
	if topicID == "" {
		panic("topicID was empty")
	}
	key := fmt.Sprintf("%s:%s", TopicSeenKey, topicID)
	ctx.Profile.Memory[key] = true

	ctx.seenTopics[topicID] = true
}

func (ctx *DialogContext) RecordTopicUnlocked(topicID defs.TopicID) {
	if topicID == "" {
		panic("topicID was empty")
	}
	characterstate.AddKnowledge(topicID, ctx.dataman, ctx.eventBus)

	// if the NPC also knows this topic, add it to this session's available knowledge topics
	if slices.Contains(ctx.ProfileDef.KnowledgeTopics, topicID) {
		ctx.knowledgeTopics[topicID] = true
	} else {
		// seems weird to unlock knowledge in a conversation where the other person doesn't have that knowledge...
		logz.Warnln("RecordTopicUnlocked", "unlocked topic isn't in NPC's (dialog profile) knowledge.", topicID)
	}
}

func (ctx *DialogContext) RecordResponseSeen(greetingID string) {
	if greetingID == "" {
		panic("greetingID was empty")
	}
	key := fmt.Sprintf("%s:%s", ResponseSeenKey, greetingID)
	ctx.Profile.Memory[key] = true

	ctx.seenResponses[greetingID] = true
}

func (ctx *DialogContext) GetKnowledgeTopics() []defs.TopicID {
	ids := []defs.TopicID{}
	for topicID := range ctx.knowledgeTopics {
		ids = append(ids, topicID)
	}
	slices.Sort(ids)
	return ids
}

func (ctx *DialogContext) GetSeenTopics() []defs.TopicID {
	ids := []defs.TopicID{}
	for topicID := range ctx.seenTopics {
		ids = append(ids, topicID)
	}
	slices.Sort(ids)
	return ids
}

func (ctx DialogContext) HasSeenTopic(id defs.TopicID) bool {
	return ctx.seenTopics[id]
}

func (ctx DialogContext) IsTopicRetired(topicID defs.TopicID) bool {
	return ctx.retiredTopics[topicID]
}

func (ctx DialogContext) HasSeenResponse(id string) bool {
	_, exists := ctx.seenResponses[id]
	return exists
}

func (ctx DialogContext) GetCharacterDef(id id.CharacterDefID) defs.CharacterDef {
	return ctx.dataman.CharacterDefs.Get(id)
}

func (ctx DialogContext) GetPlayerGold() int {
	playerState := ctx.dataman.CharacterStates.Get(id.PlayerStateID)
	return item.CountMoney(playerState.StandardInventory, ctx.dataman)
}

func (ctx DialogContext) GetNPCDialogProfileID() defs.DialogProfileID {
	return ctx.Profile.ProfileID
}

func (ctx DialogContext) RecordMiscDialogMemory(key string) {
	ctx.Profile.Memory[key] = true
}

// RecordTimedMemory records a dialog memory key that will expire after the given number of in-game hours.
func (ctx DialogContext) RecordTimedMemory(memoryKey string, hours int) {
	if ctx.Profile.TimedMemory == nil {
		ctx.Profile.TimedMemory = map[string]string{}
	}
	now := ctx.GetCurrentGameTime()
	expiry := now
	expiry.AddTime(hours)
	ctx.Profile.TimedMemory[memoryKey] = string(expiry.GetTimestamp())
}

// HasMemory checks if a dialog memory key is remembered.
// Timed memories are only visible while their expiry is still in the future; once the game time
// passes the expiry, the key is treated as forgotten (and is lazily cleaned up from the profile state).
func (ctx DialogContext) HasMemory(key string) bool {
	if ctx.Profile.Memory[key] {
		return true
	}
	expiryStr, exists := ctx.Profile.TimedMemory[key]
	if !exists {
		return false
	}
	expiry := clock.TimestampToGameTime(clock.GameTimestamp(expiryStr))
	now := ctx.GetCurrentGameTime()
	if !now.IsAfter(expiry) {
		return true
	}
	// expired: lazily delete the key (it should no longer be remembered)
	delete(ctx.Profile.TimedMemory, key)
	return false
}

func (ctx DialogContext) GetCharacterSocialRank(id id.CharacterStateID) defs.SocialRank {
	charState := ctx.dataman.CharacterStates.Get(id)
	return charState.SocialRank
}

func (ctx DialogContext) GetNPCCharStateID() id.CharacterStateID {
	return ctx.CharStateID
}

// IsNPCOfferingSurrender asks about the npc this dialog is actually with, rather than some ambient
// state, so a surrender offer can't leak into an unrelated conversation.
func (ctx DialogContext) IsNPCOfferingSurrender() bool {
	return ctx.HasNPCSurrenderOffer(ctx.CharStateID)
}

// GetNPCFollowerLeader asks about the npc this dialog is actually with.
func (ctx DialogContext) GetNPCFollowerLeader() (id.CharacterStateID, string) {
	charState := ctx.dataman.CharacterStates.Get(ctx.CharStateID)
	return charState.LeaderID, charState.FollowID
}

func (ctx DialogContext) CharacterHasRole(id id.CharacterStateID, roleID defs.RoleID) bool {
	charState := ctx.dataman.CharacterStates.Get(id)
	return charState.Roles[roleID]
}

func (ctx DialogContext) GetQuestStage(qid id.QuestID) (defs.QuestStageDef, defs.QuestStatus) {
	return ctx.questman.GetQuestStage(qid)
}

func (ctx DialogContext) IsItemEquipped(itemID defs.ItemID) bool {
	playerCharState := ctx.dataman.CharacterStates.Get(id.PlayerStateID)
	return characterstate.IsItemEquipped(itemID, *playerCharState)
}

func (ctx DialogContext) PlayerHasKnowledge(topicID defs.TopicID) bool {
	playerCharState := ctx.dataman.CharacterStates.Get(id.PlayerStateID)
	return playerCharState.Knowledge[topicID]
}

// GetDialogNPC overrides the promoted WorldEffectContext method: the "dialog NPC" is whoever this
// conversation is with, not whatever the active map happens to consider current.
func (ctx DialogContext) GetDialogNPC() id.CharacterStateID {
	return ctx.CharStateID
}

func (ctx DialogContext) PlayerHasItem(itemID defs.ItemID) bool {
	playerState := ctx.dataman.CharacterStates.Get(id.PlayerStateID)

	for _, itemState := range playerState.InventoryItems {
		if itemState != nil {
			if itemState.DefID == itemID {
				return true
			}
		}
	}

	return false
}

func (ctx DialogContext) GetPlayerSkillLevel(skillID defs.SkillID) int {
	skills, _ := characterstate.GetSkillsAndAttributes(id.PlayerStateID, ctx.dataman)

	return skills[skillID]
}

func (ctx DialogContext) GetPlayerAttributeLevel(attrID defs.AttributeID) int {
	_, attrs := characterstate.GetSkillsAndAttributes(id.PlayerStateID, ctx.dataman)

	return attrs[attrID]
}

func (ctx DialogContext) GetNPCClassDef() defs.ClassDef {
	charState := ctx.dataman.CharacterStates.Get(ctx.CharStateID)
	characterDef := ctx.dataman.CharacterDefs.Get(charState.DefID)
	classDef := ctx.dataman.ClassDefs.Get(characterDef.ClassDefID)
	return classDef
}

func (ctx DialogContext) GetOpinionOfPlayer() int {
	return ctx.opinion
}

// SetOpinion supplies the opinion value used by condition evaluation. Dialog sessions calculate this
// as part of their setup; non-session callers (such as NPC moment evaluation) set it directly.
func (ctx *DialogContext) SetOpinion(opinion int) {
	ctx.opinion = opinion
}

func (ctx DialogContext) GetGameTime() clock.GameTime {
	return ctx.GetCurrentGameTime()
}

func (ctx DialogContext) PersuadeAttempt(persuadeType defs.PersuasionType, arg any) bool {
	persuasionSys := ctx.dataman.PersuasionSystem
	utils.PanicAssert(persuasionSys != nil, "persuasion system was nil")
	target := ctx.GetDialogNPC()
	return persuasionSys.PersuadeAttempt(target, persuadeType, arg)
}
