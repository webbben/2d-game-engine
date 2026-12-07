package game

import (
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/logz"
)

// The world-effect and world-info methods are provided by the embedded defs.GameDialogContext
// (bound to World in InitializeGameWorld), so there are no pass-through stubs here. Only methods
// that must work before the world exists, or that belong to other contexts, stay hand-written.

func (g *Game) requireWorld() {
	if g.World == nil {
		logz.Panicln("GAME", "Tried to call a WorldEffectContext function, but World hasn't been created yet!")
	}
}

// EnterMap adds the player to a map. creates the active map too, in the process.
// Used in the NewGame flow to actually put the player in a map once his character has been created.
func (g *Game) EnterMap(mapID id.MapID, spawnIndex int, doTransition bool) {
	g.requireWorld()
	g.World.EnterMap(mapID, spawnIndex, doTransition)
}
