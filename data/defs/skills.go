package defs

import (
	"fmt"
	"time"

	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/logz"
)

type (
	AttributeID    string
	SkillID        string
	TraitID        string
	CultureGroupID string
	CultureID      string
	DriveID        string

	// BaseDamage represents the base damage value an item has, before any skills, protection or other factors have been processed
	BaseDamage float64
	// BaseProtection represents the base protection value an item has, before any skills or other factors have been processed
	BaseProtection float64
	// RealDamage represents derived damage after weapon/character factors are applied, but before armor mitigation.
	RealDamage float64
	// RealProtection represents derived protection after skills and condition are applied.
	RealProtection float64
	// FinalDamage represents the damage actually dealt to a target, after armor mitigation.
	FinalDamage float64
)

// LevelSystemParameters defines all the parameters that are used in calculating anything to do with our level system, such as:
//
// - How character levels are calculated from a character's skill levels.
//
// - Base attribute values, and how attributes grow alongside their governed skills.
//
// There are, of course, other things that can boost or decrease these things, but these are the basic parameters that are involved
// at the system level, and before anything else (culture buffs, etc) are factored in.
// Here, we are mainly concerned with deterministic parts of calculating levels and/or approximating level values for generating leveled NPCs.
type LevelSystemParameters struct {
	// Skill Parameters

	// "Skill Counts": how many total skills there are in each category. This is not something you would "toggle"; You just plug in the actual values for
	// how many major skills and minor skills there are, and the rest would be misc skills.
	MajorCount, MinorCount, MiscCount int

	// "Rates": an actual "expectation" of the rate at which skills of different categories would increase per level.
	// Important: This represents a change on *each skill* in a category - NOT a total number of skill increases.
	// So, if you set this to X, each skill in the category would be expected to increase by X.
	// To formulate in terms of "total skill increases in a category", calculate by dividing that number by the number of skills in the category.
	// We don't actually apply these rates directly - they are just used in calculating the K constant, which describes essentially a "standard XP per level".
	// So, these control "how much weighted gain equals one level".
	// Higher rates => slower leveling up, lower rates => faster leveling up.
	MajorRate, MinorRate, MiscRate float64

	// "Weights": defines the "weight" of a skill increase for a skill category. A higher weight means that skill increase gives more progress towards a level-up.
	// These don't need to add up to 1; they can be different values, like 1, 3, and 5. they just serve to give different amounts of influences to different skill categories.
	// "How fast different categories level you up" and "How strongly they influence attributes"
	MajorWeight, MinorWeight, MiscWeight float64

	// "Bases": the base skill level for a skill of this class (at character level 1)
	MajorBase, MinorBase, MiscBase int

	// Attribute Parameters

	// What the baseline is for all attributes (at level 1)
	AttributeBase int

	// A rate in which an attribute "grows" as one of its related skills increases. Should be a small value, since we don't want attributes to increase with its
	// skills on a 1-to-1 basis. Planned to be used in giving the player extra points they could assign to attributes on level-up (like how morrowind gives extra points).
	// If too low, attributes may lag behind skills. If too high, attributes may inflate too fast.
	// Note: a skill being "major" or "minor" has no impact on this attribute growth process.
	// Suggestion: 0.3 ~ 0.5
	AttributeGrowth float64

	// How much of a bonus is given to an attribute when it is designated as "favored" in a class.
	FavoredBonus int

	CalculateMaxHealth  func(map[AttributeID]int) int
	CalculateMaxStamina func(map[AttributeID]int) int

	// "XP curve": how much XP a skill needs to go from one level to the next.
	XPToNextSkillLevel func(currentLevel int) int

	// Cap on the level a skill can rach through XP gains (i.e. how high a "base" level can get).
	// Net skill levels can still exceed this through modifiers
	SkillLevelCap int
}

type WeaponInfo struct {
	ID         id.ItemID
	Condition  float64
	WeaponType SkillID

	// Unarmed attack fields

	UnarmedAttack       bool
	UnarmedAttackDamage RealDamage
}

type AttackerInfo struct {
	Attrs  map[AttributeID]int
	Skills map[SkillID]int
}

// CombatSystemCalc includes all necessary functions to handle combat related calculation.
type CombatSystemCalc interface {
	// Functions for calculating damage. Includes:
	// 	- weaponID: for knowing which specific weapon was used (in case specific weapons have special cases)
	// 	- weaponType: in case specific weapon types behave differently in the calculation

	// Calculates how much damage a melee weapon does, before armor mitigation.
	MeleeWeaponDamage(mult float64, weaponInfo WeaponInfo, attackerInfo AttackerInfo) RealDamage
	// Determines the damage multiplier of a power attack based on how long the attack was charged.
	// chargeDuration is the length of time the attack was held in its wind-up; a minimal (uncharged)
	// attack should return the base multiplier of 1.0.
	PowerAttackMultiplier(chargeDuration time.Duration) float64
	// Calculates how much damage a ranged weapon does, before armor mitigation.
	RangedWeaponDamage(weaponID id.ItemID, condition float64, mult float64, weaponType SkillID, attrs map[AttributeID]int, skills map[SkillID]int) RealDamage
	// Calculates how much protection a single piece of armor provides.
	ArmorProtection(armorID id.ItemID, condition float64, armorType SkillID, attrs map[AttributeID]int, skills map[SkillID]int) RealProtection
	// Performs the final calculation to determine the damage actually dealt to an entity. totalRealProtection is the sum
	// of all RealProtection values of all worn armor by the defender. The result is post-mitigation damage.
	CalculateFinalDamage(realDamage RealDamage, totalRealProtection RealProtection) FinalDamage

	// Calculates how much durability a weapon loses from landing a hit on a target.
	// targetRealProtection is the total real armor protection of the target that was hit.
	WeaponDurabilityLoss(targetRealProtection RealProtection) float64

	// Calculates whether a single piece of armor takes wear from an unblocked hit, and how much
	// durability it loses if it does. itemBaseProtection is the base (authored) protection of that
	// one armor item, and totalBaseProtection is the sum of base protections over all equipped armor.
	// attackRealDamage is the raw (pre-mitigation) damage of the attack.
	ArmorDurabilityLoss(itemBaseProtection, totalBaseProtection BaseProtection, attackRealDamage RealDamage) (tookWear bool, wearAmount float64)

	// Calculates how much durability a shield loses from a successful active block. attackRealDamage is
	// the raw (pre-mitigation) damage of the blocked attack.
	ShieldBlockDurabilityLoss(attackRealDamage RealDamage) float64

	// ShouldFlee is used to determine if an NPC should flee from combat at any given moment.
	// It is called throughout the duration of combat, until either combat ends or transitions to a Flee or Surrender state.
	// If this returns true at any point during combat, the NPC will switch to fleeing.
	//
	// Both self and the enemies are passed in already resolved, because this runs every tick and
	// resolving a character state is not cheap (it clones the skill/attribute maps and walks every
	// trait). The engine builds these once per engagement and refreshes them in place; see
	// world/npc.combatProfile.
	//
	// Note this says nothing about willingness to flee at all: characters flagged NeverFlee on their
	// CharacterDef or ClassDef are a hard override, and the engine short-circuits them before ever
	// calling this. See characterstate.NeverFlees.
	ShouldFlee(self CombatProfile, combatInfo CombatInfo) bool

	// ShouldPursue decides whether this character would keep fighting an enemy who has started
	// running, rather than letting them go.
	//
	// It is asked per enemy, and only ever about a fleeing one: a character standing their ground is
	// never a pursuit question. otherStandingEnemies counts the character's *other* enemies who are
	// still standing, excluding the one being asked about, so the call reads as "how much else is
	// there to deal with first?"
	//
	// Returning false doesn't mean the fight is over -- only that this character won't extend it by
	// giving chase. An NPC with nothing left worth pursuing should stop fighting, but the fight itself
	// ends when its combatants leave, not when they decline to chase.
	//
	// As with ShouldFlee, willingness to act is decided by the game project; the engine only asks.
	ShouldPursue(self CombatProfile, enemy CombatProfile, otherStandingEnemies int) bool
}

// CombatInfo gives contextual information about the active combat situation that the NPC is involved in
type CombatInfo struct {
	Enemies []CombatProfile

	// Allies is this character's own side, minus themselves, that are still standing.
	//
	// Profiles rather than a count, symmetric with Enemies: what an ally is *like* -- a healer, a
	// shield-bearer, the strongest fighter present -- is something a game project may reasonably want
	// when deciding whether to keep fighting, and the engine shouldn't decide for them that a bare
	// count is enough. It costs more to assemble than an int would, but the session's profile cache
	// means each ally resolves once per fight rather than once per observer asking.
	//
	// Dead and unloaded allies are excluded, so len(Allies) == 0 means genuinely alone.
	Allies []CombatProfile
}

// CombatIntent describes what an individual combatant is trying to accomplish by fighting.
//
// Per-combatant rather than per-side, on purpose: a victim defending themselves and a bystander who
// intervened to help them are on the same side of the same fight with genuinely different goals, and
// should behave differently as a result. A defending peasant has no reason to chase a fleeing
// attacker; a bandit attempting a robbery has every reason to.
//
// Intent is deterministic and set by whatever started the fight -- a robber's task confronting someone
// who won't hand over their purse joins with IntentRob, being attacked joins with IntentSelfDefense.
// It is deliberately NOT derived from personality or drives: how someone fights is a fact about the
// situation, while how they react to an enemy fleeing is a matter of character, and conflating the two
// would let a timid NPC talk itself out of being attacked.
//
// This lives in defs rather than the combat package because CombatProfile carries one for game-side
// calculations to read. The combat package aliases it, so fight code still says defs.IntentKill.
type CombatIntent string

const (
	IntentSelfDefense CombatIntent = "self-defense" // defending themselves; has no reason to pursue
	IntentProtect     CombatIntent = "protect"      // protecting someone else
	IntentKill        CombatIntent = "kill"         // intends to kill
	IntentRob         CombatIntent = "rob"          // intends to rob; fights until killed or surrendered
)

// CombatProfile is a resolved snapshot of one combatant's fighting ability plus their current
// condition. Most of it doesn't change during a fight, so the engine resolves it once per engagement
// and reuses it; the fields that do move (Health, Fleeing) are refreshed in place.
//
// The split matters for game-side calculations: Skills, Attributes, and Drives are settled for the
// duration of a fight, while Fleeing can flip several times as people break and re-engage. Reading a
// stale Fleeing would make a pursuit decision based on where the fight was a moment ago.
type CombatProfile struct {
	ID              id.CharacterStateID
	SkillLevels     map[SkillID]int
	AttributeLevels map[AttributeID]int

	// Drives are the character's net personality drives, as produced by their traits. 0 means average,
	// and negative reads as the inverse of the drive's name. See characterstate.GetNetDrives for the
	// exact semantics.
	Drives map[DriveID]int

	// Health and MaxHealth are current; only MaxHealth is fixed for the engagement.
	Health    int
	MaxHealth int

	// Fleeing reports whether this combatant is currently running from the fight. Unlike everything
	// else here this is live state, so it's refreshed on every read rather than resolved once.
	Fleeing bool

	// Intent is what this combatant is trying to accomplish. Empty for the player, who isn't bound by
	// an intent the way an NPC is.
	Intent CombatIntent
}

type (
	SkillCategory string
	ClassDefID    string
)

type ClassDef struct {
	ID                ClassDefID
	Name              string
	SkillCategories   map[SkillID]SkillCategory
	FavoredAttributes []AttributeID

	// if true, characters of this class will never flee combat. Checked by the engine as a hard override,
	// and OR'd with CharacterDef.NeverFlee (either one being true is enough).
	//
	// This is the right place for a rule that holds for a whole kind of person -- every soldier holds the
	// line -- rather than for one specific individual, which is what CharacterDef.NeverFlee is for.
	//
	// Optional: absent from JSON means false, so existing class defs are unaffected.
	NeverFlee bool
}

type AttributeDef struct {
	ID          AttributeID
	DisplayName string
	Description string
}

type SkillDef struct {
	ID                  SkillID
	DisplayName         string
	GoverningAttributes []AttributeID
	Description         string
}

// Trait : represents part of an entity's personality, background, or some other piece of information about it that has associated buffs and debuffs.
// The concept of "traits" is more or less from Crusader Kings 2, but we are running with the idea and expanding on it in some ways.
// But anyway, a trait can boost or decrease an entity's skills, change opinion/disposition of other entities, etc.
// Since we want traits to be very flexible, we will define it as an interface. That way, it can be defined to really do whatever you want.
type Trait struct {
	ID               TraitID
	Name             string
	Description      string
	TilesetSrc       string
	TileID           int
	ConflictTraitIDs []TraitID // which traits this trait conflicts with (and thus cannot be had together by a single character)
	SkillChanges     map[SkillID]int
	AttributeChanges map[AttributeID]int
	Drives           map[DriveID]int

	// Opinion modifiers: how other characters' opinions are modified by a character that has this trait
	// (positive = other character likes trait-holder more; negative = other characters like trait-holder less)

	SameTraitOpinionModifier   OpinionModifier             // how opinion is modified for characters that share this same trait
	OtherTraitOpinionModifiers map[TraitID]OpinionModifier // how this trait modifies the opinion of characters with certain traits towards this trait-holder
}

func (t Trait) Validate() {
	if t.ID == "" {
		panic("id is empty")
	}
	if t.Name == "" {
		panic("name is empty")
	}
	if t.Description == "" {
		logz.Panicln(t.Name, "description is empty")
	}
	if t.TilesetSrc == "" {
		logz.Panicln(t.Name, "tilesetSrc is empty")
	}
	if t.TileID < 0 {
		logz.Panicln(t.Name, "tileID is negative...")
	}
}

// OpinionFactors are factors that can be considered when calculating opinion modifiers.
type OpinionFactors struct {
	TraitIDs   []TraitID
	CultureID  string
	Skills     map[SkillID]int
	Attributes map[AttributeID]int
}

// DriveDef defines a personality drive: a quality of the character that biases particular decisions.
type DriveDef struct {
	ID          DriveID
	DisplayName string
	Description string
}

// CultureGroupDef is the definition of a Culture "Group". A Culture Group is a larger grouping of different cultures that
// all share a common origin or larger identity. A good example is the "Celtic" cultural group; there are various sub-cultures within
// that are distinct enough to deserve an explicit culture def, but they are still largely considered part of a similar shared culture group in the game.
// It also opens up the possibility of making future "cosmetic" culture variants. For example if we wanted a special quest to have "Scottish raiders",
// We can just make a new CultureDef that relies entirely on the existing Celtic Culture Group for its skill and attribute mods, but has a cosmetic "Scottish" label.
// It also just makes it easier to add new culture variants without feeling like you're creating an entirely new culture.
//
// Notes:
//
// - CultureGroup should define the **bulk** of Attribute and Skill mods. CultureDef is only an optional modification.
type CultureGroupDef struct {
	ID          CultureGroupID
	DisplayName string
	Description string

	AttrMods  map[AttributeID]int
	SkillMods map[SkillID]int

	// baseline opinion modifiers towards other culture groups (from this one)
	OtherGroupOpinions map[CultureGroupID]OpinionModifier
}

// CultureDef is an individual Culture that a character can be. All culture defs are part of a larger "culture group" umbrella.
// If there are multiple cultures inside of a culture group, each individual culture def can serve to alter them in small ways
// to differentiate themselves from each other. If a culture is the only one in a group, then all the modifications can be done in the culture group.
type CultureDef struct {
	ID          CultureID
	GroupID     CultureGroupID
	DisplayName string
	Description string

	AttrMods  map[AttributeID]int
	SkillMods map[SkillID]int

	// baseline opinion modifiers towards other cultures (from this one).
	// Most of this is handled at the Culture Group level; but if within a culture group there is some small modifiers you want to add,
	// you can put them here.
	OtherCultureOpinions map[CultureID]OpinionModifier
}

type OpinionModifier struct {
	Mod    int
	Reason string
	Until  *clock.GameTime
}

func (om OpinionModifier) String() string {
	return fmt.Sprintf("%+d %s", om.Mod, om.Reason)
}
