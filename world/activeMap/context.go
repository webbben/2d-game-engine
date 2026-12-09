package activemap

import (
	"math/rand"
	"slices"

	"github.com/webbben/2d-game-engine/book"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/dialogv2"
	"github.com/webbben/2d-game-engine/entity"
	characterstate "github.com/webbben/2d-game-engine/entity/characterState"
	"github.com/webbben/2d-game-engine/internal/path_finding"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/object"
	"github.com/webbben/2d-game-engine/ui/overlay"
	"github.com/webbben/2d-game-engine/utils"
	"github.com/webbben/2d-game-engine/world/npc"
)

// GetValidMapPosition finds a valid position in the active map for a given NPC.
// Basically, this can be used for placing an NPC in a random place, and ensures that the NPC doesn't spawn in inaccessible areas,
// behind locked gates (that they can't unlock), etc.
func (m *ActiveMap) GetValidMapPosition(n npc.NPC) model.Coords {
	// get the cost map (which includes NPC and object collisions), and then factor in other stuff like locked gates.
	costmap := m.CostMap()

	lockIDs := characterstate.GetLockIDs(*n.CharacterStateRef, m.dataman)

	// TODO: at some point, if we have sufficiently big maps, should we make a separate slice for gate objects?
	// that way we aren't always looking through possibly hundreds of random objects, light objects, etc to find gates to check.
	for _, obj := range m.Objects {
		switch obj.Type {
		case object.TypeGate:
			// if the gate is locked and the NPC doesn't have the key, then mark area as a collision
			lockID := obj.GetLockID()
			if lockID != "" && !slices.Contains(lockIDs, lockID) {
				// gate is locked and NPC doesn't have the right key for it. add a collision where this gate stands.
				for _, c := range utils.GetOverlappingTiles(obj.GetRect()) {
					costmap[c.Y][c.X] += path_finding.BlockThreshold
				}
			}
		case object.TypeSpawnPoint:
			// also, block spawn points since we wouldn't want NPCs to spawn on top of those.
			x, y := obj.Pos()
			c := utils.ConvertPxToTilePos(x, y)
			costmap[c.Y][c.X] += path_finding.BlockThreshold
			// TODO: should we block spots that are immediately adjacent to a spawn point too? don't think we want NPCs sitting right in front of the door.
		}
	}

	// use a starting position of the main spawn point in the map (index=0)
	x, y, found := m.GetSpawnPosition(0)
	if !found {
		logz.Println("GetValidMapPosition", m.MapID)
		logz.Panicln("GetValidMapPosition", "no spawn point (index=0) found in map")
	}
	startPos := utils.ConvertPxToTilePos(x, y)

	reachable := path_finding.GetAllReachablePositions(startPos, costmap)
	if len(reachable) == 0 {
		// TODO: it seems theoretically possible that too many NPCs could be in a single room, in which case we probably need some logic to try to prevent that from happening,
		// but also handle that situation if it occurred. We probably would just need to keep some NPCs from entering the room if that were the case, but hopefully we design maps
		// and NPC schedules well enough that this could never happen.
		// One theoretically possible one that comes to mind, though, is if there were a task like "go to tavern" in a big city. What if 50 NPCs all try to go to the same tavern?
		// I guess, the logic for choosing a tavern would need to figure out what the maximum capacity of a given map is, and skip maps that are already too crowded.
		logz.Println("GetValidMapPosition", m.MapID, "charStateID:", n.ID())
		logz.Panicln("GetValidMapPosition", "no reachable positions found!")
	}

	i := rand.Intn(len(reachable))
	c := reachable[i]
	if c.Equals(startPos) {
		panic("chosen reachable position was the same as the given startPos! that's not supposed to be possible.")
	}
	return c
}

// FindObjectsAtPosition finds all objects that intersect with a given tile position.
// This includes collidable and non-collidable objects, as long as they have a draw rect.
func (mi *ActiveMap) FindObjectsAtPosition(c model.Coords) []*object.Object {
	posRect := model.NewRect(float64(c.X)*config.TileSize, float64(c.Y)*config.TileSize, config.TileSize, config.TileSize)
	objs := []*object.Object{}
	for _, obj := range mi.Objects {
		if obj.GetRect().Intersects(posRect) {
			objs = append(objs, obj)
		}
	}
	return objs
}

func (mi *ActiveMap) StartDialog(dialogProfileID defs.DialogProfileID, charStateID id.CharacterStateID) {
	mi.StartDialogWithResponse(dialogProfileID, charStateID, nil)
}

// StartDialogWithResponse is StartDialog with an optional opening response. The response replaces
// the profile's greeting, which is how dialog moments open with a specific authored line.
func (mi *ActiveMap) StartDialogWithResponse(dialogProfileID defs.DialogProfileID, charStateID id.CharacterStateID, openingResponse *defs.DialogResponse) {
	if mi.dialogSession != nil {
		logz.Panicln("StartDialog", "a dialog session was already active. make sure the previous dialog session was closed (made nil) before starting a new one.")
	}

	params := dialogv2.DialogSessionParams{
		CharStateID:     charStateID,
		ProfileID:       dialogProfileID,
		BoxTilesetSrc:   "boxes/boxes.tsj", // TODO: move this to some params that are passed in? shouldn't be defined here in the engine
		BoxOriginID:     16,
		TextFont:        config.DefaultFont,
		ShowCharInfo:    !mi.InScenario,
		OpeningResponse: openingResponse,
	}
	ds := dialogv2.NewDialogSession(params, mi.eventBus, mi.dataman, mi.screenman, mi.gameCtx, mi.questman, mi.audioman)
	mi.dialogSession = &ds
}

func (m *ActiveMap) StartBookSession(bookID id.BookID, playerInfo defs.PlayerInfo, params config.BookSessionParams) {
	if m.bookSession != nil {
		logz.Println("StartBookSession", m.bookSession.GetBookID())
		logz.Panicln("StartBookSession", "a book session was already active. make sure the previous book was closed before starting a new book session.")
	}
	if bookID == "" {
		logz.Panic("bookID was empty!")
	}

	m.bookSession = book.NewBookSession(bookID, m.dataman, m.audioman, m.eventBus, playerInfo, params)
}

func (m *ActiveMap) GetAllObjects() []*object.Object {
	return m.Objects
}

func (m *ActiveMap) GetCostMap() [][]int {
	return m.CostMap()
}

func (m *ActiveMap) GetAllNPCs() []*npc.NPC {
	m.npcMu.RLock()
	defer m.npcMu.RUnlock()
	return append([]*npc.NPC{}, m.NPCs...)
}

// RemoveNPCFromMap takes an NPC off the active map without moving it anywhere, reporting whether it was
// here to begin with.
//
// Unlike RemoveNPCFromActiveMap this leaves MapOccupancy alone, which is what an expiring corpse needs:
// the body is going away entirely, so there's no other map to put it on.
func (m *ActiveMap) RemoveNPCFromMap(charStateID id.CharacterStateID) bool {
	m.npcMu.RLock()
	found := false
	for _, n := range m.NPCs {
		if n.CharacterStateRef.ID == charStateID {
			found = true
			break
		}
	}
	m.npcMu.RUnlock()
	if !found {
		return false
	}

	n := m.getNPCForRemoval(charStateID)
	if n != nil {
		n.PrepareLeaveActiveMap()
	}

	m.npcMu.Lock()
	for i, onMap := range m.NPCs {
		if onMap.CharacterStateRef.ID == charStateID {
			m.NPCs = utils.RemoveIndexUnordered(m.NPCs, i)
			break
		}
	}
	m.npcMu.Unlock()
	return true
}

// getNPCForRemoval returns the NPC object for a character, or nil. Read only; the caller is responsible
// for deciding whether the map still contains it.
func (m *ActiveMap) getNPCForRemoval(charStateID id.CharacterStateID) *npc.NPC {
	m.npcMu.RLock()
	defer m.npcMu.RUnlock()
	for _, n := range m.NPCs {
		if n.CharacterStateRef.ID == charStateID {
			return n
		}
	}
	return nil
}

func (m *ActiveMap) RemoveNPCFromActiveMap(charStateID id.CharacterStateID, toMap id.MapID) {
	if toMap == m.MapID {
		logz.Println("RemoveNPCFromActiveMap", toMap)
		logz.Panicln("RemoveNPCFromActiveMap", "toMap matches active map ID!")
	}
	logz.Println("RemoveNPCFromActiveMap", "npc char state id:", charStateID, "to map:", toMap)

	for i, n := range m.NPCs {
		if n.CharacterStateRef.ID == charStateID {
			n.PrepareLeaveActiveMap()
			// move to the new map's occupancy
			m.worldCtx.ChangeMapOccupancy(charStateID, m.MapID, toMap, -1)

			// remove from active map
			m.npcMu.Lock()
			m.NPCs = utils.RemoveIndexUnordered(m.NPCs, i)
			m.npcMu.Unlock()
			return
		}
	}
	logz.Println("RemoveNPCFromActiveMap", charStateID)
	logz.Panicln("RemoveNPCFromActiveMap", "NPC not found in active map")
}

func (m *ActiveMap) GetOverlayManager() *overlay.OverlayManager {
	return m.om
}

func (m *ActiveMap) GetEntityInfo(charStateID id.CharacterStateID) entity.EntityInfo {
	if charStateID == id.PlayerStateID {
		return m.PlayerRef.Entity.GetEntityInfo()
	}

	for _, n := range m.NPCs {
		if n.CharacterStateRef.ID == charStateID {
			return n.Entity.GetEntityInfo()
		}
	}

	logz.PanicCtx("GetEntityInfo", "charStateID not found in active map NPCs", charStateID)
	return entity.EntityInfo{}
}

func (m *ActiveMap) IsLineOfSightBlocked(from, to model.Coords) bool {
	blockingObjects := make([]model.Rect, 0)
	for _, obj := range m.Objects {
		if obj.BlocksVisibility() {
			blockingObjects = append(blockingObjects, obj.GetRect())
		}
	}
	return m.Map.LineOfSightBlocked(from, to, blockingObjects)
}

func (m *ActiveMap) GetMapInfo() defs.MapInfo {
	return defs.MapInfo{
		MapID:       m.MapID,
		DisplayName: m.DisplayName,
		Width:       m.Map.Width,
		Height:      m.Map.Height,
	}
}
