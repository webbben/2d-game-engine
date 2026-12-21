package object

import (
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/audio"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/imgutil/rendering"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/utils"
)

type ObjectUpdateResult struct {
	UpdateOccurred bool // if true, an update happened to the object

	ChangeMapID         id.MapID // if set, change to this map
	ChangeMapSpawnIndex int      // spawn point index to send player to

	// For beds or other "usable" objects

	AlreadyInUse bool // if set, the object is being used by someone else already

	// Signs

	SignBookID id.BookID // if set, a sign was activated; this is the ID that should show in the book session

	// Items

	PickedUpItemObjID int // if an item was picked up, the object ID is set here (which can be used to get the item state from the active map)

	// Harvest

	HarvestItemID       id.ItemID
	HarvestItemQuantity int // if an object was harvested, the result is stored here
}

// Update : blockChanges is just to make sure that no actual changes occur; but, animation changes and stuff can continue.
func (obj *Object) Update(blockChanges bool, hovering bool) ObjectUpdateResult {
	if len(obj.tileData.Frames) > 1 {
		obj.tileData.UpdateFrame()
	}

	obj.PlayerHovering = hovering
	if obj.PlayerHovering && !obj.IsHoverable() {
		logz.Panicln("Object", "object is set to PlayerHovering, but is apparently not hoverable...", obj.ID, obj.Name)
	}

	switch obj.Type {
	case TypeDoor:
		// step-activated doors auto-open when the player steps on them, so
		// blockChanges (cutscenes, etc.) must suppress the door logic itself.
		if !blockChanges {
			return obj.updateDoor()
		}
	case TypeGate:
		// gate and container updates only step their open/close animations,
		// so they run even while changes are blocked (animations are allowed).
		return obj.updateGate()
	case TypeContainer:
		return obj.updateContainer()
	case TypeItem:
		// a dropped item bobs
		if obj.Item.Dropped && obj.Item.drawYOffsetAmp != 0 {
			now := time.Now()
			if !obj.Item.bobLastUpdate.IsZero() {
				obj.Item.bobPhase += now.Sub(obj.Item.bobLastUpdate).Seconds()
			}
			obj.Item.bobLastUpdate = now
			obj.Item.drawYOffset = bobOffset(obj.Item.bobPhase, obj.Item.drawYOffsetAmp)
		}
	}

	if obj.Emitter != nil {
		emitX := obj.xPos + float64(obj.Width/2)
		emitY := obj.yPos + float64(obj.Height/2) + obj.emitterOffsetY
		obj.Emitter.Update(emitX, emitY)
	}

	// ambient sound
	if obj.ambientSoundID != "" {
		if obj.ambientSoundPlaybackID == 0 {
			params := audio.PlaySoundParams{
				Loop:           true,
				FadeInDuration: time.Second,
			}
			obj.ambientSoundPlaybackID = obj.AudioMgr.PlaySound(obj.ambientSoundID, 0.3, params)
			if obj.ambientSoundPlaybackID == 0 {
				logz.Warnln("Object", "failed to play ambient sound:", obj.ambientSoundID, obj.ID, obj.mapID)
			}
		} else {
			volFactor := obj.getVolumeDistFactor(0.3, config.TileSize*10)
			if obj.Type == TypeLight && !obj.Light.On {
				volFactor = 0
			}
			obj.AudioMgr.SetVolumeFactor(obj.ambientSoundPlaybackID, volFactor)
		}
	}

	return ObjectUpdateResult{}
}

func (obj *Object) distToPlayer() float64 {
	r1 := obj.World.GetPlayerRect()
	r2 := obj.GetRect()
	return utils.EuclideanDistCenter(r1, r2)
}

func (obj *Object) getVolumeDistFactor(maxVol float64, maxDist float64) float64 {
	if maxVol == 0 {
		maxVol = 0.5
	}
	if maxDist == 0 {
		maxDist = float64(config.TileSize * 10)
	}
	distToPlayer := obj.distToPlayer()
	distToPlayer = min(distToPlayer, maxDist)
	distToPlayer = distToPlayer / maxDist
	volFactor := 1 - distToPlayer
	return maxVol * volFactor
}

// ObjectActivationParams provides contextual information needed for the logic that handles activating an object.
type ObjectActivationParams struct {
	ActivatorID id.CharacterStateID // the character that is trying to activate the object
	LockIDs     []string            // locks the activator can unlock (has keys, etc)
}

func (obj *Object) Activate(fromX, fromY float64, params ObjectActivationParams) ObjectUpdateResult {
	if !obj.IsActivatable() {
		logz.Panicln("Activate", "tried to activate object that is not activatable")
	}

	logz.Println("Activate Object", "attempting to activate object:", obj.ID, obj.Type, "activated by:", params.ActivatorID)

	// check if object is locked, and if so, ensure the character has the keys
	// (shares the lock-access check with CanBeOpenedBy, so the two can't drift)
	if obj.lockID != "" && !obj.hasLockAccess(params.LockIDs) {
		// door is locked; cannot enter
		// only play it if the player is locked out, not NPCs
		if config.LockedSfx != "" && params.ActivatorID == id.PlayerStateID {
			obj.AudioMgr.PlaySound(config.LockedSfx, 0.5, audio.PlaySoundParams{})
		}
		return ObjectUpdateResult{}
	}

	obj.eventBus.Publish(defs.Event{
		Type: pubsub.EventObjectActivated,
		Data: map[string]any{
			pubsub.DataKey: pubsub.EventObjectActivatedData{
				ObjectType:  string(obj.Type),
				ActivatorID: string(params.ActivatorID),
			},
		},
	})

	switch obj.Type {
	case TypeDoor:
		return obj.activateDoor(params)
	case TypeGate:
		return obj.activateGate()
	case TypeLight:
		return obj.activateLight()
	case TypeBed:
		return obj.activateBed(params)
	case TypeChair:
		return obj.activateChair(params)
	case TypeContainer:
		return obj.activateContainer()
	case TypeSign:
		return obj.activateSign()
	case TypeItem:
		return obj.activateItem()
	case TypeHarvest:
		return obj.activateHarvest()
	}
	return ObjectUpdateResult{}
}

func (obj *Object) collidesWithEntityOrObject() bool {
	return obj.World.RectCollidesWithOthers(obj.GetRect(), "", obj.ID)
}

// nextFrame handles moving to the next animation frame.
// returns true if the end of the animation has been reached.
// if no animation exists, then this returns true without doing anything.
func (obj *Object) nextFrame(forwards bool) (done bool) {
	if time.Since(obj.animLastUpdate) < time.Millisecond*time.Duration(obj.animSpeedMs) {
		return false
	}
	obj.animLastUpdate = time.Now()

	if len(obj.imgFrames) == 0 {
		// no animation? just quit then
		return true
	}

	if forwards {
		if obj.imgFrameIndex == len(obj.imgFrames)-1 {
			return true
		}
		obj.imgFrameIndex++
	} else {
		if obj.imgFrameIndex == 0 {
			return true
		}
		obj.imgFrameIndex--
	}

	if obj.imgFrameIndex < 0 || obj.imgFrameIndex > len(obj.imgFrames)-1 {
		panic("imgFrameIndex out of range")
	}

	return false
}

func (obj *Object) Draw(screen *ebiten.Image, offsetX, offsetY float64) {
	obj.DrawX = (obj.xPos - offsetX) * config.GameScale
	obj.DrawY = (obj.yPos - offsetY) * config.GameScale

	// handle bobbing items
	if obj.Type == TypeItem && obj.Item.Dropped {
		obj.DrawY = (obj.yPos - offsetY + obj.Item.drawYOffset) * config.GameScale
	}

	if len(obj.imgFrames) == 0 {
		return
	}

	img := obj.tileData.CurrentFrame

	// determine which image to show
	if obj.imgFrameIndex > 0 {
		img = obj.imgFrames[obj.imgFrameIndex]
	} else {
		switch obj.Type {
		case TypeLight:
			if !obj.Light.On && obj.Light.LightOffImage != nil {
				img = obj.Light.LightOffImage
			}
		case TypeHarvest:
			if obj.Harvest.harvested {
				utils.PanicAssert(obj.Harvest.harvestedFrame != nil, "harvested frame was nil")
				img = obj.Harvest.harvestedFrame
			}
		}
	}

	ops := ebiten.DrawImageOptions{}
	if obj.PlayerHovering {
		ops.ColorScale.Scale(1.2, 1.2, 1.2, 1)
	}
	if img == nil {
		// Note: this can happen if you added new tileset art, but haven't allowed the tile images to be reloaded on game startup
		logz.Panicln("Draw Object", "img was nil!", "objID:", obj.ID, "imgFrameIndex:", obj.imgFrameIndex, "numFrames:", len(obj.imgFrames), "(try reloading all tile images)")
	}
	rendering.DrawImageWithOps(screen, img, obj.DrawX, obj.DrawY, config.GameScale, &ops)

	if obj.Emitter != nil {
		obj.Emitter.Draw(screen, offsetX, offsetY)
	}
}
