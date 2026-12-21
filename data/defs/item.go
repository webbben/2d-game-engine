package defs

import (
	"math/rand"

	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/utils"
)

type (
	ItemType string
)

const (
	TypeWeapon     ItemType = "WEAPON"
	TypeBodywear   ItemType = "BODYWEAR"
	TypeHeadwear   ItemType = "HEADWEAR"
	TypeFootwear   ItemType = "FOOTWEAR"
	TypeAmulet     ItemType = "AMULET"
	TypeRing       ItemType = "RING"
	TypeAmmunition ItemType = "AMMUNITION"
	TypeAuxiliary  ItemType = "AUXILIARY"
	TypeConsumable ItemType = "CONSUMABLE"
	TypeMisc       ItemType = "MISC"
	TypeCurrency   ItemType = "CURRENCY"
	TypeKey        ItemType = "KEY"
	TypeBook       ItemType = "BOOK"
)

type ItemDef struct {
	ID          id.ItemID
	Name        string
	Description string
	Type        ItemType
	// skill that governs this item in its usage; e.g. "long blade", "heavy armor", etc.
	// only needed for items that are equipped as armor or weapons.
	GoverningSkill id.SkillID
	Value          int
	Weight         float64
	MaxDurability  float64
	Groupable      bool

	TileImgTilesetSrc string // tileset where tile image is found
	TileImgIndex      int    // index of tile image in tileset

	// wearable item properties
	// Note: SelectedPartDef has ID, but purposely not using a central datamanager since only body parts (not items) are stored there.
	// I guess this works out since this is an item def, and so it serves as a central place to define something.

	BodyPartDef *SelectedPartDef // made it a pointer so it can be nil-able
	ArmsPartDef *SelectedPartDef // arms move independently from the body, to allow specific action animations (swinging sword, holding aux item, etc) while sitting or riding horse.

	// Item-type specific fields

	// Key

	LockIDs []string // the lockIDs that this key can unlock

	// Weapon

	Damage    BaseDamage
	FxPartDef *SelectedPartDef
	SwingSFX  id.SoundID // sound effect played when this weapon swings

	// Armor (body/head/footwear, shield auxes, etc)

	Protection BaseProtection // amount of protection this piece of armor gives
	HitSFX     id.SoundID     // sound effect played when this armor is hit

	// Book

	BookID id.BookID // if this is a book, set this to the book ID

	// Effects

	// consumable items can set an effect here. panics if item is not "consumable" type.
	ConsumeEffect *EntityEffect

	EmitsLight *LightDef // if set, this light will be emitted if the item is equipped by an entity
}

func (id ItemDef) Validate() {
	if id.Name == "" {
		panic("item has no name")
	}
	if id.ID == "" {
		logz.Panicf("[%s] item has no ID", id.Name)
	}
	if id.Value < 0 {
		logz.Panic("value is less than 0" + "(" + string(id.ID) + ")")
	}
	if id.Description == "" {
		logz.Panic("item has no description" + "(" + string(id.ID) + ")")
	}
	if id.TileImgTilesetSrc == "" {
		logz.Panic("item has no tileset source for tile image" + "(" + string(id.ID) + ")")
	}
	if id.MaxDurability != 0 && id.Groupable {
		logz.Panic("items with durability cannot be groupable" + "(" + string(id.ID) + ")")
	}
	if id.Type == "" {
		logz.Panic("item has no type" + "(" + string(id.ID) + ")")
	}
	if id.Type == TypeBodywear || id.Type == TypeHeadwear || id.Type == TypeFootwear || id.Type == TypeAuxiliary || id.Type == TypeWeapon {
		if id.BodyPartDef == nil {
			logz.Panic("item is a visible equipable item, but no bodyPartDef is set" + "(" + string(id.ID) + ")")
		}
	} else if id.BodyPartDef != nil {
		logz.Panic("item is not a visible equipable item, but it has a defined bodyPartDef" + "(" + string(id.ID) + ")")
	}
	if id.Type == TypeBodywear {
		if id.BodyPartDef == nil {
			logz.Panic("bodywear must have a body part def" + "(" + string(id.ID) + ")")
		}
		if id.ArmsPartDef == nil {
			logz.Panic("bodywear must have an arms part" + "(" + string(id.ID) + ")")
		}
	} else if id.Type == TypeHeadwear {
		if id.BodyPartDef == nil {
			logz.Panic("headwear must have a body part def" + "(" + string(id.ID) + ")")
		}
		if id.ArmsPartDef != nil {
			logz.Panic("headwear must NOT have an arms component. that is only for bodywear." + "(" + string(id.ID) + ")")
		}
	}
}

func (def ItemDef) IsEquipable() bool {
	switch def.Type {
	case TypeBodywear, TypeHeadwear, TypeFootwear, TypeWeapon, TypeAmulet, TypeRing, TypeAmmunition, TypeAuxiliary:
		return true
	default:
		return false
	}
}

// ItemInitialStateDef is for defining an initial state for an item, for places such as chests or NPC inventories.
type ItemInitialStateDef struct {
	DefID      id.ItemID
	Quantity   int
	Durability float64
}

// InitialStandardInventoryDef is for defining the initial state for a character's inventory; what their inventory is when they first spawn
// into the game on starting a new game.
type InitialStandardInventoryDef struct {
	CoinPurse      []*ItemInitialStateDef
	InventoryItems []*ItemInitialStateDef

	EquipedHeadwear  *ItemInitialStateDef
	EquipedBodywear  *ItemInitialStateDef
	EquipedFootwear  *ItemInitialStateDef
	EquipedAmulet    *ItemInitialStateDef
	EquipedRing1     *ItemInitialStateDef
	EquipedRing2     *ItemInitialStateDef
	EquipedAmmo      *ItemInitialStateDef
	EquipedAuxiliary *ItemInitialStateDef
	EquipedWeapon    *ItemInitialStateDef
}

// A HarvestYieldDef defines the behavior of a harvest object, determining what items it yields,
// the regeneration rate (if any), etc.
type HarvestYieldDef struct {
	ID                       id.HarvestYieldID
	ItemID                   id.ItemID
	QuantityMin, QuantityMax int

	// this can be used to support more complex logic in determining which items and what quantity is yielded.
	// if defined, this is used and the other item/quantity fields are ignored.
	YieldFunc func() (int, id.ItemID)

	// The number of in-game days until this yield regerates and can be harvested again.
	// If nil, this yield is never regenerated.
	RegenDays *int
}

func (y HarvestYieldDef) Validate() {
	logz.Silent("HarvestYieldDef", "validate", y.ID)
	if y.YieldFunc != nil {
		utils.PanicAssert(y.ItemID == "", "both yield func and itemID are defined")
		utils.PanicAssert(y.QuantityMin == 0 && y.QuantityMax == 0, "quantity min and max are defined while a yield func is defined")
	} else {
		utils.PanicAssert(y.ItemID != "", "no item ID set")
		// min == max is allowed (fixed quantity); the total yield just can't be zero
		utils.PanicAssert(y.QuantityMin >= 0 && y.QuantityMax >= y.QuantityMin && y.QuantityMax > 0,
			"quantity min and max are invalid")
	}
	if y.RegenDays != nil {
		utils.PanicAssert(*y.RegenDays > 0, "regen days invalid")
	}
}

func (y HarvestYieldDef) GetYield() (int, id.ItemID) {
	if y.YieldFunc != nil {
		return y.YieldFunc()
	}

	// between min and max, inclusive of both
	quant := rand.Intn(y.QuantityMax-y.QuantityMin+1) + y.QuantityMin
	return quant, y.ItemID
}

// EntityEffectContext contains functions for applying effects to a character.
// Simple effects would be something like changing skills or attributes,
// but in the future I might make an effect that could paralyze a character, for example.
type EntityEffectContext interface {
	ModSkill(target id.CharacterStateID, skillID id.SkillID, mod int)
	ModAttribute(target id.CharacterStateID, attrID id.AttributeID, mod int)
}

// EntityEffect defines an effect that can be applied to a character.
type EntityEffect interface {
	Apply(target id.CharacterStateID, ctx EntityEffectContext)
	GetID() id.EntityEffectID
}
