package datamanager

import (
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/state"
)

func (dataman *DataManager) NewItemState(itemID id.ItemID, quantity int) *state.ItemState {
	if quantity <= 0 {
		panic("quantity <= 0")
	}
	itemDef := dataman.ItemDefs.Get(itemID)
	is := state.ItemState{
		DefID:      itemID,
		Durability: itemDef.MaxDurability,
		Quantity:   quantity,
	}
	return &is
}

func (dataman *DataManager) GetInitialStateDef(itemID id.ItemID, quantity int) defs.ItemInitialStateDef {
	itemDef := dataman.ItemDefs.Get(itemID)
	return defs.ItemInitialStateDef{
		DefID:      itemID,
		Quantity:   quantity,
		Durability: itemDef.MaxDurability,
	}
}
