// Package guard contains logic for managing guard systems
package guard

import (
	"fmt"

	"github.com/webbben/2d-game-engine/data/datamanager"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/data/state"
	"github.com/webbben/2d-game-engine/logz"
)

// A GuardSystem is a localized network of guards, and it coordinates those guards and their behaviors.
// Guard systems are effectively defined by the placement of guard post objects in Tiled maps.
type GuardSystem struct {
	ID    id.GuardSystemID
	posts map[id.GuardPostID]Post

	dataman *datamanager.DataManager
}

type Post struct {
	ID       id.GuardPostID
	SystemID id.GuardSystemID
	ObjectID int          // object ID in Tiled map
	MapID    defs.MapID   // the map this post is found in
	Coords   model.Coords // the coordinate position of this post in the map
	Facing   byte         // the direction a guard faces in while at this post
}

func newGuardSystem(sysID id.GuardSystemID, dataman *datamanager.DataManager) *GuardSystem {
	return &GuardSystem{
		ID:      sysID,
		posts:   make(map[id.GuardPostID]Post),
		dataman: dataman,
	}
}

func (gs *GuardSystem) AddPost(mapID defs.MapID, objectID int, coords model.Coords, facing byte) id.GuardPostID {
	postID := id.GuardPostID(fmt.Sprintf("%s_%v", mapID, objectID))

	if _, exists := gs.posts[postID]; exists {
		logz.PanicCtx("AddPost", "post ID already exists", postID, mapID, objectID)
	}

	if facing == 0 {
		facing = model.Down
	}

	gs.posts[postID] = Post{
		ID:       postID,
		SystemID: gs.ID,
		ObjectID: objectID,
		MapID:    mapID,
		Coords:   coords,
		Facing:   facing,
	}

	return postID
}

// OpenPosts returns all the posts that don't have an assigned guard yet
func (gs *GuardSystem) OpenPosts() []Post {
	alreadyAssigned := make(map[id.GuardPostID]bool)

	state := gs.dataman.GuardSystemStates.Get(gs.ID)

	for _, postID := range state.Assignments {
		alreadyAssigned[postID] = true
	}

	open := []Post{}

	for _, post := range gs.posts {
		if !alreadyAssigned[post.ID] {
			open = append(open, post)
		}
	}

	return open
}

func (gs *GuardSystem) GetAssignedPost(charID id.CharacterStateID) (Post, bool) {
	state := gs.dataman.GuardSystemStates.Get(gs.ID)
	postID, found := state.Assignments[charID]
	if !found {
		return Post{}, false
	}

	post, found := gs.posts[postID]
	if !found {
		logz.Panicln("GetAssignedPost", "postID not found:", postID, gs.ID)
	}

	return post, true
}

func (gs *GuardSystem) Assign(charID id.CharacterStateID, postID id.GuardPostID) {
	state := gs.dataman.GuardSystemStates.Get(gs.ID)

	// make sure post is open, and that this character is not already assigned to another post
	for assignedCharID, assignedPostID := range state.Assignments {
		if postID == assignedPostID {
			logz.Panicln("Assign", "post is already assigned to:", postID, charID)
		}
		if assignedCharID == charID {
			logz.Panicln("Assign", "character is already assigned a post:", charID, assignedPostID, postID)
		}
	}

	state.Assignments[charID] = postID
}

func (gs *GuardSystem) HasAssignment(charID id.CharacterStateID) bool {
	state := gs.dataman.GuardSystemStates.Get(gs.ID)

	_, exists := state.Assignments[charID]
	return exists
}

type Manager struct {
	systems map[id.GuardSystemID]*GuardSystem

	dataman *datamanager.DataManager
}

func NewManager(dataman *datamanager.DataManager) *Manager {
	return &Manager{
		dataman: dataman,
		systems: make(map[id.GuardSystemID]*GuardSystem),
	}
}

func (m *Manager) NewGuardSystem(sysID id.GuardSystemID) {
	if _, exists := m.systems[sysID]; exists {
		logz.PanicCtx("NewGuardSystem", "a system with this ID already exists:", sysID)
	}
	m.ensureStateExists(sysID)
	m.systems[sysID] = newGuardSystem(sysID, m.dataman)
}

func (m *Manager) GetGuardSystem(sysID id.GuardSystemID) (*GuardSystem, bool) {
	gs, exists := m.systems[sysID]
	return gs, exists
}

func (m *Manager) ensureStateExists(sysID id.GuardSystemID) {
	_, ok := m.dataman.GuardSystemStates.Lookup(sysID)
	if !ok {
		st := &state.GuardSystemState{
			SystemID:    sysID,
			Assignments: make(map[id.CharacterStateID]id.GuardPostID),
		}
		m.dataman.GuardSystemStates.Load(st)
	}
}

// ResetAllAssignments deletes all assignments in all guard system states.
func (m *Manager) ResetAllAssignments() {
	for sysID := range m.systems {
		state := m.dataman.GuardSystemStates.Get(sysID)
		state.Assignments = make(map[id.CharacterStateID]id.GuardPostID)
	}
}

func (m *Manager) GetAssignedPost(charID id.CharacterStateID) (Post, bool) {
	for _, gs := range m.systems {
		post, found := gs.GetAssignedPost(charID)
		if found {
			return post, true
		}
	}
	return Post{}, false
}
