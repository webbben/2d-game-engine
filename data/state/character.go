// Package state defines stately state in a stateful estate
package state

import (
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/logz"
)

type CharacterState struct {
	// Name, Identity

	DisplayName         string                // the actual name of the entity, as displayed in game to players
	ID                  id.CharacterStateID   // the unique identifier of this entity (not usually seen by players - only by developers)
	DefID               id.CharacterDefID     // the ID of the characterDef used for creating this character state originally. Use this to look things up like which dialogProfileID to use.
	IsPlayer            bool                  `json:"-"` // flag indicating if this entity is the player RUNTIME
	Temp                bool                  // if true, then this character state is not meant to be saved long term, and will not be persisted after a play session ends.
	Roles               map[defs.RoleID]bool  // which roles this character currently has
	Knowledge           map[defs.TopicID]bool // specific knowledge this character has. mainly impacts dialog, giving the player access to certain topics.
	RetiredDialogTopics map[defs.TopicID]bool // dialog topics that have been retired and are no longer visible to the player

	SocialRank defs.SocialRank // the social rank this character currently has

	// Active opinion modifiers towards different characters
	OpinionMods map[id.CharacterStateID][]defs.OpinionModifier

	// Bed Location

	HomeMapID    id.MapID // ID of the map that represents this character's home
	HomeMapBedID int      // object ID that represents the bed, in the home map

	CurrentMap id.MapID // the map that the character is currently in. Mainly used for NPCs since they may not be in the same map as the player.

	// overrides: things that are customly set in this character state, rather than relying on the character def
	OverrideDialogProfileID defs.DialogProfileID
	OverrideScheduleID      defs.ScheduleID

	// Inventory and items
	// Each InventoryItem slot represents an actual individual item slot in the inventory.
	// Equiped armor, weapon, rings, amulets, arrows, etc all have their own specific slots.
	// Other inventory items just go in the array.
	// Note: as of now, we are not doing the "top level scrollable items row" concept that you see in Minecraft or SDV.
	// Could implement that later, but for now there are just specific slots for equipped items, and then an array of items for the rest of your inventory.

	StandardInventory

	// Attributes, Skills
	// The "Base" levels below are the real, unmodified levels for this character. They are initialized by the character def on character creation.
	// To get the "full" level values, you need to include things like favored attribute bonuses, trait modifiers, etc.

	BaseAttributes map[defs.AttributeID]int // Base attribute levels (not including modifiers from traits, etc)
	BaseSkills     map[defs.SkillID]int     // Base skill levels (not including modifiers from traits, etc)
	Traits         []defs.TraitID

	SkillXP        map[defs.SkillID]int // Skill XP progression
	PendingLevelUp bool                 // if true, that means this character is ready for a level up

	// LevelUpWeight tracks weighted skill-level-up progress towards the next character level up.
	// Each skill level-up adds the weight of its category (major/minor/misc).
	// Crossing the K constant (see skills.CalculateK) marks a level-up as pending.
	//
	// Note: we don't need to store an actual Level field, because that can be calculated deterministically with LevelUpWeight and the K constant
	// (so, we don't reset this value on each level up; it just keeps getting bigger as the character continues to level up)
	LevelUpWeight float64

	// tracks which skills have leveled up since the last completed character level up (used to determine level-up attribute increases)
	SkillLevelUps map[defs.SkillID]int

	Health     int
	MaxHealth  int
	Stamina    int
	MaxStamina int

	// if set, this character is formally marked as dead.
	// Note: if you are dealing with an entity and want to know if its dead, check entity.IsDead instead, since there
	// could be a single tick window where this is out of sync (health is <= 0, but Dead not set yet).
	Dead bool

	LeaderID id.CharacterStateID // if set, this character is a follower of another character.
	// used for giving a follow relationship a specific ID.
	// Not required, but useful to differentiate different follower relationships, in case a character can be more than one type of follower.
	FollowID string
}

// WalkSpeed returns a walking speed, calculated by character stats (chiefly Agility)
// value should be a TileSize / NumFrames calculation (probably? this was originally suggested by ChatGPT a while back)
func (cs CharacterState) WalkSpeed() float64 {
	// TODO: calculate walk speed
	return 1.0
}

func (cs CharacterState) RunSpeed() float64 {
	// TODO: calculate run speed
	return 2.0
}

func (cs CharacterState) Validate() {
	if cs.ID == "" {
		logz.Panicln(cs.DisplayName, "entity ID must not be empty!")
	}
	if cs.DisplayName == "" {
		logz.Panicln(cs.DisplayName, "entity displayName must not be empty!")
	}
	if cs.WalkSpeed() == 0 {
		logz.Panicln(cs.DisplayName, "walk speed is 0")
	}
	if cs.RunSpeed() == 0 {
		logz.Panicln(cs.DisplayName, "run speed is 0")
	}
	if cs.WalkSpeed() == cs.RunSpeed() {
		logz.Panicln(cs.DisplayName, "run speed and walk speed are the same:", cs.RunSpeed())
	}
	if len(cs.InventoryItems) == 0 {
		logz.Panicln(cs.DisplayName, "inventory size is 0")
	}

	cs.StandardInventory.Validate()
}

func (cs *CharacterState) UnequipHeadwear() {
	if cs.EquipedHeadwear == nil {
		logz.Panicln(cs.DisplayName, "tried to unequip headwear, but equiped headwear is nil")
	}

	cs.EquipedHeadwear = nil
}

func (cs *CharacterState) UnequipFootwear() {
	if cs.EquipedFootwear == nil {
		logz.Panicln(cs.DisplayName, "tried to unequip footwear, but equiped footwear is nil")
	}

	cs.EquipedFootwear = nil
}

func (cs *CharacterState) UnequipBodywear() {
	if cs.EquipedBodywear == nil {
		logz.Panicln(cs.DisplayName, "tried to unequip bodywear, but equiped bodywear is nil")
	}

	cs.EquipedBodywear = nil
}

func (cs *CharacterState) UnequipAuxiliary() {
	if cs.EquipedAuxiliary == nil {
		logz.Panicln(cs.DisplayName, "tried to unequip auxiliary, but equiped auxiliary is nil")
	}

	cs.EquipedAuxiliary = nil
}

func (cs *CharacterState) UnequipWeapon() {
	if cs.EquipedWeapon == nil {
		logz.Panicln(cs.DisplayName, "tried to unequip weapon, but equiped weapon is nil")
	}

	cs.EquipedWeapon = nil
	// cs.Body.RemoveWeapon()
}
