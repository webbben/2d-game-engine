// Package worldgraph defines the schema for the worldgraph
package worldgraph

import (
	"fmt"
	"slices"

	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/internal/path_finding"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/tiled"
	"github.com/webbben/2d-game-engine/utils"
)

// MapEdge represents a door to a new map.
// "Doors" in our map system work like this:
//
// - there is a "door" object that points to the new map and spawn point in that map
// - there is a "spawn point" object right next to the "door", which represents the position where you would appear if entered the current map via that door/edge.
//
// So, every "door"/edge is supposed to have a corresponding spawn point.
type MapEdge struct {
	To           defs.MapID
	ToSpawn      int          // the spawn point this takes you to in the "to" map (where you arrive)
	EdgeCoords   model.Coords // the position where the character should walk before using the door/edge.
	EdgeObjectID int          // actual ID (from tiled) of the object that represents the door. this is for checking if the character can open the door (i.e. is it locked)
}

type MapNode struct {
	ID          defs.MapID
	Edges       []MapEdge
	SpawnPoints map[int]model.Coords
	Type        defs.MapType
}

// WorldGraph is a graph of all maps that comprise the entire game world. It is used for finding paths from one map to another.
//
// Future ideas:
//
// - when caching becomes important, we can start caching these routes between maps since they should be largely reusable.
// - if a route uses edges (doors) that have locks, we should track all the locks in a path, so that characters can know which paths they can or cannot take.
// - at some point, we might even need to check if the in-map path has things like locked gates, and track those locks too.
// - this also means that anytime a lock is changed (lock added or removed), these cached routes will need to be marked dirty and recalculated.
type WorldGraph struct {
	Nodes map[defs.MapID]*MapNode

	// a cache of all map data. mainly used for access to cost maps, so we can calculate local paths.
	// we purposely remove data like tile image data, since we don't use image data for path finding.
	MapDataCache map[defs.MapID]*tiled.Map
}

func (wg *WorldGraph) FindPath(from, to defs.MapID) (pathToGoal WorldPath, foundPath bool) {
	if from == to {
		logz.Panicln("WorldGraph", "tried to find path to the same map:", from)
	}

	visited := map[defs.MapID]bool{}
	prev := map[defs.MapID]defs.MapID{}
	prevEdge := map[defs.MapID]MapEdge{}

	queue := []defs.MapID{from}
	visited[from] = true

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		node := wg.Nodes[current]
		if node == nil {
			logz.Panicln("WorldGraph", "map node was nil!", current)
		}

		for _, edge := range node.Edges {
			next := edge.To

			if visited[next] {
				continue
			}

			visited[next] = true
			prev[next] = current
			prevEdge[next] = edge // also track which edges we are going through, for finding exact path later.

			if next == to {
				path := wg.reconstructPath(prev, prevEdge, from, to)
				pathToGoal = WorldPath{
					FromMapID: from,
					ToMapID:   to,
					Path:      path,
				}
				pathToGoal.Validate()
				return pathToGoal, true
			}

			queue = append(queue, next)
		}
	}

	return WorldPath{}, false
}

func (wg *WorldGraph) localDistance(mapID defs.MapID, start, goal model.Coords) (int, bool) {
	mapData := wg.MapDataCache[mapID]
	if mapData == nil {
		logz.PanicCtx("localDistance", "no map data found in cache", mapID)
	}
	if len(mapData.CostMap) == 0 {
		logz.PanicCtx("localDistance", "map data had no cost map", mapID)
	}

	path, found := path_finding.FindPath(start, goal, mapData.CostMap)
	if !found {
		return 0, false
	}

	return len(path), true
}

type MapPoint struct {
	MapID  defs.MapID
	Coords model.Coords
}

// GetDistance returns the distance, in tiles, between two points in the world, as though traversed by an entity in the map.
func (wg *WorldGraph) GetDistance(from, to MapPoint) (int, bool) {
	if from.MapID == to.MapID {
		return wg.localDistance(from.MapID, from.Coords, to.Coords)
	}

	// FindPath only gets you the actual path fro the maps in between From and To. It doesn't know about the paths involved
	// in the start and finish maps, since it doesn't factor in a specific start and end position.
	// So, we need to calculate the "first" and "last" legs of the path.
	path, found := wg.FindPath(from.MapID, to.MapID)
	if !found {
		logz.Silent("GetDistance", "no path found:", from.MapID, to.MapID)
		return 0, false
	}
	utils.PanicAssert(len(path.Path) != 0, "path was empty")

	// first leg: distance from start coords to the first edge in the world path.
	firstStep := path.Path[0]
	utils.PanicAssert(firstStep.NextEdge != nil, "next edge was nil for first step in path")

	firstLeg, ok := wg.localDistance(from.MapID, from.Coords, firstStep.NextEdge.EdgeCoords)
	if !ok {
		// something in the first leg is blocking access to the first edge in the world path
		logz.Silent("GetDistance", "failed to find first leg path:", from.MapID, from.Coords, firstStep.NextEdge.EdgeCoords)
		return 0, false
	}

	// last leg: distance from arrival spawn point in the finish map to the actual finish coords
	lastStep := path.Path[len(path.Path)-1]
	utils.PanicAssert(lastStep.NextEdge != nil, "last step's next edge was nil")

	arrivalMapID := lastStep.NextEdge.To
	utils.PanicAssert(arrivalMapID == to.MapID, "world path doesn't seem to lead to correct target map!")
	arrivalSpawn := lastStep.NextEdge.ToSpawn

	arrivalNode := wg.Nodes[arrivalMapID]
	utils.PanicAssert(arrivalNode != nil, "arrival node was nil")

	arrivalCoords, exists := arrivalNode.SpawnPoints[arrivalSpawn]
	if !exists {
		logz.PanicCtx("GetDistance", "spawn point not found!", arrivalMapID, arrivalSpawn)
	}

	lastLeg, ok := wg.localDistance(arrivalMapID, arrivalCoords, to.Coords)
	if !ok {
		logz.Silent("GetDistance", "failed to find last leg path:", arrivalMapID, arrivalCoords, to.Coords)
		return 0, false
	}

	return firstLeg + path.Distance() + lastLeg, true
}

// prev: gets you the mapID that came before this mapID
// prevEdge: gets you the mapEdge that sent you to this mapID
func (wg *WorldGraph) reconstructPath(prev map[defs.MapID]defs.MapID, prevEdge map[defs.MapID]MapEdge, start, goal defs.MapID) []PathStep {
	path := []PathStep{}

	for current := goal; current != start; {
		// the step here is the step that leads to the CURRENT map.
		// So, therefore this step has the MapID of parent, and next edge of parentEdge
		// we are starting this loop from the goal mapID, and on each loop we are asking:
		// "what map did we come from, and what edge did that map use to get here?"
		// This means that goal (mapID) doesn't have a step.
		parent := prev[current]
		parentEdge := prevEdge[current]
		step := PathStep{
			MapID:    parent,
			NextEdge: &parentEdge,
		}

		// we can look back at the previous reconstructed step in path and fill in the spawn point for that step.
		// this allows us to calculate the actual in-map route that the NPC should take in this path step.
		if len(path) > 0 {
			lastStep := path[len(path)-1]
			lastSpawnPoint := parentEdge.ToSpawn
			lastSpawnCoords := wg.Nodes[lastStep.MapID].SpawnPoints[lastSpawnPoint]
			path[len(path)-1].SpawnCoords = lastSpawnCoords
			mapData := wg.MapDataCache[lastStep.MapID]
			if mapData == nil {
				panic("map data was nil!")
			}
			// Note: this cost map does NOT factor in things like objects or other entities.
			// doesn't really matter for paths that are used as estimates of in-map routes and RouteTask progress, but
			// once loading into the actual map, we will probably need to recalculate the route rather than using this same one.
			// that's because, it seems very possible that objects will be obstacles that influence a route, so we wouldn't want to assume this route is
			// guaranteed to be free of obstacles.
			costmap := mapData.CostMap
			if len(costmap) == 0 {
				panic("costmap appears to not have been calculated yet. that should've happened in the Map.load function")
			}
			inMapPath, found := path_finding.FindPath(lastSpawnCoords, lastStep.NextEdge.EdgeCoords, costmap)
			if !found {
				if inMapPath == nil {
					logz.Panicln("WorldGraph", "failed to find path between spawn and edge of path step; complete failure! maybe the spawn point is blocked?")
				}
				// for some reason, path finding failed...
				// TODO: for now, we won't panic since it seems possible some doors may not be "reachable", in that they are directly on top of objects
				// that are collidable. I don't know if the pathfinding function tries to walk directly onto the goal tile, but just in case we won't panic for now.
				// If it turns out that this shouldn't be a problem, then we can go ahead and make this a panic case.
				// Until then, I'm going to add a check to make sure that the path at least got "close enough".
				lastPathPos := inMapPath[len(inMapPath)-1]
				dist := utils.EuclideanDistCoords(lastPathPos, lastStep.NextEdge.EdgeCoords)
				if dist > 2 {
					logz.Println("WorldGraph", "start:", lastSpawnCoords, "goal:", lastStep.NextEdge.EdgeCoords, "mapID:", lastStep.MapID)
					logz.Println("WorldGraph", "last path pos:", lastPathPos, "dist from goal:", dist)
					logz.Panicln("WorldGraph", "failed to find path between spawn point and edge of path step; last step of path didn't get close enough to goal (dist > 2)")
				}
				// if the incomplete path is close enough, then let's just use it
			}
			path[len(path)-1].MapPath = inMapPath
		}

		path = append(path, step)
		current = parent
	}

	slices.Reverse(path)

	return path
}

func (wg *WorldGraph) FindClosestMapType(fromID defs.MapID, mapType defs.MapType) (defs.MapID, bool) {
	visited := map[defs.MapID]bool{}
	queue := []defs.MapID{fromID}

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		node := wg.Nodes[current]
		if node == nil {
			logz.Panicln("WorldGraph", "map node was nil!", current)
		}

		if current != fromID && node.Type == mapType {
			// found a nearby map of the correct type
			return current, true
		}

		// queue up next path options
		for _, edge := range node.Edges {
			next := edge.To
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}

	// If we get here, does that mean there's no matching map type in the entire world? or at least not one that is reachable
	// from the start node?
	logz.Warnln("FindClosestMapType", "Unable to find map of type:", mapType)
	return "", false
}

// FindObject searches the cached map data for an object of the given ID, and returns it if it exists.
func (wg *WorldGraph) FindObject(mapID defs.MapID, objID int) (tiled.Object, bool) {
	mapData, exists := wg.MapDataCache[mapID]
	if !exists {
		logz.Panicln("FindObject", "map not found in map cache:", mapID)
	}
	return mapData.FindObject(objID)
}

type WorldPath struct {
	FromMapID defs.MapID
	ToMapID   defs.MapID
	Path      []PathStep
}

func (wp WorldPath) Validate() {
	if wp.FromMapID == "" {
		panic("from map is empty")
	}
	if wp.ToMapID == "" {
		panic("to map is empty")
	}
	if len(wp.Path) == 0 {
		panic("Path is empty")
	}
	if wp.Path[0].MapID != wp.FromMapID {
		panic("first path mapID doesn't match FromMapID")
	}
	if wp.Path[len(wp.Path)-1].NextEdge.To != wp.ToMapID {
		panic("last path segment's edge to map ID doesn't match ToMapID")
	}

	for i, ps := range wp.Path {
		if ps.MapID == "" {
			panic("mapID was empty")
		}
		if ps.NextEdge == nil {
			panic("next edge was nil")
		}
		if i == 0 {
			// first step
			if !ps.SpawnCoords.Equals(model.Coords{X: 0, Y: 0}) {
				panic("first path step had spawn coords defined, but it's not supposed to")
			}
			if len(ps.MapPath) > 0 {
				panic("first step had a map path defined, but that shouldn't happen since findPath doesn't know the starting coordinates")
			}
		} else {
			if ps.SpawnCoords.Equals(model.Coords{X: 0, Y: 0}) {
				panic("middle step didn't have a spawn defined")
			}
			if len(ps.MapPath) == 0 {
				panic("map path was empty")
			}
		}
	}
}

// Distance returns the total distance in map paths for each step along this world path.
// I.e. the approximate "foot travel" distance, in tiles.
func (wp WorldPath) Distance() int {
	dist := 0
	for _, step := range wp.Path {
		dist += len(step.MapPath)
	}
	return dist
}

// A PathStep represents one map's segment of travel in a WorldPath. Each PathStep assumes you spawn in at a certain point,
// and are heading towards another edge. The first step will not have a spawn point (since the character is, of course, already in that map)
// and the last step will not have an edge (since the character will have arrived at the destination map).
type PathStep struct {
	SpawnCoords model.Coords // the coords of the spawn point where the character arrives in this map/path step
	MapID       defs.MapID
	NextEdge    *MapEdge // the edge this step heads to, if going to a new map
	MapPath     []model.Coords
}

func (ps PathStep) String() string {
	s := fmt.Sprintf("mapID: %s\n", ps.MapID)
	s += fmt.Sprintf("spawnCoords: %s\n", ps.SpawnCoords)
	s += fmt.Sprintf("nextEdge: %v\n", ps.NextEdge)
	s += fmt.Sprintf("mapPath: %s", ps.MapPath)
	return s
}
