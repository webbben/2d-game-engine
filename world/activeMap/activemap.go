// Package activemap represents the map that is currently active in the game
package activemap

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/audio"
	"github.com/webbben/2d-game-engine/book"
	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/datamanager"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/data/state"
	"github.com/webbben/2d-game-engine/dialogv2"
	"github.com/webbben/2d-game-engine/display"
	"github.com/webbben/2d-game-engine/entity"
	characterstate "github.com/webbben/2d-game-engine/entity/characterState"
	"github.com/webbben/2d-game-engine/entity/player"
	"github.com/webbben/2d-game-engine/internal/camera"
	"github.com/webbben/2d-game-engine/internal/debug"
	"github.com/webbben/2d-game-engine/internal/lights"
	"github.com/webbben/2d-game-engine/internal/path_finding"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/object"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/quest"
	"github.com/webbben/2d-game-engine/screen"
	"github.com/webbben/2d-game-engine/tiled"
	"github.com/webbben/2d-game-engine/tiled/properties"
	"github.com/webbben/2d-game-engine/ui/overlay"
	"github.com/webbben/2d-game-engine/utils"
	"github.com/webbben/2d-game-engine/world/npc"
	"github.com/webbben/2d-game-engine/worldgraph"
)

type WorldContext interface {
	GenerateCharacter(chargen defs.CharacterGenerator, initialMap id.MapID, homeMap id.MapID, homeMapBedID int) id.CharacterStateID
	HandleMapDoor(result object.ObjectUpdateResult)
	FindWorldPath(from, to id.MapID) (pathToGoal worldgraph.WorldPath, found bool)
	ChangeMapOccupancy(charStateID id.CharacterStateID, fromMap, toMap id.MapID, toSpawn int)
}

type PathfindingSnapshot struct {
	CostMap [][]int
}

// ActiveMap contains information about the current room the player is in
type ActiveMap struct {
	debugData debugData
	MapID     id.MapID
	MapDef    defs.MapDef

	// booleans that can be set to restrict player or map updates (these are just mirroring what's set in Update)
	blockMapUpdates, blockPlayerChanges bool

	InScenario bool // if set, this active map is part of a scenario. changes behavior about things like hourly task schedules.

	dialogSession *dialogv2.DialogSession
	bookSession   *book.BookSession

	showPlayerMenu   bool
	playerMenuViewer screen.ScreenViewer

	showMiscScreen   bool
	miscScreenViewer screen.ScreenViewer

	gameCtx  defs.GameContext
	worldCtx WorldContext

	// for async pathfinding process to see current snapshot of cost map, while avoiding
	// data races.
	pathfindingSnapshot     atomic.Pointer[PathfindingSnapshot]
	lastPathfindingSnapshot time.Time

	dataman   *datamanager.DataManager
	audioman  *audio.AudioManager
	eventBus  *pubsub.EventBus
	screenman *screen.ScreenManager
	questman  *quest.QuestManager
	om        *overlay.OverlayManager

	DisplayName string // the name of the map shown to the player
	Loaded      bool   // flag indicating if this map has been loaded
	ReadyToPlay bool   // flag indicating if all loading steps are done, and this map is ready to show in the game
	MapIsActive bool   // flag indicating if the map is actively being used (e.g. for rendering, updates, etc)
	Map         *tiled.Map
	ImageMap    map[string]*ebiten.Image // the map of images (tiles) used in rendering the current room
	PlayerRef   *player.Player
	Objects     []*object.Object

	hoveredObject *object.Object
	hoveredNPC    *npc.NPC

	Camera     camera.Camera
	worldScene *ebiten.Image

	sortedRenderables []sortedRenderable

	Lights        []*lights.Light  // permanent lights that are not controlled by an object
	LightObjects  []*object.Object // lights controlled by an object
	WindowObjects []*object.Object // window objects that emit light

	lightIntensityGrid [][]float32

	daylightFactor float64
	daylightFader  lights.LightFader

	playerIsHidden bool // if true, the player is not visible to any NPCs

	NPCManager
}

func (m *ActiveMap) IsScreenShowing() bool {
	return m.showPlayerMenu || m.showMiscScreen
}

func (m *ActiveMap) TogglePlayerMenu() {
	m.showPlayerMenu = !m.showPlayerMenu
	logz.Println("toggle menu", m.showPlayerMenu)
}

func (m *ActiveMap) ShowMiscScreen(scr screen.Screen, params any) {
	if scr == nil {
		logz.Panic("screen was nil!")
	}
	if m.showMiscScreen {
		logz.Panicln("ShowMiscScreen", "tried to show screen, but another one was already set (or at least the flag was set)")
	}
	logz.Println("ShowMiscScreen", "showing screen:", scr.GetID())

	m.miscScreenViewer = screen.NewScreenViewer(
		scr,
		m.dataman,
		m.eventBus,
		m.audioman,
		m.questman,
		m.gameCtx,
		params)
	m.showMiscScreen = true

	if m.miscScreenViewer.IsDone() {
		logz.Panic("screen is already done, but we just set it up!")
	}
}

func (m *ActiveMap) GetHoverTarget() (*npc.NPC, *object.Object) {
	distThreshold := float64(config.PlayerHoverDistanceThreshold)

	if m.hoveredNPC != nil {
		if utils.EuclideanDistCenter(m.PlayerRef.Entity.CollisionRect(), m.hoveredNPC.Entity.CollisionRect()) <= distThreshold {
			return m.hoveredNPC, nil
		}
	}

	if m.hoveredObject != nil {
		if !m.hoveredObject.IsHoverable() {
			panic("non-hoverable object was selected")
		}
		if utils.EuclideanDistCenter(m.PlayerRef.Entity.CollisionRect(), m.hoveredObject.GetRect()) <= distThreshold {
			return nil, m.hoveredObject
		}
	}

	return nil, nil
}

// IsDialogActive tells you if a dialog is currently active
func (m *ActiveMap) IsDialogActive() bool {
	return m.dialogSession != nil
}

// IsBookSessionActive tells you if a book session is currently active
func (m *ActiveMap) IsBookSessionActive() bool {
	return m.bookSession != nil
}

func (m *ActiveMap) GetDialogNPC() id.CharacterStateID {
	if !m.IsDialogActive() {
		return ""
	}
	return m.dialogSession.Ctx.GetDialogNPC()
}

func NewActiveMap(
	dataman *datamanager.DataManager,
	audioman *audio.AudioManager,
	eventbus *pubsub.EventBus,
	screenman *screen.ScreenManager,
	questman *quest.QuestManager,
	om *overlay.OverlayManager,
	gameCtx defs.GameContext,
	worldCtx WorldContext,
	mapID id.MapID,
	playerMenu screen.Screen,
	regenImages bool,
) *ActiveMap {
	debug.StartTimer("NewActiveMap")

	logz.Println("ActiveMap", "Creating new active map:", mapID)

	mapInfo, mapDef, _ := dataman.GetAllMapData(mapID)

	// load and setup the map
	mapData := tiled.LoadMap(mapDef.ID, regenImages)
	// deref so t hat tile image map doesn't end up in map data cache
	tiledMap := *mapData
	tiledMap.EnsureTileImageMap()

	m := &ActiveMap{
		MapID:          mapID,
		MapDef:         mapDef,
		daylightFactor: 1,
		DisplayName:    mapInfo.DisplayName,
		dataman:        dataman,
		audioman:       audioman,
		eventBus:       eventbus,
		screenman:      screenman,
		questman:       questman,
		om:             om,
		gameCtx:        gameCtx,
		worldCtx:       worldCtx,
		Map:            &tiledMap,
		NPCManager: NPCManager{
			mapRef: &tiledMap,
		},
	}

	if mapDef.DaylightFactor != 0 {
		m.daylightFactor = mapDef.DaylightFactor
	}

	m.playerMenuViewer = screen.NewScreenViewer(playerMenu, m.dataman, m.eventBus, m.audioman, m.questman, m.gameCtx, nil)

	m.Camera.SetMapLimits(tiledMap.Width, tiledMap.Height)

	m.daylightFader = lights.NewLightFader(defs.LightColor{1, 1, 1}, 0, 0.1, clock.HourSpeed/20)
	m.worldScene = ebiten.NewImage(display.SCREEN_WIDTH, display.SCREEN_HEIGHT)

	// find all lights embedded in tiles
	for _, tileset := range m.Map.Tilesets {
		for _, tile := range tileset.Tiles {
			// determine if this is a light tile
			tileType := tiled.GetTileType(tile)
			if tileType == "LIGHT" {
				lightProps := properties.GetLightProps(tile.Properties)
				gid := tile.ID + tileset.FirstGID

				lightPositions := m.Map.GetAllTilePositions(gid)
				for _, pos := range lightPositions {
					// center on the tile so the light doesn't show in the tile's top-left corner
					x := (pos.X * config.TileSize) + (config.TileSize / 2)
					y := (pos.Y * config.TileSize) + (config.TileSize / 2)
					l := lights.NewLightFromTiledProps(x, y, lightProps)
					l.DebugInfo = fmt.Sprintf("embedded in tile (GID=%v)", gid)
					m.Lights = append(m.Lights, &l)
					fmt.Printf("light found at x: %v y: %v\n", x, y)
				}
			}
		}
	}

	// find all objects in the map
	for _, layer := range m.Map.Layers {
		m.addAllObjectsToMap(layer)
	}

	// rebuild any items dropped at runtime
	m.loadDroppedItems()

	// setup light intensity grid cache
	m.buildLightIntensityGrid()

	// start up background jobs loop
	if m.backgroundJobsRunning {
		panic("backgroundJobsRunning flag is already true while initializing map")
	}
	m.refreshPathfindingSnapshot() // ensure the snapshot is never nil
	m.RunBackgroundJobs.Store(true)
	m.startBackgroundNPCManager()

	m.Loaded = true

	// NOTE: EventVisitMap is deliberately NOT published here. It used to be, but that is mid map
	// construction -- before regular NPCs, followers, and the player are placed -- so the event only
	// worked for NPC-level subscribers by accident of the bus deferring delivery until after the
	// load sequence. The world publishes it once the map is fully assembled instead
	// (World.publishVisitMap), making the event's contract true at the source.

	debug.StopTimer("NewActiveMap", false)

	return m
}

func (m *ActiveMap) buildLightIntensityGrid() {
	debug.StartTimer("buildLightIntensityGrid")
	if m.Map.Width <= 0 || m.Map.Height <= 0 {
		logz.Panic("map dimensions were invalid!")
	}

	m.lightIntensityGrid = make([][]float32, m.Map.Height)
	for y := range m.lightIntensityGrid {
		m.lightIntensityGrid[y] = make([]float32, m.Map.Width)
	}

	for y := 0; y < m.Map.Height; y++ {
		tileY := float64(y) * config.TileSize
		for x := 0; x < m.Map.Width; x++ {
			tileX := float64(x) * config.TileSize
			var intensity float32
			for _, light := range m.Lights {
				intensity += light.CalculateIllumination(tileX, tileY)
			}
			for _, obj := range m.LightObjects {
				if obj.Light.On {
					intensity += obj.Light.Light.CalculateIllumination(tileX, tileY)
				}
			}
			for _, obj := range m.WindowObjects {
				if obj.Window.Light != nil {
					intensity += obj.Window.Light.CalculateIllumination(tileX, tileY)
				}
			}
			m.lightIntensityGrid[y][x] = intensity
		}
	}
	debug.StopTimer("buildLightIntensityGrid", false)
}

// OnHourChange just handles adjusting the lighting based on the current hour
func (m *ActiveMap) OnHourChange(hour int, skipFade bool) {
	m.processHarvestRegen()

	newDaylight, darknessFactor := lights.CalculateDaylight(hour)
	if skipFade {
		m.daylightFader.SetCurrentColor(newDaylight)
		m.daylightFader.TargetColor = newDaylight
		m.daylightFader.SetCurrentDarknessFactor(darknessFactor)
		m.daylightFader.TargetDarknessFactor = darknessFactor
	} else {
		m.daylightFader.TargetColor = newDaylight
		m.daylightFader.TargetDarknessFactor = darknessFactor
	}
}

// processHarvestRegen flips any harvest states whose regen time has arrived,
// and updates the matching active object so its visual swaps back. Regen that
// happens while the map isn't loaded is handled when the object is loaded
// (AddObjectToMap), so this only needs to cover the staying-on-the-map case.
func (m *ActiveMap) processHarvestRegen() {
	now := m.GetCurrentGameTime()
	mapState := m.dataman.MapStates.Get(m.MapID)
	for _, st := range mapState.HarvestObjects {
		if !st.Harvested || st.NextRegen == nil || st.NextRegen.IsAfter(now) {
			continue
		}
		st.Harvested = false
		st.NextRegen = nil
		for _, o := range m.Objects {
			if o.Type == object.TypeHarvest && o.ID == st.ID {
				o.SyncHarvestState(false)
				break
			}
		}
		logz.Println("processHarvestRegen", "harvest object regenerated:", st.ID, "mapID:", m.MapID)
	}
}

func (m *ActiveMap) addAllObjectsToMap(layer tiled.Layer) {
	allObjs := tiled.GetAllObjectsFromLayer(layer)
	for _, obj := range allObjs {
		if obj.Ellipse || obj.Text != nil {
			// we only use elipses for planning things in maps, so just skip em
			continue
		}
		objectInfo := m.mapRef.GetObjectPropsAndTile(obj)
		if object.IsTodoOnlyObject(objectInfo.AllProps) {
			continue
		}
		m.AddObjectToMap(obj, *m.mapRef)
	}

	// now, go back through all objects and adjust sortedRenderables customY values, in case some items need to be made on top of others
	// this can happen if an item is on a tabletop. without an adjustment, the item might appear underneath since it's actually positioned with a lower Y value.
	checkObjs := []*object.Object{}
	checkObjs = append(checkObjs, m.Objects...)
	for len(checkObjs) > 0 {
		recheckObjs := []*object.Object{}
		for _, obj := range checkObjs {
			if obj.OnTopOfObjID != -1 {
				// find the object it should be on top of
				found := false
				for _, objBelow := range m.Objects {
					if objBelow.ID != obj.OnTopOfObjID {
						continue
					}
					found = true
					if objBelow.OnTopOfObjID == -1 || objBelow.CustomY != 0 {
						// we can calculate this objects customY if the one below either isn't on top of another object, or if it's customY has already been calculated.
						obj.CustomY = objBelow.Y() + 1
						if obj.CustomY == 0 {
							panic("I thought customY could never be 0?")
						}
					} else {
						// object below is also on top of something, but hasn't gotten its customY yet. skip for now.
						recheckObjs = append(recheckObjs, obj)
					}
					break
				}
				if !found {
					logz.Println("addAllObjectsToMap", obj.OnTopOfObjID)
					logz.Panicln("addAllObjectsToMap", "trying to find object that is below another object, but couldn't find it")
				}
			}
		}
		checkObjs = recheckObjs
	}
}

func (m *ActiveMap) loadDroppedItems() {
	mapState := m.dataman.MapStates.Get(m.MapID)
	i := 0
	for i < len(mapState.MapItems) {
		st := mapState.MapItems[i]
		if !st.Dropped {
			i++
			continue
		}
		// TODO: are only dropped items able to expire? I think as of now, yes. But if authored items also had expiry, we should move this logic elsewhere
		if st.ExpiresAt != nil {
			// if the item is expired, then it shouldn't be added. remove it from
			if m.gameCtx.GetCurrentGameTime().IsAfter(*st.ExpiresAt) {
				mapState.MapItems = utils.RemoveIndexUnordered(mapState.MapItems, i)
				logz.Println("loadDroppedItems", "expired item found and removed from map state:", st.ID, st.ItemState.DefID, m.MapID)
				// don't move forward since there's a new element moved into current index
				continue
			}
		}
		m.AddDroppedItem(st)
		i++
	}
}

type NPCManager struct {
	NPCs []*npc.NPC // the NPC entities in the map

	npcMu sync.RWMutex // protect changes to the NPCs slice

	mapRef *tiled.Map // map info so we can get map size, tile adjacency, etc

	RunBackgroundJobs     atomic.Bool    // when set false, the background jobs loop stops
	backgroundJobsRunning bool           // flag that indicates if background jobs loop already running.
	bgLoopWait            sync.WaitGroup // joined by CloseMap so teardown can't race a live NPC loop
}

func (mi *ActiveMap) ResetNPCs() {
	mi.npcMu.Lock()
	mi.NPCs = make([]*npc.NPC, 0)
	mi.npcMu.Unlock()
}

type sortedRenderable interface {
	Y() float64
	X() float64
	Draw(screen *ebiten.Image, offsetX, offsetY float64)
}

// AddPlayerToMap is the official way to add the player to a map
func (mi *ActiveMap) AddPlayerToMap(p *player.Player, x, y float64) {
	if !mi.Loaded {
		panic("map not loaded yet. use SetupMap before using this.")
	}
	if p == nil {
		panic("player is nil when adding to map")
	}
	r := model.Rect{
		X: x,
		Y: y,
		W: config.TileSize - 1,
		H: config.TileSize - 1,
	}
	if res := mi.Collides(r, true); res.Collides() {
		// this also handles placement outside of map bounds
		logz.Println("AddPlayerToMap", r, res.Note)
		logz.Panicln("AddPlayerToMap", "player added to map on colliding position")
	}
	mi.PlayerRef = p
	p.Entity.World = mi
	p.Entity.SetPositionPx(x, y)

	p.World = mi
}

func (mi *ActiveMap) GetObjByID(objID int) *object.Object {
	for _, obj := range mi.Objects {
		if obj.ID == objID {
			return obj
		}
	}
	logz.Println("GetObjByID", objID)
	logz.Panicln("GetObjByID", "no object of the given ID found")
	return nil
}

func findMapItem(mapState *state.MapState, objID int) (state.MapItemState, bool) {
	for _, st := range mapState.MapItems {
		if st.ID == objID {
			return st, true
		}
	}

	return state.MapItemState{}, false
}

// AddNPCToMap is the official way to add an NPC to a map.
// Note: uses Tile coordinates - not absolute coordinates!
func (mi *ActiveMap) AddNPCToMap(n *npc.NPC, startPos model.Coords) {
	if !mi.Loaded {
		panic("map not loaded yet. use SetupMap before using this.")
	}
	logz.Println("AddNPCToMap", "adding NPC to map:", n.ID(), "pos:", startPos)

	numCols, numRows := mi.MapDimensions()
	if startPos.X > numCols || startPos.Y > numRows {
		panic("given position appears to be off the map. are you using absolute coordinates on accident? this expects tile based coordinates.")
	}

	if mi.IsTileCollision(startPos) {
		logz.Println("AddNPCToMap", mi.MapID, "charStateID:", n.ID(), "startPos:", startPos)
		logz.Panicln("AddNPCToMap", "NPC added to map on colliding tile")
	}

	// subscribe speech bubble reaction functions to events
	n.SetupSpeechBubbleReactions(mi.gameCtx)
	// subscribe dialog moment rules to their events as well
	n.SetupMoments()

	n.Entity.World = mi
	n.ActiveMapCtx = mi // NPC has its own world context it needs, that isn't relevant to entity
	n.Entity.SetPosition(startPos)

	mi.npcMu.Lock()
	mi.NPCs = append(mi.NPCs, n)
	mi.npcMu.Unlock()
}

func (mi *ActiveMap) IsTileCollision(coords model.Coords) bool {
	r := model.Rect{
		X: float64(coords.X * config.TileSize),
		Y: float64(coords.Y * config.TileSize),
		W: config.TileSize - 1,
		H: config.TileSize - 1,
	}
	// NOTE: we pass isPlayer=false because it's stricter; yes, this is called by the save code with the player's position,
	// but I think it's okay because we don't want the player to be saving the game while standing on an ambiguously collidable
	// position anyway.
	res := mi.Collides(r, false)
	return res.Collides()
}

func (m *ActiveMap) IsTileEntityCollision(c model.Coords, excludeEntID string) bool {
	r := model.Rect{
		X: float64(c.X * config.TileSize),
		Y: float64(c.Y * config.TileSize),
		W: config.TileSize,
		H: config.TileSize,
	}
	collides, _ := m.CollidesWithEntity(r, excludeEntID)
	return collides
}

// AddObjectToMap is for adding an object from a Tiled map into the active map.
func (mi *ActiveMap) AddObjectToMap(obj tiled.Object, m tiled.Map) {
	o := object.LoadObject(obj, m, mi.audioman, mi.dataman, mi.eventBus, mi.MapID, mi)

	mapState := mi.dataman.MapStates.Get(mi.MapID)

	// ensure no collision with dropped items in map, since those create new artificial object IDs starting from the end of the range used by real authored objects.
	st, mapItemFound := findMapItem(mapState, o.ID)
	if mapItemFound && st.Dropped {
		logz.PanicCtx("AddObjectToMap", "a runtime item's ID collided with an authored object on this map; this save predates a map edit.", o.Name, o.ID, mi.MapID)
	}

	switch o.Type {
	case object.TypeDoor:
		// check if object is a door and has overrides; if so, we need to edit the door properties
		doorOverride, exists := mapState.DoorOverrides[o.ID]
		if exists {
			o.SetDoorTarget(doorOverride.OverrideDestinationMap, doorOverride.OverrideDestinationSpawn)
		}
	case object.TypeItem:
		if !mapItemFound {
			// an authored item with no state entry means the item was already taken and should no longer appear in this map
			return
		}
	case object.TypeHarvest:
		// find this harvest object's state entry, lazily creating it for maps
		// that predate the harvest feature in an existing save.
		var harvestState *state.HarvestState
		for _, hs := range mapState.HarvestObjects {
			if hs.ID == o.ID {
				harvestState = hs
				break
			}
		}
		if harvestState == nil {
			logz.Println("AddObjectToMap", "lazily creating harvest state for object", o.ID, "mapID:", mi.MapID)
			harvestState = &state.HarvestState{ID: o.ID, Harvested: false, NextRegen: nil}
			mapState.HarvestObjects = append(mapState.HarvestObjects, harvestState)
		}
		// process any regeneration that happened while the map wasn't loaded
		now := mi.GetCurrentGameTime()
		if harvestState.Harvested && harvestState.NextRegen != nil &&
			!harvestState.NextRegen.IsAfter(now) {
			harvestState.Harvested = false
			harvestState.NextRegen = nil
			logz.Println("AddObjectToMap", "harvest object regenerated while away:", o.ID, "mapID:", mi.MapID)
		}
		// sync the object's visual state from the map state, so a harvest
		// taken in an earlier session renders correctly after a reload
		o.SyncHarvestState(harvestState.Harvested)
	}

	// validate here, so that door stuff has been resolved
	o.Validate()

	mi.Objects = append(mi.Objects, o)
	if o.Light.On {
		mi.LightObjects = append(mi.LightObjects, o)
	} else if o.Window.Light != nil {
		mi.WindowObjects = append(mi.WindowObjects, o)
	}
}

func (m *ActiveMap) AddDroppedItem(st state.MapItemState) {
	obj := object.NewDroppedItem(st, m.dataman, m.audioman, m.eventBus, m.MapID, m)
	m.Objects = append(m.Objects, obj)
}

// CollidesWithEntity checks if the rect collides with an entity. This is meant for detecting if an entity
// collides with another entity, and should therefore move slower or not. For "hard" collisions, use Collides instead.
func (m *ActiveMap) CollidesWithEntity(r model.Rect, excludeEntID string) (collides bool, dist float64) {
	if m.PlayerRef != nil {
		if string(m.PlayerRef.Entity.ID()) != excludeEntID && !m.PlayerRef.Entity.DisableCollisions {
			playerR := m.PlayerRef.Entity.CollisionRect()
			cr := checkCornerCollision(r, playerR)
			if cr.Collides() {
				dist := utils.EuclideanDistCenter(r, playerR)
				return true, dist
			}
		}
	}
	for _, n := range m.NPCs {
		if string(n.Entity.ID()) == excludeEntID {
			continue
		}
		if n.Entity.DisableCollisions {
			continue
		}
		if n.Entity.IsDead() {
			// don't worry about colliding with dead entities
			continue
		}
		cr := checkCornerCollision(r, n.Entity.CollisionRect())
		if cr.Collides() {
			dist := utils.EuclideanDistCenter(r, n.Entity.CollisionRect())
			return true, dist
		}
	}
	return false, -1
}

// OverlappingEntities returns a slice of entities that overlap/collide with the given rect.
func (m *ActiveMap) OverlappingEntities(r model.Rect, excludeEntID id.CharacterStateID) []*entity.Entity {
	var out []*entity.Entity

	if m.PlayerRef != nil && m.PlayerRef.Entity != nil && id.PlayerStateID != excludeEntID {
		if m.PlayerRef.Entity.Collides(r).Collides() {
			out = append(out, m.PlayerRef.Entity)
		}
	}

	for _, n := range m.NPCs {
		if n.Entity != nil && n.CharacterStateRef.ID != excludeEntID {
			if n.Entity.Collides(r).Collides() {
				out = append(out, n.Entity)
			}
		}
	}

	return out
}

// Collides detects if the given rect collides in the map.
func (mi *ActiveMap) Collides(r model.Rect, isPlayer bool) model.CollisionResult {
	// adding a full tilesize would make you spill over into the next tile's space.
	// this is because an individual pixel position represents an actual pixel.
	// so, the space within a tile at tile position 0,0 is:
	// x: [0, tilesize-1] y: [0, tilesize-1]
	tl := utils.ConvertPxToTilePos(r.X, r.Y)
	tr := utils.ConvertPxToTilePos(r.X+r.W, r.Y)
	bl := utils.ConvertPxToTilePos(r.X, r.Y+r.H)
	br := utils.ConvertPxToTilePos(r.X+r.W, r.Y+r.H)
	// check if any part of the target is outside the map
	maxTileX := len(mi.Map.CostMap[0]) - 1
	maxTileY := len(mi.Map.CostMap) - 1

	cr := model.CollisionResult{}

	// first, check for corners of the rect that are off the map
	if !tl.WithinBounds(0, maxTileX, 0, maxTileY) {
		cr.TopLeft.Intersects = true
		cr.Note = "off map"
	}
	if !tr.WithinBounds(0, maxTileX, 0, maxTileY) {
		cr.TopRight.Intersects = true
		cr.Note = "off map"
	}
	if !bl.WithinBounds(0, maxTileX, 0, maxTileY) {
		cr.BottomLeft.Intersects = true
		cr.Note = "off map"
	}
	if !br.WithinBounds(0, maxTileX, 0, maxTileY) {
		cr.BottomRight.Intersects = true
		cr.Note = "off map"
	}

	// next, check for regular collisions on the map
	if !cr.TopLeft.Intersects {
		// rects in CollisionRects don't have an X or Y value set, so we "offset" them to put them in their actual correct place
		// then, we check if that collision rect intersects with r.
		r1 := mi.Map.CollisionRects[tl.Y][tl.X]
		if r1.IsCollision {
			cr.TopLeft = r1.OffsetRect(float64(tl.X*config.TileSize), float64(tl.Y*config.TileSize)).IntersectionArea(r)
			cr.Note = fmt.Sprintf("map collision rect TL (X: %v, Y: %v)", tl.X, tl.Y)
		}
	}
	if !cr.TopRight.Intersects {
		r2 := mi.Map.CollisionRects[tr.Y][tr.X]
		if r2.IsCollision {
			cr.TopRight = r2.OffsetRect(float64(tr.X*config.TileSize), float64(tr.Y*config.TileSize)).IntersectionArea(r)
			cr.Note = fmt.Sprintf("map collision rect TR (X: %v, Y: %v)", tr.X, tr.Y)
		}
	}
	if !cr.BottomLeft.Intersects {
		r3 := mi.Map.CollisionRects[bl.Y][bl.X]
		if r3.IsCollision {
			cr.BottomLeft = r3.OffsetRect(float64(bl.X*config.TileSize), float64(bl.Y*config.TileSize)).IntersectionArea(r)
			cr.Note = fmt.Sprintf("map collision rect BL (X: %v, Y: %v)", bl.X, bl.Y)
		}
	}
	if !cr.BottomRight.Intersects {
		r4 := mi.Map.CollisionRects[br.Y][br.X]
		if r4.IsCollision {
			cr.BottomRight = r4.OffsetRect(float64(br.X*config.TileSize), float64(br.Y*config.TileSize)).IntersectionArea(r)
			cr.Note = fmt.Sprintf("map collision rect BR (X: %v, Y: %v)", br.X, br.Y)
		}
	}

	// if any static collisions are found, report those
	if cr.Collides() {
		cr.Assert() // can probably remove these asserts
		return cr
	}

	// if no static collisions are found, find any object collisions
	// NOTE: NPC and player collisions are handled in CollidesWithEntity, since entity collisions will only slow you down, not stop you outright.

	// check for collidable objects (gates, etc)
	for _, obj := range mi.Objects {
		if !obj.IsCollidable(isPlayer) {
			continue
		}
		newCr := checkCornerCollision(r, obj.GetRect())
		if newCr.Collides() {
			newCr.Assert()
			newCr.Note = fmt.Sprintf("collided with object %v", obj.ID)
			newCr.ObjID = utils.Int(obj.ID)
		}
		cr.MergeOtherCollisionResult(newCr)
	}

	cr.Assert()
	return cr
}

func checkCornerCollision(r, targetRect model.Rect) model.CollisionResult {
	cr := model.CollisionResult{}

	res := r.IntersectionArea(targetRect)
	if res.Intersects {
		corners := 0
		if res.FromTL {
			cr.TopLeft = res
			corners++
		}
		if res.FromTR {
			cr.TopRight = res
			corners++
		}
		if res.FromBL {
			cr.BottomLeft = res
			corners++
		}
		if res.FromBR {
			cr.BottomRight = res
			corners++
		}
		if corners > 2 {
			panic("how can a rect intersect with another rect on more than 2 corners? is it inside the other rect?")
		}
	}

	return cr
}

// FindPath returns a path to the goal, or if it cannot be reached, a path to the closest reachable position.
// The boolean indicates if the goal was successfully reached.
//
// NOTE: This should not be used by parallel/bg processes, like NPC's background assist.
// In such cases, use the PathfindingSnapshot. This is in order to avoid a data race.
func (mi *ActiveMap) FindPath(start, goal model.Coords) ([]model.Coords, bool) {
	return path_finding.FindPath(start, goal, mi.CostMap())
}

// MapDimensions gives the TILE dimensions of a map (columns = width, rows = height).
// This is not a pixels/absolute dimensions function.
func (mi *ActiveMap) MapDimensions() (width int, height int) {
	return mi.Map.Width, mi.Map.Height
}

// CostMap gets a cost map for a map. Includes all possible obstructions, from NPCs or objects too.
// builds the cost map on invocation (not entirely cached), so don't assume this is a completely free call with no cost.
//
// Currently includes:
//
// - tiledMap costmap (just collision rects embedded in tiles)
//
// - NPC positions
//
// - Object rects
//   - Does not include gates, since those may be opened by an NPC (even if locked). NPC logic handles unlocking gates if possible.
func (mi *ActiveMap) CostMap() [][]int {
	return mi.buildCostMap()
}

func (mi *ActiveMap) refreshPathfindingSnapshot() {
	if time.Since(mi.lastPathfindingSnapshot) < time.Millisecond*100 {
		return
	}
	mi.pathfindingSnapshot.Store(&PathfindingSnapshot{CostMap: mi.buildCostMap()})

	mi.lastPathfindingSnapshot = time.Now()
}

func (mi *ActiveMap) GetPathfindingSnapshot() [][]int {
	snapshot := mi.pathfindingSnapshot.Load()
	if snapshot == nil {
		logz.Panicln("ActiveMap", "Pathfinding snapshot was nil!")
	}
	return snapshot.CostMap
}

func (mi *ActiveMap) buildCostMap() [][]int {
	if mi.Map.CostMap == nil {
		panic("tried to get ActiveMap cost map before Map costmap was created")
	}
	// make deep copy so that original cost map isn't altered
	costMap := make([][]int, len(mi.Map.CostMap))
	for i := range mi.Map.CostMap {
		costMap[i] = append([]int{}, mi.Map.CostMap[i]...)
	}

	for _, n := range mi.NPCs {
		tilePos := n.Entity.TilePos()
		costMap[tilePos.Y][tilePos.X] += path_finding.EntityCollision
		// if the entity is currently moving, mark its destination tile as a collision too
		targetTile := n.Entity.TargetTilePos()
		if !targetTile.Equals(tilePos) {
			costMap[targetTile.Y][targetTile.X] += path_finding.EntityCollision
		}
	}

	if mi.PlayerRef != nil {
		playerRect := mi.PlayerRef.Entity.CollisionRect()
		playerX := playerRect.X + (playerRect.W / 2)
		playerY := playerRect.Y + (playerRect.H / 2)
		playerPos := utils.ConvertPxToTilePos((playerX), (playerY))
		costMap[playerPos.Y][playerPos.X] += path_finding.EntityCollision
	}

	for _, obj := range mi.Objects {
		// doors are a player-only map transition: "step" doors only trigger from Object.updateDoor,
		// which checks the player's rect, and "click" doors only answer the player's click. NPCs have no
		// way to use one, so an NPC that walks across is stranded on a side the player can't reach without
		// being teleported away. Doors are tile-less and so have no collisionRect of their own, which means
		// they must be allowed through the IsCollidable() check here rather than relying on it.
		if obj.Type != object.TypeDoor && !obj.IsCollidable(false) {
			continue
		}
		if obj.Type == object.TypeGate {
			// gates may be opened by NPCs, so don't include them in cost map.
			// if a gate is locked for a certain NPC, that can be applied to the costmap elsewhere.
			continue
		}
		// get all tile positions that this object's collision rect overlaps with.
		// ex: sometimes an object is larger than a single tile, or is not placed exactly in the center of a tile.
		// so, we need to make sure any tile it overlaps with is marked as blocked.
		r := obj.GetRect()
		overlapTiles := utils.GetOverlappingTiles(r)
		for _, c := range overlapTiles {
			if c.X < 0 || c.X >= len(costMap[0]) || c.Y < 0 || c.Y >= len(costMap) {
				// ignore if the collision is off the map
				// this could happen if an object is placed partially off the map.
				continue
			}
			costMap[c.Y][c.X] += path_finding.BlockThreshold
		}
	}

	return costMap
}

func (mi *ActiveMap) GetLights() []*lights.Light {
	return mi.Lights
}

func (mi *ActiveMap) GetSpawnPosition(index int) (x, y float64, found bool) {
	x, y, _, found = mi.GetSpawnPointInfo(index)
	return x, y, found
}

// GetSpawnPointInfo returns the position and optional facing direction of the spawn point with the
// given index. FaceDirection is 0 when the spawn point has no face_direction property set, which
// means entities should keep their current facing when spawned here.
func (mi *ActiveMap) GetSpawnPointInfo(index int) (x, y float64, faceDir byte, found bool) {
	for _, obj := range mi.Objects {
		if obj.Type == object.TypeSpawnPoint {
			if obj.SpawnPoint.SpawnIndex == index {
				x, y := obj.Pos()
				return x, y, obj.SpawnPoint.FaceDirection, true
			}
		}
	}
	return -1, -1, 0, false
}

func (mi *ActiveMap) GetPlayerRect() model.Rect {
	if mi.PlayerRef == nil {
		panic("player ref is nil")
	}
	return mi.PlayerRef.Entity.CollisionRect()
}

// GetCurrentGameTime implements the WorldContext time capability: object logic
// can read the current in-game time (e.g. harvest regeneration scheduling).
func (mi *ActiveMap) GetCurrentGameTime() clock.GameTime {
	return mi.gameCtx.GetCurrentGameTime()
}

// GetNearbyNPCs returns NPCs that are within the given (pixel/logical point) radius.
// Note that radius is NOT tiles.
func (mi *ActiveMap) GetNearbyNPCs(posX, posY, radius float64) []*npc.NPC {
	npcs := []*npc.NPC{}

	for _, n := range mi.NPCs {
		dist := utils.EuclideanDist(
			n.Entity.X,
			n.Entity.Y,
			posX,
			posY,
		)
		if dist <= radius {
			npcs = append(npcs, n)
		}
	}

	return npcs
}

func (mi *ActiveMap) GetPlayer() *player.Player {
	return mi.PlayerRef
}

func (mi *ActiveMap) GetDistToPlayer(x, y float64) float64 {
	return utils.EuclideanDist(x, y, mi.PlayerRef.Entity.X, mi.PlayerRef.Entity.Y)
}

func (mi *ActiveMap) GetGroundMaterial(tileX, tileY int) string {
	if tileY < 0 || tileY >= len(mi.Map.GroundMaterial) {
		panic("tileY outside of bounds of ground material matrix")
	}
	if tileX < 0 || tileX >= len(mi.Map.GroundMaterial[0]) {
		panic("tileX outside of bounds of ground material matrix")
	}

	return mi.Map.GroundMaterial[tileY][tileX]
}

// AttackArea resolves who an attack lands on and applies it.
//
// With no designated target it damages everything whose collision box overlaps TargetRect, which is
// how the player attacks. With one, it damages that character and nothing else -- see
// AttackInfo.IntendedTarget.
//
// The two paths are kept as separate loops rather than sharing one with an extra condition, because
// they don't quite do the same things to a victim: an NPC being hit reacts to it (OnAttacked, which
// can start a fight), while the player doesn't. Folding them together would mean either giving the
// player an OnAttacked call she has never had, or making NPCs skip theirs.
func (mi *ActiveMap) AttackArea(attackInfo entity.AttackInfo) {
	// find all entities in the area of the rect

	logz.Println("Attack Area", "target rect:", attackInfo.TargetRect, "attack info:", attackInfo)

	if len(mi.NPCs) == 0 {
		fmt.Println("no NPCs?")
	}

	attacker := mi.findEntityByID(attackInfo.Attacker)

	if attackInfo.IntendedTarget != "" {
		for _, n := range mi.NPCs {
			if n.Entity.ID() != attackInfo.IntendedTarget {
				continue
			}
			// Same three gates as the area loop below. The designated target can die or be pushed out
			// of the (frozen) attack rect between aim and impact, and then the swing simply misses:
			// naming a target must not turn into "hits them anyway".
			if n.Entity.IsDead() || slices.Contains(attackInfo.ExcludeEntIds, string(n.Entity.ID())) {
				return
			}
			if !attackInfo.TargetRect.Intersects(n.Entity.CollisionRect()) {
				return
			}
			mi.landAttackOnNPC(n, attackInfo, attacker)
			return
		}
		if mi.PlayerRef != nil && mi.PlayerRef.Entity.ID() == attackInfo.IntendedTarget {
			if mi.PlayerRef.Entity.IsDead() || slices.Contains(attackInfo.ExcludeEntIds, string(mi.PlayerRef.Entity.ID())) {
				return
			}
			if !attackInfo.TargetRect.Intersects(mi.PlayerRef.Entity.CollisionRect()) {
				return
			}
			mi.landAttackOnPlayer(attackInfo, attacker)
		}
		return
	}

	for _, n := range mi.NPCs {
		if n.Entity.IsDead() {
			continue
		}
		if slices.Contains(attackInfo.ExcludeEntIds, string(n.Entity.ID())) {
			continue
		}
		if attackInfo.TargetRect.Intersects(n.Entity.CollisionRect()) {
			mi.landAttackOnNPC(n, attackInfo, attacker)
		}
	}
	if mi.PlayerRef != nil && !slices.Contains(attackInfo.ExcludeEntIds, string(mi.PlayerRef.Entity.ID())) {
		if attackInfo.TargetRect.Intersects(mi.PlayerRef.Entity.CollisionRect()) {
			mi.landAttackOnPlayer(attackInfo, attacker)
		}
	}
}

// landAttackOnNPC applies an attack to an NPC, doing the NPC-specific part: reacting to being hit.
// Both dead and self checks, plus the attack-area overlap, are the caller's job -- whoever called
// this has already decided this entity is actually being hit.
func (mi *ActiveMap) landAttackOnNPC(n *npc.NPC, attackInfo entity.AttackInfo, attacker *entity.Entity) {
	n.Entity.ReceiveAttack(attackInfo)
	if attacker != nil {
		n.OnAttacked(attacker)
		attacker.HandleWeaponHit(n.Entity) // wear down the attacker's weapon
	}
}

func (mi *ActiveMap) landAttackOnPlayer(attackInfo entity.AttackInfo, attacker *entity.Entity) {
	mi.PlayerRef.Entity.ReceiveAttack(attackInfo)
	if attacker != nil {
		attacker.HandleWeaponHit(mi.PlayerRef.Entity) // wear down the attacker's weapon
	}
}

// findEntityByID resolves a character ID to an entity in the active map, or nil if not found.
func (mi *ActiveMap) findEntityByID(id id.CharacterStateID) *entity.Entity {
	if mi.PlayerRef != nil && mi.PlayerRef.Entity.ID() == id {
		return mi.PlayerRef.Entity
	}
	for _, n := range mi.NPCs {
		if n.Entity.ID() == id {
			return n.Entity
		}
	}
	return nil
}

// ActivateArea attempts to activate an object or npc in an area. if an activation occurs, true is returned.
func (mi *ActiveMap) ActivateArea(r model.Rect, originX, originY float64, activateNPC bool, activateObjects []defs.ObjectType) bool {
	if !activateNPC && len(activateObjects) == 0 {
		logz.Panic("nothing is activatable")
	}

	// check for activated entities
	// if multiple entites are present, activate the closest one to the center of the activation area
	if activateNPC {
		var closestNPC *npc.NPC = nil
		closestNPCDist := float64(config.TileSize * 1000)
		for _, n := range mi.NPCs {
			if r.Intersects(n.Entity.CollisionRect()) {
				dist := utils.EuclideanDistCenter(r, n.Entity.CollisionRect())
				if closestNPC == nil || dist < closestNPCDist {
					closestNPC = n
					closestNPCDist = dist
				}
			}
		}
		if closestNPC != nil {
			closestNPC.Activate()
			return true
		}
	}

	// check for activated objects
	// try to get the object that closest to the center of the activated area
	if len(activateObjects) > 0 {
		var closestObject *object.Object = nil
		closestObjectDist := float64(config.TileSize * 1000)
		for _, obj := range mi.Objects {
			if !obj.IsActivatable() {
				continue
			}
			if r.Intersects(obj.GetRect()) && slices.Contains(activateObjects, obj.Type) {
				dist := utils.EuclideanDistCenter(r, obj.GetRect())
				if closestObject == nil || dist < closestObjectDist {
					closestObject = obj
					closestObjectDist = dist
				}
			}
		}
		if closestObject != nil {
			activateParams := object.ObjectActivationParams{
				ActivatorID: mi.PlayerRef.CharacterStateRef.ID,
				LockIDs:     characterstate.GetLockIDs(*mi.PlayerRef.CharacterStateRef, mi.dataman),
			}
			result := closestObject.Activate(originX, originY, activateParams)
			logz.Println("Activate Area", closestObject.Type, "Activating...")

			if result.UpdateOccurred {
				mi.HandleObjectUpdate(result, closestObject)
			}

			return true
		}
	}

	return false
}

func (mi *ActiveMap) HandleObjectUpdate(result object.ObjectUpdateResult, obj *object.Object) {
	if !result.UpdateOccurred {
		panic("no update occurred; no need to call this function")
	}

	logz.Println("Activate Area", obj.Type, "Activation occurred")

	switch obj.Type {
	case object.TypeDoor:
		if result.ChangeMapID != "" {
			mi.worldCtx.HandleMapDoor(result)
		} else {
			logz.Panicln("HandleObjectUpdate", "door object activation occurred, but no changeMapID was set")
		}
	case object.TypeBed:
		if mi.PlayerRef.Entity.IsSleeping {
			panic("trying to activate an object while in a bed. this should be prevented in player input logic.")
		} else {
			// player is now sleeping in bed
			// tell the entity so that it draws in the correct place
			mi.PlayerRef.Entity.SleepInBed(obj)
		}
	case object.TypeChair:
		if mi.PlayerRef.Entity.IsSitting {
			panic("trying to activate an object while sitting. this should be prevented by player input logic.")
		}
		mi.PlayerRef.Entity.SitInChair(obj)
	case object.TypeSign:
		// show bookSession for this sign's text
		if result.SignBookID == "" {
			panic("signBookID was empty!")
		}
		mi.StartBookSession(result.SignBookID, mi.PlayerRef.GetPlayerInfo(), config.DefaultBookSessionParams)
	case object.TypeLight:
		// a light was turned on or off; recalculate light intensity grid
		mi.buildLightIntensityGrid()
	case object.TypeItem:
		mapState := mi.dataman.MapStates.Get(mi.MapID)
		itemState, found := findMapItem(mapState, result.PickedUpItemObjID)
		if !found {
			// picked up an item that doesn't exist?
			logz.PanicCtx("HandleObjectUpdate", "somehow an item was picked up that doesn't have an item state.", result.PickedUpItemObjID, mi.MapID)
		}
		playerCharState := mi.dataman.CharacterStates.Get(id.PlayerStateID)
		success, remaining := characterstate.AddItemToInventory(playerCharState, itemState.ItemState, mi.dataman)
		if !success {
			// inventory is full; leave the item on the ground.
			// TODO: post event so that UI can notify player that inventory is full
			logz.Println("HandleObjectUpdate", "could not pick up item; inventory is full:", itemState.ItemState, remaining)
			return
		}

		mi.removeItemObject(result.PickedUpItemObjID)

		mi.eventBus.Publish(defs.Event{
			Type: pubsub.EventAddItem,
			Data: map[string]any{
				"itemID":   itemState.ItemState.DefID,
				"quantity": itemState.ItemState.Quantity,
			},
		})
	case object.TypeHarvest:
		mi.gameCtx.AddItem(result.HarvestItemID, result.HarvestItemQuantity)
	}
}

func (m *ActiveMap) removeItemObject(objID int) {
	mapState := m.dataman.MapStates.Get(m.MapID)
	found := false
	for i, st := range mapState.MapItems {
		if st.ID == objID {
			mapState.MapItems = utils.RemoveIndexUnordered(mapState.MapItems, i)
			found = true
			break
		}
	}
	if !found {
		logz.PanicCtx("removeItemObject", "objID not found!", objID, m.MapID)
	}

	for i, obj := range m.Objects {
		if obj.ID == objID {
			m.Objects = utils.RemoveIndexUnordered(m.Objects, i)
			return
		}
	}
	logz.PanicCtx("removeItemObject", "map object wasn't found", objID, m.MapID)
}

// RectCollidesWithOthers is a general purpose function to see if a rect in a world map collides with anything.
// Can pass exclusion IDs so that the caller can ignore itself.
func (mi *ActiveMap) RectCollidesWithOthers(r model.Rect, excludeEntID string, excludeObjID int) bool {
	for _, n := range mi.NPCs {
		if string(n.Entity.ID()) == excludeEntID {
			continue
		}
		if n.Entity.CollisionRect().Intersects(r) {
			return true
		}
	}

	for _, obj := range mi.Objects {
		if obj.ID == excludeObjID {
			continue
		}
		if !obj.IsCollidable(false) {
			continue
		}
		if obj.GetRect().Intersects(r) {
			return true
		}
	}

	return false
}

func (m *ActiveMap) PlacePlayerAtSpawnPoint(p *player.Player, spawnIndex int) {
	x, y, faceDir, found := m.GetSpawnPointInfo(spawnIndex)
	if !found {
		logz.Println("ActiveMap", "spawn index:", spawnIndex)
		logz.Panicf("given spawn point index not found in map")
	}
	m.PlacePlayerAtPosition(p, x, y)
	if faceDir != 0 {
		p.Entity.SetDirection(faceDir)
	}
}

func (m *ActiveMap) PlacePlayerAtPosition(p *player.Player, x, y float64) {
	m.AddPlayerToMap(p, x, y)
	m.Camera.SetCameraPosition(x, y)
}

func (m *ActiveMap) GetLightIntensity(pos model.Coords) float32 {
	if m.lightIntensityGrid == nil {
		logz.Panic("light intensity grid is nil!")
	}
	if pos.X < 0 || pos.X >= m.Map.Width || pos.Y < 0 || pos.Y >= m.Map.Height {
		logz.PanicCtx("GetLightIntensity", "pos is invalid", pos)
	}

	// get cached light intensity
	staticIntensity := m.lightIntensityGrid[pos.Y][pos.X]

	// factor in daylight
	daylight := m.daylightFader.GetLightIntensity()

	return min(staticIntensity+daylight, 1.0)
}

func (m *ActiveMap) PlayerIsHidden() bool {
	return m.playerIsHidden
}

func (m *ActiveMap) checkPlayerVisibility() {
	if m.PlayerRef == nil {
		logz.Panic("player is nil!")
	}
	seen := false

	// guarding this debug tracking behavior behind config since technically it could be a little less efficient
	// than just doing an early return
	if config.TrackVisibilityInfo {
		m.debugData.playerSeenBy.Reset()
	}

	for _, n := range m.NPCs {
		canSeePlayer, info := n.CanSeeEntity(id.PlayerStateID)
		if canSeePlayer {
			seen = true
			if config.TrackVisibilityInfo {
				fmt.Fprintf(&m.debugData.playerSeenBy, "%s (%.2f), ", n.ID(), info.Visibility)
			} else {
				// return early if we are not collecting debug info
				m.playerIsHidden = false
				return
			}
		}
	}

	m.playerIsHidden = !seen
}
