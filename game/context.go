package game

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/data/state"
	"github.com/webbben/2d-game-engine/entity/body"
	"github.com/webbben/2d-game-engine/logz"
)

// PlacePlayerInMap is the same as EnterMap, but for putting the player at a specific position (instead of just at a spawn point).
// Used by the LoadGame flow, since you will be appearing not at a spawn point, but at the position you were in last when the game was saved.
func (g *Game) PlacePlayerInMap(mapID id.MapID, x, y float64, doTransition bool) {
	if g.World == nil {
		panic("world was nil! you can't use this context function if the world doesn't exist yet...")
	}
	g.World.EnterMapAtPosition(mapID, x, y, doTransition)
}

// StartDialogSession starts a dialog session with the given dialog profile ID
func (g *Game) StartDialogSession(dialogProfileID defs.DialogProfileID, charStateID id.CharacterStateID) {
	if charStateID == "" {
		panic("charStateID was empty")
	}
	if g.World == nil {
		panic("world was nil")
	}
	if g.World.ActiveMap == nil {
		panic("active map was nil. we need to be in an active map before starting a dialog")
	}

	g.World.ActiveMap.StartDialog(dialogProfileID, charStateID)
}

// BroadcastEvent is hand-written rather than promoted from the embedded World context because events
// are legitimately used outside the world too (e.g. menus), before the World exists.
func (g *Game) BroadcastEvent(e defs.Event) {
	g.EventBus.Publish(e)
}

func (g *Game) SetGameTime(gt clock.GameTime) {
	g.World.Clock.SetGameTime(gt)
}

// GetMapID is hand-written rather than promoted from the embedded World context so it stays safe to
// call before the world exists (returning "").
func (g *Game) GetMapID() id.MapID {
	if g.World == nil {
		return ""
	}
	if g.World.ActiveMap == nil {
		return ""
	}
	return g.World.ActiveMap.MapID
}

func (g *Game) GetPlayerInventoryRef() *state.StandardInventory {
	if g.World == nil {
		panic("world was nil")
	}
	if g.World.Player == nil {
		panic("player was nil")
	}

	return &g.World.Player.CharacterStateRef.StandardInventory
}

func (g *Game) StartTimeLapse(newTime clock.GameTime) {
	g.World.TimeLapse(newTime)
}

func (g *Game) ShowMiscScreen(scrID defs.ScreenID, params any) {
	if g.World == nil {
		panic("world was nil")
	}

	scr := g.ScreenManager.GetScreen(scrID)

	g.World.ShowMiscScreen(scr, params)
}

func (g *Game) GetHoverTargetInfo() (*defs.NPCInfo, *defs.ObjectInfo) {
	n, obj := g.World.ActiveMap.GetHoverTarget()
	if n != nil {
		info := n.GetInfo()
		return &info, nil
	}
	if obj != nil {
		info := obj.GetInfo()
		return nil, &info
	}

	return nil, nil
}

func (g *Game) GetItemDef(itemID defs.ItemID) defs.ItemDef {
	return g.Dataman.ItemDefs.Get(itemID)
}

func (g *Game) GetEntityAvatar(charStateID id.CharacterStateID, params defs.GetEntityAvatarParams) *ebiten.Image {
	g.requireWorld()

	if params.Direction == 0 {
		// not set; default to Down
		params.Direction = model.Down
	}

	var entBody body.EntityBodySet

	if charStateID == id.PlayerStateID {
		// in case the game is in an inventory menu and entity updates aren't processing, sync the body to state
		g.World.Player.Entity.SyncBodyToState()
		entBody = g.World.Player.Entity.Body
	} else {
		npcRef := g.World.NPCs[charStateID]
		if npcRef == nil {
			logz.Panicln("GetEntityAvatar", "NPC didn't exist:", charStateID)
		}
		entBody = npcRef.Entity.Body
	}

	canvasDx, canvasDy := entBody.CanvasDimensions()
	entityAvatar := ebiten.NewImage(canvasDx, canvasDy)

	entBody.SetDirection(params.Direction)
	entBody.SetAnimation(body.AnimIdle, body.SetAnimationOps{Force: true})
	entBody.Update()
	entBody.Draw(entityAvatar, 0, 0, body.DrawBodyParams{
		Scale:   1.0,
		Opacity: 1.0,
	})

	return entityAvatar
}

func (g *Game) StartBookSession(bookID id.BookID) {
	g.requireWorld()
	g.World.ActiveMap.StartBookSession(bookID, g.GetPlayerInfo(), config.DefaultBookSessionParams)
}

func (g *Game) ExecuteCommand(commandString string) (output []string, success bool) {
	return g.CommandRegistry.Execute(commandString)
}
