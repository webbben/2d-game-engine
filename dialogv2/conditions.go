package dialogv2

import (
	"math/rand"

	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/quest"
	"github.com/webbben/2d-game-engine/utils"
)

type ConditionDialogMemory struct {
	Key string
}

func (c ConditionDialogMemory) IsMet(ctx defs.ConditionContext) bool {
	return ctx.HasMemory(c.Key)
}

// ConditionCulture checks if a character has the specified culture
type ConditionCulture struct {
	CharDefID id.CharacterDefID
	IsCulture id.CultureID
}

func (c ConditionCulture) ZzInterfaceCheck() {
	_ = append([]defs.DialogCondition{}, c)
}

func (c ConditionCulture) IsMet(ctx defs.ConditionContext) bool {
	charDef := ctx.GetCharacterDef(c.CharDefID)
	return charDef.CultureID == c.IsCulture
}

type ConditionHasGold struct {
	Amount int
}

func (c ConditionHasGold) IsMet(ctx defs.ConditionContext) bool {
	playerGold := ctx.GetPlayerGold()
	return playerGold >= c.Amount
}

type ConditionHasItem struct {
	ItemID id.ItemID
}

func (c ConditionHasItem) IsMet(ctx defs.ConditionContext) bool {
	return ctx.PlayerHasItem(c.ItemID)
}

type ConditionDialogProfile struct {
	ProfileID defs.DialogProfileID
}

func (c ConditionDialogProfile) IsMet(ctx defs.ConditionContext) bool {
	return c.ProfileID == ctx.GetNPCDialogProfileID()
}

// ConditionRand lets you set a random chance that this condition is true.
type ConditionRand struct {
	Percent float32 // should be in range (0, 1) - doesn't panic if it isn't though. returns true if rand.Float32 produces a value less than this.
}

func (c ConditionRand) IsMet(ctx defs.ConditionContext) bool {
	return rand.Float32() < c.Percent
}

type ConditionMapID struct {
	MapID id.MapID
}

func (c ConditionMapID) IsMet(ctx defs.ConditionContext) bool {
	mapDef := ctx.GetActiveMapDef()
	return c.MapID == mapDef.ID
}

type ConditionRegion struct {
	RegionID id.RegionID
}

func (c ConditionRegion) IsMet(ctx defs.ConditionContext) bool {
	mapDef := ctx.GetActiveMapDef()
	return c.RegionID == mapDef.Region
}

type ConditionNOT struct {
	Arg defs.DialogCondition
}

func (c ConditionNOT) IsMet(ctx defs.ConditionContext) bool {
	return !c.Arg.IsMet(ctx)
}

// ConditionOR lets you do OR logic over a list of conditions. If any of them are true, then the whole condition is true.
type ConditionOR struct {
	Args []defs.DialogCondition
}

func (c ConditionOR) IsMet(ctx defs.ConditionContext) bool {
	for _, arg := range c.Args {
		if arg.IsMet(ctx) {
			return true
		}
	}
	return false
}

type ConditionSocialRank struct {
	Player bool            // if set, will judge player's rank rather than NPC's rank (default is NPC)
	Rank   defs.SocialRank // the rank level for this condition

	// if neither of the following are set, this evaluates if social rank is exactly equal to Rank

	GEQ bool // "greater than or equal to"
	LEQ bool // "less than or equal to"
}

func (c ConditionSocialRank) IsMet(ctx defs.ConditionContext) bool {
	charStateID := ctx.GetNPCCharStateID()
	if c.Player {
		charStateID = id.PlayerStateID
	}
	rank := ctx.GetCharacterSocialRank(charStateID)

	if c.GEQ {
		return rank >= c.Rank
	}
	if c.LEQ {
		return rank <= c.Rank
	}
	return rank == c.Rank
}

type ConditionHasRole struct {
	NPC    bool // if set, will check the NPC's role. if not, defaults to checking the player's role.
	RoleID id.RoleID
}

func (c ConditionHasRole) IsMet(ctx defs.ConditionContext) bool {
	charID := id.PlayerStateID
	if c.NPC {
		charID = ctx.GetNPCCharStateID()
	}
	return ctx.CharacterHasRole(charID, c.RoleID)
}

// ConditionQuestStage checks if the given quest is at the given stage
type ConditionQuestStage struct {
	QuestID                       id.QuestID
	NotStarted, Completed, Failed bool
	Active                        bool // if set, evaluates to true if the quest has been started and is not yet completed or failed
	StageID                       id.QuestStageID
}

func (c ConditionQuestStage) IsMet(ctx defs.ConditionContext) bool {
	stg, status := ctx.GetQuestStage(c.QuestID)
	if c.NotStarted {
		return status == quest.NotStarted
	}
	if c.Active {
		return status == quest.Active
	}
	if c.Completed {
		return status == quest.Completed
	}
	if c.Failed {
		return status == quest.Failed
	}
	if c.StageID == "" {
		panic("stageID wasn't set, but neither were the other flags")
	}
	return stg.ID == c.StageID
}

type ConditionItemEquipped struct {
	ItemID id.ItemID
}

func (c ConditionItemEquipped) IsMet(ctx defs.ConditionContext) bool {
	return ctx.IsItemEquipped(c.ItemID)
}

type ConditionKnowledge struct {
	TopicID defs.TopicID
}

func (c ConditionKnowledge) IsMet(ctx defs.ConditionContext) bool {
	return ctx.PlayerHasKnowledge(c.TopicID)
}

type ConditionSkillLevel struct {
	SkillID id.SkillID
	Level   int

	// if neither of the below are set, this evaluates that the skill is exactly equal to level

	GEQ bool // if set, evaluates if skill if greater than or equal to level
	LEQ bool // if set, evaluates if skill is less than or equal to level
}

func (c ConditionSkillLevel) IsMet(ctx defs.ConditionContext) bool {
	lvl := ctx.GetPlayerSkillLevel(c.SkillID)

	if c.GEQ {
		return lvl >= c.Level
	}
	if c.LEQ {
		return lvl <= c.Level
	}
	return lvl == c.Level
}

type ConditionAttributeLevel struct {
	AttrID id.AttributeID
	Level  int

	// if neither of the below are set, this evaluates that the skill is exactly equal to level

	GEQ bool // if set, evaluates if skill if greater than or equal to level
	LEQ bool // if set, evaluates if skill is less than or equal to level
}

func (c ConditionAttributeLevel) IsMet(ctx defs.ConditionContext) bool {
	lvl := ctx.GetPlayerAttributeLevel(c.AttrID)

	if c.GEQ {
		return lvl >= c.Level
	}
	if c.LEQ {
		return lvl <= c.Level
	}
	return lvl == c.Level
}

// ConditionClass is for the class of the NPC - the class of the player cannot be considered in dialog conditions,
// since it is usually custom anyway.
type ConditionClass struct {
	ClassDefID defs.ClassDefID
}

func (c ConditionClass) IsMet(ctx defs.ConditionContext) bool {
	classDef := ctx.GetNPCClassDef()
	return classDef.ID == c.ClassDefID
}

type ConditionOpinion struct {
	Value int
	GEQ   bool
	LEQ   bool
}

func (c ConditionOpinion) IsMet(ctx defs.ConditionContext) bool {
	opinion := ctx.GetOpinionOfPlayer()

	if c.GEQ {
		return opinion >= c.Value
	}
	if c.LEQ {
		return opinion <= c.Value
	}

	return opinion == c.Value
}

// ConditionFollower is met when the npc being talked to has a follower assignment. A non-empty
// LeaderID requires them to be following that specific character; empty means following anyone.
// Dialog profiles can negate it with ConditionNOT to show a "follow me" topic only to free npcs.
type ConditionFollower struct {
	LeaderID id.CharacterStateID
	FollowID string // if checking for a specific type of follow relationship, use this ID.
}

func (c ConditionFollower) IsMet(ctx defs.ConditionContext) bool {
	leader, followID := ctx.GetNPCFollowerLeader()
	if c.LeaderID == "" {
		return leader != ""
	}
	if c.FollowID != "" {
		if c.FollowID != followID {
			return false
		}
	}
	return leader == c.LeaderID
}

type ConditionSeenTopic struct {
	TopicID defs.TopicID
}

func (c ConditionSeenTopic) IsMet(ctx defs.ConditionContext) bool {
	return ctx.HasSeenTopic(c.TopicID)
}

// ConditionNPCOfferingSurrender is met when the npc being talked to has a surrender offer on the table,
// so a dialog profile can route the player into it.
type ConditionNPCOfferingSurrender struct{}

func (c ConditionNPCOfferingSurrender) IsMet(ctx defs.ConditionContext) bool {
	return ctx.IsNPCOfferingSurrender()
}

// ConditionTime is for checking the time of day; it is NOT for GameTime; anything related to GameTime should be handled
// elsewhere, via things like scheduled events, quest stages, etc.
// If Before and After are left unset, assumes a condition of "Equals"
type ConditionTime struct {
	Hour   int
	Before bool // less than check
	After  bool // greater than check
	GEQ    bool
	LEQ    bool

	// hour is between the hours in the tuple.
	// values in tuple (A, B) are evaluated as: A <= gt < B
	// second value is allowed to spill into the next day if needed; in such a case, use values greater than 23
	// (e.g. 24 = next day midnight/0, 25 = next day 1 AM)
	Between [2]int
}

func (c ConditionTime) IsMet(ctx defs.ConditionContext) bool {
	gt := ctx.GetGameTime()

	if c.Between[0] != 0 || c.Between[1] != 0 {
		utils.PanicAssert(!c.Before && !c.After && !c.GEQ && !c.LEQ, "invalid time condition")
		a := c.Between[0]
		b := c.Between[1]
		utils.PanicAssert(a >= 0 && a < 24, "invalid between range")
		utils.PanicAssert(b >= 0 && b < 48, "invalid between range")
		nextDay := b > 23
		if nextDay {
			// time range goes into next day
			b -= 24
			return gt.Hour() >= a || gt.Hour() < b
		}
		// both hours are in same day
		utils.PanicAssert(a < b, "invalid between range")
		return gt.Hour() >= a && gt.Hour() < b
	}

	if c.Before {
		utils.PanicAssert(!c.After && !c.GEQ && !c.LEQ, "invalid time condition")
		return gt.Hour() < c.Hour
	}
	if c.After {
		utils.PanicAssert(!c.GEQ && !c.LEQ, "invalid time condition")
		return gt.Hour() > c.Hour
	}
	if c.GEQ {
		utils.PanicAssert(!c.LEQ, "invalid time condition")
		return gt.Hour() >= c.Hour
	}
	if c.LEQ {
		return gt.Hour() <= c.Hour
	}
	return gt.Hour() == c.Hour
}

// ConditionPersuadeAttempt is for performing a persuasion attempt in dialog. The condition is evaluated as "true"
// if the persuasion attempt succeeds. The persuasion system (defined by the game project) is expected to handle enacting
// the world effects related to the success of the persuasion attempt (e.g. increasing opinion, changing gold between characters, etc).
// This is just a way to plug into and execute that system and get the result, for the purpose of controlling dialog flow related to the outcome.
type ConditionPersuadeAttempt struct {
	Type defs.PersuasionType
	// argument to be passed along with the persuasion attempt (e.g. gold amount for a bribe)
	Arg any
}

func (c ConditionPersuadeAttempt) IsMet(ctx defs.ConditionContext) bool {
	return ctx.PersuadeAttempt(c.Type, c.Arg)
}
