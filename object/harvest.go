package object

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/tiled"
	"github.com/webbben/2d-game-engine/tiled/properties"
	"github.com/webbben/2d-game-engine/utils"
)

type Harvest struct {
	harvestedFrame *ebiten.Image
	harvested      bool
	yieldID        id.HarvestYieldID
}

func (obj *Object) loadHarvestObject(objectInfo tiled.ObjectInfo) {
	utils.PanicAssert(objectInfo.Tileset != nil, "objectInfo.Tileset was nil")

	harvestedFrameID, found := properties.GetIntProperty(properties.PropHarvestedID, objectInfo.AllProps)
	if !found {
		logz.Panic("harvest object had no harvested frame ID")
	}
	yieldID, found := properties.GetStringProperty(properties.PropHarvestYieldID, objectInfo.AllProps)
	if !found {
		logz.Panic("harvest object had no yield ID")
	}

	obj.Harvest = Harvest{
		harvestedFrame: tiled.GetTileImage(objectInfo.Tileset.Source, harvestedFrameID, true),
		yieldID:        id.HarvestYieldID(yieldID),
	}
}

// SyncHarvestState syncs the object's visual harvest state from its map state;
// called when the object is added to an active map, so a harvest taken in an
// earlier session renders with the harvested frame after a reload.
func (obj *Object) SyncHarvestState(harvested bool) {
	utils.PanicAssert(obj.Type == TypeHarvest, "object isn't harvest")
	obj.Harvest.harvested = harvested
}

func (obj *Object) activateHarvest() ObjectUpdateResult {
	utils.PanicAssert(obj.Type == TypeHarvest, "object isn't harvest")

	// get harvest state from map state
	mapState := obj.dataman.MapStates.Get(obj.mapID)
	for _, harvestState := range mapState.HarvestObjects {
		if harvestState.ID == obj.ID {
			if harvestState.Harvested {
				return ObjectUpdateResult{}
			}
			harvestState.Harvested = true
			obj.Harvest.harvested = true
			// get yield
			yieldDef := obj.dataman.HarvestYieldDefs.Get(obj.Harvest.yieldID)

			if yieldDef.RegenDays != nil {
				// schedule regeneration for this many in-game days from now
				nextRegen := obj.World.GetCurrentGameTime()
				nextRegen.AddTime(clock.GameDuration(*yieldDef.RegenDays) * clock.Day)
				harvestState.NextRegen = &nextRegen
			}

			quantity, itemID := yieldDef.GetYield()
			if quantity == 0 {
				return ObjectUpdateResult{}
			}
			return ObjectUpdateResult{
				UpdateOccurred:      true,
				HarvestItemID:       itemID,
				HarvestItemQuantity: quantity,
			}
		}
	}

	// harvest state not found...
	logz.PanicCtx("HarvestObject", "no harvest state with matching ID found.", obj.ID, obj.mapID)

	return ObjectUpdateResult{}
}
