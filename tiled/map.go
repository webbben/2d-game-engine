package tiled

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/imgutil/rendering"
	"github.com/webbben/2d-game-engine/internal/debug"
	"github.com/webbben/2d-game-engine/internal/path_finding"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/tiled/properties"
	"github.com/webbben/2d-game-engine/utils"
)

var (
	mapDefCache   = make(map[defs.MapID]*Map)
	mapCacheMutex sync.RWMutex
	useCache      bool = true
)

func ClearMapCache() {
	mapCacheMutex.Lock()
	mapDefCache = make(map[defs.MapID]*Map)
	mapCacheMutex.Unlock()
}

func ClearCachedTileImageMaps() {
	mapCacheMutex.Lock()
	for _, m := range mapDefCache {
		m.TileImageMap = nil
	}
	mapCacheMutex.Unlock()
}

// LoadMap handles loading a Tiled Map. Handles everything from identifying the right .tmj file, unmarshalling the JSON data,
// generating the tile images, etc.
// NOTE: This function takes the Map DEF ID, not the map state. Map states for generated maps don't match the map def, since they aren't unique.
// NOTE: 2026-06-05: it looks like regenImages is always false; the only place that causes images to actually generate is tiled/map.go:66 which checks
// if a tileset exists, and generates the tiles if not. So, technically, this param is unused, but leaving it here for now in case it becomes useful in the future.
func LoadMap(mapDefID defs.MapID, regenImages bool) *Map {
	if !regenImages && useCache {
		mapCacheMutex.RLock()
		cached, ok := mapDefCache[mapDefID]
		mapCacheMutex.RUnlock()
		if ok {
			logz.Println("LoadMap", "Cache hit!")
			return cached
		}
	}

	debug.StartTimer("LoadMap")

	mapSource := config.ResolveMapPath(mapDefID)
	logz.Println("LoadMap", "map source:", mapSource)

	// load and setup the map
	m, err := openMap(mapSource)
	if err != nil {
		logz.Panicln("LoadMap", "error while opening Tiled map:", err)
	}

	err = m.load(regenImages)
	if err != nil {
		logz.Panicln("LoadMap", "error while loading map:", err)
	}

	mapCacheMutex.Lock()
	mapDefCache[mapDefID] = &m
	mapCacheMutex.Unlock()

	debug.StopTimer("LoadMap", false)

	return &m
}

func openMap(mapSource string) (Map, error) {
	mapSource, err := filepath.Abs(mapSource)
	if err != nil {
		return Map{}, fmt.Errorf("failed to resolve absolute path for map source: %w", err)
	}
	bytes, err := os.ReadFile(mapSource)
	if err != nil {
		return Map{}, fmt.Errorf("error reading map source file: %w", err)
	}
	var m Map
	err = json.Unmarshal(bytes, &m)
	if err != nil {
		return Map{}, fmt.Errorf("error reading map source JSON data: %w", err)
	}
	m.AbsSourcePath = mapSource
	return m, nil
}

// Load a map and all its tilesets or other pre-processable data
func (m *Map) load(regenerateImages bool) error {
	// ensure all tilesets have been loaded and created
	for i, tileset := range m.Tilesets {
		err := tileset.LoadJSONData(m.AbsSourcePath)
		if err != nil {
			return err
		}
		// ensure tilesets are regenerated on game startup, just in case source image files were changed since last play
		if regenerateImages || !TilesetExists(tileset.Name) {
			err = tileset.generateTiles()
			if err != nil {
				return err
			}
		}
		m.Tilesets[i] = tileset
	}

	// prep the various caches
	m.CollisionRects = make([][]CollisionRect, m.Height)
	m.GroundMaterial = make([][]string, m.Height)
	m.VisionBlockers = make([][]bool, m.Height)
	for i := range m.Height {
		m.CollisionRects[i] = make([]CollisionRect, m.Width)
		m.GroundMaterial[i] = make([]string, m.Width)
		m.VisionBlockers[i] = make([]bool, m.Width)
	}

	for i, l := range m.Layers {
		m.findTilePropertiesInLayer(l)

		m.Layers[i].firstTimeLoad()

		m.Layers[i].Validate()
	}

	m.findCollisionBlockObjects()

	m.CalculateCostMap()

	m.Loaded = true
	return nil
}

func (l *Layer) firstTimeLoad() {
	if l.Type == LayerTypeGroup {
		for i := range l.Layers {
			l.Layers[i].firstTimeLoad()
		}
		return
	}

	drawOnTop, found := properties.GetBoolProperty(properties.PropTop, l.Properties)
	if found {
		l.DrawOnTop = drawOnTop
	}
}

// find all information embedded in tile properties in layers:
// - collision rects
// - material types
// - vision blockers
func (m *Map) findTilePropertiesInLayer(layer Layer) {
	switch layer.Type {
	case LayerTypeTile:
		for i, d := range layer.Data {
			if d == 0 {
				// 0 is for empty positions in a layer; skip processing
				continue
			}
			tile, _, found := m.GetTileByGID(d)
			if !found {
				// 2026-11-26: I considered removing collisions if no tile was found (i.e. no properties set on tile), but it seems like
				// this causes collisions to disappear for things like cliffs and riverbanks. so, decided not to eliminate existing collisions here.
				// m.CollisionRects[y][x] = CollisionRect{IsCollision: false}
				continue
			}

			x := i % layer.Width
			y := i / layer.Width

			// collision rects
			collisionVal, found := properties.GetStringProperty(properties.PropCollision, tile.Properties)
			colliding := false
			if found {
				cr := NewCollisionRect(collisionVal)
				m.CollisionRects[y][x] = cr
				colliding = true
			} else {
				// no collision found
				// since there could be a colliding tile that is covered by a non-colliding tile, we should reset the collision rects map for this position.
				// for example: a layer of water underneath a layer that has a bridge; we want to be able to walk across the bridge, even though water is below it.
				m.CollisionRects[y][x] = CollisionRect{IsCollision: false}
			}

			// water is a collision too
			if isWater, found := properties.GetBoolProperty(properties.PropWater, tile.Properties); found && isWater {
				cr := NewCollisionRect("WHOLE")
				m.CollisionRects[y][x] = cr
			}

			// ground material
			materialVal, found := properties.GetStringProperty(properties.PropMaterial, tile.Properties)
			if found {
				m.GroundMaterial[y][x] = materialVal
			}

			// determine if see-through
			// same as collisions, we write it each layer since the top-most layer should ultimately determine if this is a vision blocker or not.
			seeThrough, _ := properties.GetBoolProperty(properties.PropSeeThrough, tile.Properties)
			m.VisionBlockers[y][x] = colliding && !seeThrough
		}
	case LayerTypeGroup:
		for _, l := range layer.Layers {
			m.findTilePropertiesInLayer(l)
		}
	}
}

// findCollisionBlockObjects marks every tile underneath a COLLISION object as a full collision.
// COLLISION objects are invisible (no tile image); they exist to block movement and NPC pathfinding.
// It runs after findTilePropertiesInLayer so that tile-layer reset logic can't wipe the stamps.
func (m *Map) findCollisionBlockObjects() {
	for _, l := range m.Layers {
		for _, obj := range GetAllObjectsFromLayer(l) {
			objProps := m.GetObjectPropsAndTile(obj)
			objType, found := properties.GetStringProperty(properties.PropType, objProps.AllProps)
			if !found || objType != "COLLISION" {
				continue
			}
			// check if see-through
			seeThrough, found := properties.GetBoolProperty(properties.PropSeeThrough, objProps.AllProps)
			blockVision := !found || !seeThrough

			tl := utils.ConvertPxToTilePos(obj.X, obj.Y)
			br := utils.ConvertPxToTilePos(obj.X+obj.Width-1, obj.Y+obj.Height-1)

			for y := tl.Y; y <= br.Y; y++ {
				for x := tl.X; x <= br.X; x++ {
					if y < 0 || y >= m.Height || x < 0 || x >= m.Width {
						continue
					}

					m.CollisionRects[y][x] = NewCollisionRect("WHOLE")

					if blockVision {
						m.VisionBlockers[y][x] = true
					}
				}
			}
		}
	}
}

func (m *Map) EnsureTileImageMap() {
	if m.TileImageMap == nil {
		m.loadTileImageMap()
	}
}

func (m *Map) loadTileImageMap() {
	logz.Warnln("Map", "loading tile image map.")
	debug.StartTimer("loadTileImageMap")
	defer debug.StopTimer("loadTileImageMap", false)

	m.TileImageMap = make(map[int]TileData)

	for _, tileset := range m.Tilesets {
		debug.StartTimer("loadTileImageMap:perTileset")
		if !TilesetExists(tileset.Name) {
			logz.Panicln("loadTileImageMap", "tileset not found in tilesets data directory:", tileset.Name)
		}

		logz.Println("loadTileImageMap", tileset.Name, "tileCount:", tileset.TileCount)

		// map which tiles have animations
		animationFrames := make(map[int][]tileAnimation)
		for _, tile := range tileset.Tiles {
			if len(tile.Animation) > 0 {
				frames := []tileAnimation{}
				// found some animation frames
				for _, animationFrame := range tile.Animation {
					frameImg, err := tileset.GetTileImage(animationFrame.TileID, false)
					if err != nil {
						logz.Panicln("loadTileImageMap", err)
					}
					frames = append(frames, tileAnimation{
						DurationMs: animationFrame.Duration,
						Image:      frameImg,
					})
				}
				animationFrames[tile.ID] = frames
			}
		}

		for i := 0; i < tileset.TileCount; i++ {
			tileData := TileData{}
			tileData.ID = i
			tileImg, err := tileset.GetTileImage(i, false) // don't panic on empty, since empty tiles exist in map tilesets
			if err != nil {
				logz.Panicln("loadTileImageMap", err)
			}
			tileData.CurrentFrame = tileImg

			f, exists := animationFrames[i]
			if exists {
				tileData.Frames = f
			}

			m.TileImageMap[i+tileset.FirstGID] = tileData
		}

		debug.StopTimer("loadTileImageMap:perTileset", false)
	}
}

func (m *Map) Update() {
	for key, tileData := range m.TileImageMap {
		tileData.UpdateFrame()
		m.TileImageMap[key] = tileData
	}
}

func (m Map) DrawGroundLayers(screen *ebiten.Image, offsetX float64, offsetY float64) {
	if !m.Loaded {
		panic("map not loaded! ensure map is loaded before drawing layers")
	}
	if m.TileImageMap == nil {
		panic("tileImageMap is nil! ensure the tile images are loaded into memory before drawing layers")
	}

	for _, layer := range m.Layers {
		m.drawTileLayer(screen, offsetX, offsetY, layer, false)
	}
}

func (m Map) DrawRooftopLayer(screen *ebiten.Image, offsetX, offsetY float64) {
	if !m.Loaded {
		panic("map not loaded! ensure map is loaded before drawing layers")
	}
	if m.TileImageMap == nil {
		panic("tileImageMap is nil! ensure the tile images are loaded into memory before drawing layers")
	}

	for _, layer := range m.Layers {
		m.drawTileLayer(screen, offsetX, offsetY, layer, true)
	}
}

func (m Map) drawTileLayer(screen *ebiten.Image, offsetX, offsetY float64, layer Layer, drawTop bool) {
	if layer.Type == LayerTypeGroup {
		if len(layer.Layers) == 0 {
			logz.Panicln("drawTileLayer", "group layer has no layers within:", layer.Name, layer.ID)
		}
		for _, l := range layer.Layers {
			m.drawTileLayer(screen, offsetX, offsetY, l, drawTop)
		}
		return
	}
	if layer.Type != LayerTypeTile {
		return
	}
	if drawTop != layer.DrawOnTop {
		// only draw top (or ground) layers
		return
	}

	if len(layer.Data) != layer.Width*layer.Height {
		logz.Panicf("the layer data array is not the correct size; size=%v, expected=%v", len(layer.Data), layer.Width*layer.Height)
	}

	// index of the tile in the layer's Data array
	// it's important that this value is always updated correctly if we skip any rows or columns, or else tiles will render in the wrong places
	i := 0
	for y := 0; y < layer.Height; y++ {
		// skip this row if it's above the camera
		if rendering.RowAboveCameraView(float64(y), offsetY) {
			i += layer.Width
			continue
		}
		// skip all remaining rows if it's below the camera
		if rendering.RowBelowCameraView(float64(y), offsetY) {
			break
		}
		drawY := (float64(y*config.TileSize) - offsetY) * config.GameScale

		for x := 0; x < layer.Width; x++ {
			if rendering.ColBeforeCameraView(float64(x), offsetX) {
				i++
				continue
			}
			// skip the rest of the columns if it's past the screen
			if rendering.ColAfterCameraView(float64(x), offsetX) {
				i += layer.Width - x
				break
			}

			tileGID := layer.Data[i]
			if tileGID == 0 {
				// 0 means no tile is placed here
				i++
				continue
			}

			drawX := (float64(x*config.TileSize) - offsetX) * config.GameScale

			tileData, exists := m.TileImageMap[tileGID]
			if !exists {
				keys := make([]int, 0, len(m.TileImageMap))
				for k := range m.TileImageMap {
					keys = append(keys, k)
				}
				fmt.Println(keys)
				logz.Panicf("tile GID (%v) not found in TileImageMap; was there an error during tileset initialization?", tileGID)
			}

			if tileData.CurrentFrame != nil {
				rendering.DrawImage(screen, tileData.CurrentFrame, drawX, drawY, config.GameScale)
			}

			i++
		}
	}
}

type CollisionRect struct {
	IsCollision bool
	Rect        model.Rect
}

func (cr CollisionRect) OffsetRect(x, y float64) model.Rect {
	return model.Rect{
		X: cr.Rect.X + x,
		Y: cr.Rect.Y + y,
		W: cr.Rect.W,
		H: cr.Rect.H,
	}
}

func NewCollisionRect(collisionType string) CollisionRect {
	if collisionType == "" {
		return CollisionRect{IsCollision: false}
	}

	cr := CollisionRect{IsCollision: true}
	switch collisionType {
	case "HALF_L":
		cr.Rect = model.Rect{X: 0, Y: 0, W: config.TileSize / 2, H: config.TileSize}
	case "HALF_R":
		cr.Rect = model.Rect{X: config.TileSize / 2, Y: 0, W: config.TileSize / 2, H: config.TileSize}
	case "HALF_T":
		cr.Rect = model.Rect{X: 0, Y: 0, W: config.TileSize, H: config.TileSize / 2}
	case "HALF_B":
		cr.Rect = model.Rect{X: 0, Y: config.TileSize / 2, W: config.TileSize, H: config.TileSize / 2}
	case "WHOLE":
		cr.Rect = model.Rect{X: 0, Y: 0, W: config.TileSize, H: config.TileSize}
	case "CORNER_TL":
		cr.Rect = model.Rect{X: 0, Y: 0, W: config.TileSize / 2, H: config.TileSize / 2}
	case "CORNER_TR":
		cr.Rect = model.Rect{X: config.TileSize / 2, Y: 0, W: config.TileSize / 2, H: config.TileSize / 2}
	case "CORNER_BR":
		cr.Rect = model.Rect{X: config.TileSize / 2, Y: config.TileSize / 2, W: config.TileSize / 2, H: config.TileSize / 2}
	case "CORNER_BL":
		cr.Rect = model.Rect{X: 0, Y: config.TileSize / 2, W: config.TileSize / 2, H: config.TileSize / 2}
	case "CENTER_POLE":
		cr.Rect = model.Rect{X: config.TileSize / 4, Y: 0, W: config.TileSize / 2, H: config.TileSize}
	default:
		panic("collision rect type not found")
	}

	return cr
}

// CalculateCostMap calculates the cost for each position in the map.
// The CostMap is required for being able to calculate things such as path finding and collisions.
// Mainly used by NPCs, since the player has more dynamic movement ability (can partially move in tiles)
func (m *Map) CalculateCostMap() {
	if m.Height == 0 {
		panic("map cannot have a height (num rows) of 0")
	}
	if m.Width == 0 {
		panic("map cannot have a width (num cols) of 0")
	}

	m.CostMap = make([][]int, m.Height)
	for i := 0; i < m.Height; i++ {
		m.CostMap[i] = make([]int, m.Width)
	}

	// any tile that has a collision rect is blocked for NPCs
	for y, row := range m.CollisionRects {
		for x, r := range row {
			if r.IsCollision {
				m.CostMap[y][x] += path_finding.BlockThreshold
			}
		}
	}
}

func (m Map) GetAdjTiles(c model.Coords) []model.Coords {
	l := c.GetAdj('L')
	r := c.GetAdj('R')
	u := c.GetAdj('U')
	d := c.GetAdj('D')
	adjTiles := []model.Coords{}
	if m.isWithinMapBounds(l) {
		adjTiles = append(adjTiles, l)
	}
	if m.isWithinMapBounds(r) {
		adjTiles = append(adjTiles, r)
	}
	if m.isWithinMapBounds(u) {
		adjTiles = append(adjTiles, u)
	}
	if m.isWithinMapBounds(d) {
		adjTiles = append(adjTiles, d)
	}
	return adjTiles
}

func (m Map) isWithinMapBounds(c model.Coords) bool {
	if c.X < 0 || c.X >= m.Width {
		return false
	}
	if c.Y < 0 || c.Y >= m.Height {
		return false
	}
	return true
}

// LineOfSightBlocked detects if there are any vision blockers between two points on the map
func (m Map) LineOfSightBlocked(from, to model.Coords, blockingObjects []model.Rect) bool {
	if from.Equals(to) {
		return false
	}

	// add half tilesize since we are tracing between tile centers (not from tile origin/top left corner)
	// NOTE: known limitation: a collision rect smaller than ~half a tile may not be found by this tracing function.
	// as of now that's not really a problem since most everything uses whole collisions. Also, even if we did have something
	// sufficiently small to not get found in this tracing function, maybe that's fine - it probably shouldn't be blocking visibility anyway.
	startX := float64(from.X*config.TileSize) + config.TileSize/2
	startY := float64(from.Y*config.TileSize) + config.TileSize/2
	endX := float64(to.X*config.TileSize) + config.TileSize/2
	endY := float64(to.Y*config.TileSize) + config.TileSize/2

	dx := endX - startX
	dy := endY - startY
	dist := math.Hypot(dx, dy)
	if dist == 0 {
		return false
	}
	stepX := dx / dist
	stepY := dy / dist

	// step through the segment at half-tile speed
	stepSize := float64(config.TileSize) / 2
	for d := stepSize; d < dist; d += stepSize {
		x := startX + stepX*d
		y := startY + stepY*d

		t := utils.ConvertPxToTilePos(x, y)
		if t.Equals(from) || t.Equals(to) {
			continue
		}
		if t.X < 0 || t.X >= m.Width || t.Y < 0 || t.Y >= m.Height {
			continue
		}

		if m.VisionBlockers[t.Y][t.X] {
			return true
		}
		for _, r := range blockingObjects {
			if r.Within(int(x), int(y)) {
				return true
			}
		}
	}

	return false
}

// FindObject returns the object of the given ID from a map, if one exists.
func (m Map) FindObject(objID int) (Object, bool) {
	for _, layer := range m.Layers {
		objs := GetAllObjectsFromLayer(layer)
		for _, obj := range objs {
			if obj.ID == objID {
				return obj, true
			}
		}
	}

	return Object{}, false
}
