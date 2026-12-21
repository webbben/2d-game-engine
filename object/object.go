// Package object defines logic for using objects from tiled maps
package object

import (
	"fmt"
	"slices"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/audio"
	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/datamanager"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/particle"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/tiled"
	"github.com/webbben/2d-game-engine/tiled/properties"
	"github.com/webbben/2d-game-engine/utils"
)

const (
	TypeDoor       defs.ObjectType = "DOOR" // a door/portal to another map
	TypeGate       defs.ObjectType = "GATE" // a "gate" is a openable/closable barrier (e.g. a physical door, or gate) in a map
	TypeSpawnPoint defs.ObjectType = "SPAWN_POINT"
	TypeLight      defs.ObjectType = "LIGHT" // lights can be embedded in objects too
	TypeWindow     defs.ObjectType = "WINDOW"
	TypeContainer  defs.ObjectType = "CONTAINER" // a container is essentially an inventory that you can open and move items to/from
	TypeMisc       defs.ObjectType = "MISC"      // general purpose; just takes up space
	TypeCollision  defs.ObjectType = "COLLISION" // invisible block; marks every tile underneath it as a full collision

	TypeSign defs.ObjectType = "SIGN" // a sign that you can read (opens a BookDef)

	TypeItem    defs.ObjectType = "ITEM"
	TypeHarvest defs.ObjectType = "HARVEST"
	TypeBed     defs.ObjectType = "BED"
	TypeChair   defs.ObjectType = "CHAIR"

	TypeTaskArea  defs.ObjectType = "TASK_AREA"
	TypeGuardPost defs.ObjectType = "GUARD_POST"
)

// Do not use directly; call AllTypes instead of this. This is just the backing slice, but we want to make sure
// the values are filled in by what's set in typeMetas (without having to iterate on each call everytime)
var _allTypes = []defs.ObjectType{}

func AllTypes() []defs.ObjectType {
	if len(_allTypes) == 0 {
		// haven't derived from typeMetas yet, so do that now
		for objType := range typeMetas {
			_allTypes = append(_allTypes, objType)
		}
	}
	return _allTypes
}

func IsValidType(typeName string) bool {
	objType := defs.ObjectType(typeName)
	return slices.Contains(AllTypes(), objType)
}

// typeMeta holds the static, per-type metadata that used to live in scattered
// per-type switches (activatable/hoverable lists, action text fallbacks, lock
// eligibility, collision defaults, display name fallbacks). Every object type
// must have a row here: a missing row panics at lookup, so a new type can't
// silently miss a capability decision the way HARVEST did in IsActivatable.
type typeMeta struct {
	// can the player or an NPC activate (interact with) this object type?
	activatable bool
	// can the mouse hover/target this object type?
	hoverable bool
	// fallback action text. dynamic cases (gate open/close, light on/off) are
	// still handled in GetActivateText; objects can also override with the
	// action_text property.
	actionText string
	// add the default collision rect at load, unless the object has a
	// no_collision property. Types that manage their own collision in
	// LoadObject (door, gate) keep this false.
	defaultCollision bool
	// can a lock be placed on this object type? LoadObject panics on a locked
	// object of a non-lockable type.
	lockable bool
	// fallback display name for objects without a display_name property
	displayName string
}

var typeMetas = map[defs.ObjectType]typeMeta{
	TypeDoor:       {activatable: true, hoverable: true, actionText: "Enter", lockable: true, defaultCollision: true},
	TypeGate:       {activatable: true, hoverable: true, lockable: true, displayName: "Gate", defaultCollision: true},
	TypeSpawnPoint: {},
	TypeLight:      {activatable: true, hoverable: true, defaultCollision: true},
	TypeWindow:     {defaultCollision: true},
	TypeContainer:  {activatable: true, hoverable: true, actionText: "Open", defaultCollision: true, lockable: true},
	TypeMisc:       {defaultCollision: true},
	TypeCollision:  {},
	TypeSign:       {activatable: true, hoverable: true, actionText: "Read", defaultCollision: true},
	TypeItem:       {activatable: true, hoverable: true, actionText: "Pick up"},
	TypeHarvest:    {activatable: true, hoverable: true, actionText: "Harvest"},
	TypeBed:        {activatable: true, hoverable: true, actionText: "Sleep", displayName: "Bed"},
	TypeChair:      {activatable: true, hoverable: true, actionText: "Sit", defaultCollision: true, displayName: "Chair"},
	TypeTaskArea:   {},
	TypeGuardPost:  {},
}

// getMeta returns the metadata row for an object type, panicking if the type
// has no row - a type without metadata is an unfinished type.
func getMeta(t defs.ObjectType) typeMeta {
	meta, exists := typeMetas[t]
	if !exists {
		logz.Panicln("typeMetas", "no metadata row for object type:", t)
	}
	return meta
}

type Object struct {
	eventBus *pubsub.EventBus
	subIDs   []string

	Name        string // most objects don't actually have a Name defined in Tiled, but keeping this field anyway.
	DisplayName string
	// optional per-object override of the type's action text (the action_text
	// property); set at load, read by GetActivateText
	actionTextOverride string

	targetedByNPC id.CharacterStateID // if set, this means an NPC is currently trying to come and activate this object.

	mapID id.MapID // used for knowing which map state to check

	ID         int             // the ID property from Tiled; just a counter.
	Type       defs.ObjectType // NOT from Tiled; set by our code in Load
	xPos, yPos float64         // logical position in the map
	zOffset    int             // for influencing render order

	// Ownership and roles - determines who can use objects such as beds and chairs.

	OwnerID id.CharacterStateID // ID of character who owns this object
	RoleID  id.RoleID           // ID of role that owns or is assigned to this object

	// some confusing object render order stuff

	CustomY      float64 // for setting a custom Y value (used when sorting renderables to determine what shows on top of what)
	OnTopOfObjID int     // if set (not -1) then this object is on top of another object, like on a table for example.

	DrawX, DrawY    float64 // the actual position on the screen where this was last drawn - for things like click detection
	Width, Height   int
	rect            model.Rect // rect used for step detection (covers entire object)
	collisionRect   model.Rect // rect used for collision (e.g. for gates, only covers bottom tiles)
	collidable      bool       // if set, game will check for collisions with this object
	collisionHeight int        // number of tiles in height the collision should be. must not be 0 or bigger than object.
	collisionWidth  int        // number of tiles in width the collision should be.
	seeThrough      bool       // if true, this object never blocks line of sight, even if collidable

	tileData tiled.TileData // data of a tile embedded in this object

	lockID string // if this object has a lock, this will be set. lock info can be accessed from map state.

	// frames for a "nextTile" animation when changing state. can go forward and backwards
	imgFrames      []*ebiten.Image
	imgFrameIndex  int
	animSpeedMs    int
	animLastUpdate time.Time

	// object-specific data

	TaskArea   TaskArea
	Door       Door
	Gate       Gate
	Container  Container
	Sign       Sign
	Light      Light
	Window     Window
	Bed        Bed
	Chair      Chair
	SpawnPoint SpawnPoint
	Item       Item
	Harvest    Harvest

	Emitter        *particle.Emitter
	emitterOffsetY float64

	World WorldContext

	PlayerHovering bool

	AudioMgr *audio.AudioManager
	dataman  *datamanager.DataManager

	ambientSoundID         id.SoundID
	ambientSoundPlaybackID audio.PlaybackID
}

// Destroy handles cleanup when a map closes
func (obj *Object) Destroy() {
	for _, subID := range obj.subIDs {
		obj.eventBus.Unsubscribe(subID)
	}

	obj.AudioMgr.Stop(obj.ambientSoundPlaybackID)
}

func (obj *Object) GetDisplayName() string {
	if obj.DisplayName != "" {
		return obj.DisplayName
	}
	return getMeta(obj.Type).displayName
}

func (obj *Object) GetInfo() defs.ObjectInfo {
	return defs.ObjectInfo{
		ID:           obj.ID,
		DisplayName:  obj.GetDisplayName(),
		Type:         obj.Type,
		Activatable:  obj.IsActivatable(),
		ActivateText: obj.GetActivateText(),
	}
}

func (obj *Object) GetActivateText() string {
	if !obj.IsActivatable() {
		return ""
	}
	// per-object override via the action_text property in Tiled
	if obj.actionTextOverride != "" {
		return obj.actionTextOverride
	}

	switch obj.Type {
	case TypeGate:
		if obj.Gate.IsOpen() {
			return "Close"
		}
		return "Open"
	case TypeLight:
		if obj.Light.CanTurnOff {
			if obj.Light.On {
				return "Put out"
			}
			return "Light"
		}
	}

	return getMeta(obj.Type).actionText
}

func (obj *Object) IsHovering(x, y int) bool {
	if !obj.IsHoverable() {
		return false
	}
	return obj.GetDrawRect().Within(x, y)
}

func (obj *Object) SetTargetingNPC(id id.CharacterStateID) {
	if obj.targetedByNPC != "" {
		if obj.Type != TypeDoor {
			// TODO: as more object types are decided to be allowed to be targeted by multiple NPCs, add the types here.
			// also, should we make targetedByNPC a slice? or should we just not set a  targetingNPC for objects that don't care?
			logz.Panicln("Object", "tried to set targeting NPC, but there was already another ID set... make sure you clear it before trying to set a new one. existing id:", obj.targetedByNPC, "new id:", id)
		}
	}
	obj.targetedByNPC = id
}

func (obj *Object) ClearTargetingNPC() {
	obj.targetedByNPC = ""
}

func (obj *Object) GetTargetingNPC() id.CharacterStateID {
	return obj.targetedByNPC
}

func (obj *Object) GetLockID() string {
	return obj.lockID
}

// CanBeOpenedBy reports whether a character holding the given lock IDs can get through this object once
// it is closed: either the object isn't locked, the map's lock is already unlocked, or the character
// carries a key for it. Shares the lock-access check with Activate so the two can't drift apart.
//
// This answers "does the character have the means", not "will opening succeed right now": Activate also
// refuses when something is blocking the object (including the character itself), which is a transient
// condition that can't be determined from here.
func (obj *Object) CanBeOpenedBy(lockIDs []string) bool {
	return obj.hasLockAccess(lockIDs)
}

// hasLockAccess is the single lock-access check used by both CanBeOpenedBy and Activate:
// an object with no lock, an already-unlocked map lock, or a carried key all grant access.
func (obj *Object) hasLockAccess(lockIDs []string) bool {
	if obj.lockID == "" {
		return true
	}
	lockState := obj.dataman.MapStates.Get(obj.mapID).MapLocks[obj.lockID]
	return lockState.Unlocked || slices.Contains(lockIDs, obj.lockID)
}

func (obj *Object) IsCurrentlyActivating() bool {
	switch obj.Type {
	case TypeGate:
		return obj.Gate.changingState
	}

	return false
}

// GetRect is general purpose function to get the rect that this object occupies in the map. does not scale the values.
func (obj *Object) GetRect() model.Rect {
	if obj.IsCollidable(false) {
		return obj.collisionRect
	}
	return model.Rect{
		X: obj.xPos,
		Y: obj.yPos,
		W: float64(obj.Width),
		H: float64(obj.Height),
	}
}

// GetDrawRect gets the rect that represents where the object is on the screen, as drawn. useful for detecting things like mouseclicks.
func (obj *Object) GetDrawRect() model.Rect {
	return model.NewRect(obj.DrawX, obj.DrawY, float64(obj.Width)*config.GameScale, float64(obj.Height)*config.GameScale)
}

// IsCollidable returns if this object can be collided with.
//
// toPlayer: set to true if the caller checking for a collision is the player. There is an edge case where the player won't collide,
// but other entities do collide. For the strictest and generally most "correct" result, set to false unless you are explicitly trying to check for collisions
// for player movement.
func (obj *Object) IsCollidable(toPlayer bool) bool {
	if obj.Type == TypeGate {
		if obj.Gate.IsOpen() {
			return false
		}
	}
	if obj.Type == TypeDoor && obj.Door.activateType == "step" {
		// the player does **not** collide with door objects that are step-activated.
		// but other entities **do** collide.
		// so: if not the player, then collide
		return !toPlayer
	}

	return obj.collidable
}

// BlocksVisibility determines if this object should block visibility for entities trying to look through it
func (obj *Object) BlocksVisibility() bool {
	return obj.IsCollidable(false) && !obj.seeThrough
}

// IsActivatable reports whether this object type can be activated (interacted with)
// by the player or an NPC. Static per-type metadata; see typeMetas.
func (obj *Object) IsActivatable() bool {
	return getMeta(obj.Type).activatable
}

// IsHoverable determines if an object can be "hovered" on by the mouse.
// If an object is hoverable, then it can be targeted by the player in a map (at least in terms of getting its info)
// Static per-type metadata; see typeMetas.
func (obj *Object) IsHoverable() bool {
	return getMeta(obj.Type).hoverable
}

func (obj *Object) Collides(other model.Rect) model.IntersectionResult {
	if !obj.IsCollidable(false) {
		return model.IntersectionResult{}
	}
	return obj.collisionRect.IntersectionArea(other)
}

func (obj *Object) Y() float64 {
	if obj.OnTopOfObjID != -1 {
		return obj.CustomY
	}
	// we want to get the y position of the bottom tile; this is because the bottom tile is
	// logically where the object sits on the ground, and therefore should be used for ordering in drawing.
	bottomY := obj.yPos + float64(obj.Height) - config.TileSize
	return bottomY + float64(obj.zOffset)
}

func (obj *Object) X() float64 {
	return obj.xPos
}

// Pos returns the logical position on the map; i.e. the top left corner of the object.
func (obj *Object) Pos() (x, y float64) {
	return obj.xPos, obj.yPos
}

// TilePos gets the coordinates of the actual tile this object primarily lies in.
// Gets the tile position of the center of the collision rect; so this is a good representation of where the object "really is".
func (obj *Object) TilePos() model.Coords {
	return utils.GetTilePosOfRectCenter(obj.GetRect())
}

type WorldContext interface {
	// Used for checking how far an object is from the player, when the player tries to activate it (among other things).
	// TODO: should we have this? also, it seems possible that NPCs will need to be able to activate objects (like doors, to open them)
	GetPlayerRect() model.Rect

	// Used for checking if an object like a gate has other entities colliding with it
	RectCollidesWithOthers(r model.Rect, excludeEntID string, excludeObjID int) bool

	// Lets object logic read the current in-game time, e.g. to schedule state changes
	// (like harvest regeneration). Read-only by design; effects that reach beyond the map
	// (like giving the player an item) should go through ObjectUpdateResult instead.
	GetCurrentGameTime() clock.GameTime
}

type SpawnPoint struct {
	SpawnIndex int
	// the direction an entity should face when spawned here; 0 (unset) means "keep current facing".
	FaceDirection byte
}

// The bare bones scaffolding to use when creating a new object; ensures the minimum details are set properly and consistently.
// Never instantiate an Object without using this function - if there is a case where we would need to, let's consider why and move from there.
func newObjectScaffolding(
	ID int,
	name string,
	eventBus *pubsub.EventBus,
	audioman *audio.AudioManager,
	dataman *datamanager.DataManager,
	worldCtx WorldContext,
	mapID id.MapID,
	width, height int, // only required if the object has no images embedded in it
) *Object {
	utils.PanicAssert(dataman != nil, "dataman was nil")
	utils.PanicAssert(audioman != nil, "audioman was nil")
	utils.PanicAssert(eventBus != nil, "eventBus was nil")
	utils.PanicAssert(worldCtx != nil, "world ctx was nil")

	return &Object{
		eventBus:     eventBus,
		AudioMgr:     audioman,
		dataman:      dataman,
		ID:           ID,
		Name:         name,
		imgFrames:    make([]*ebiten.Image, 0),
		World:        worldCtx,
		mapID:        mapID,
		OnTopOfObjID: -1,

		Width:  width,
		Height: height,
	}
}

func (o *Object) rebuildRect() {
	o.rect = model.NewRect(o.xPos, o.yPos, float64(o.Width), float64(o.Height))
}

func (o *Object) SetPosition(x, y float64, embeddedTileOrigin bool) {
	o.xPos = x
	o.yPos = y

	if embeddedTileOrigin {
		// Weird bug/inconsistency issue that originates in Tiled:
		// https://discourse.mapeditor.org/t/objects-are-shown-at-the-wrong-position-in-tiled-map/1166
		// https://github.com/mapeditor/tiled/issues/91
		// TLDR: when an image is embedded in an object, the object's origin position is the bottom left instead of top left...
		// workaround is to subtract the height from the y position when an image is embedded
		o.yPos -= float64(o.Height)
		if o.yPos < 0 {
			// an object Y could be negative anyway if it was placed just above the edge of the map - so not a panic, but just a warning for now.
			logz.Warnln("SetPosition", "object y is negative! is this related to the image object y position bug? ID:", o.ID, "yPos:", o.yPos)
		}
	}
	o.rebuildRect()
}

func (o *Object) SetImageFrames(frames []*ebiten.Image) {
	if len(frames) == 0 {
		logz.Panic("no frames!")
	}
	if frames[0] == nil {
		logz.Panic("frame was nil! Hint: do you need to regen tile images?")
	}
	// we assume that all frames are the same dimensions. Note: if this ever changes for a particular use case, we can change this validation.
	w, h := frames[0].Bounds().Dx(), frames[0].Bounds().Dy()
	for _, img := range frames {
		imgW := img.Bounds().Dx()
		imgH := img.Bounds().Dy()
		if imgW != w || imgH != h {
			logz.PanicCtx("SetImageFrames", "all frames are expected to have the same dimensions.", w, h, imgW, imgH)
		}
	}

	// set image frames and object dimensions
	o.imgFrames = frames
	o.Width = w
	o.Height = h
	o.rebuildRect()
}

func LoadObject(obj tiled.Object, m tiled.Map, audioMgr *audio.AudioManager, dataman *datamanager.DataManager, eventBus *pubsub.EventBus, mapID id.MapID, world WorldContext) *Object {
	if dataman == nil {
		panic("dataman was nil")
	}
	if audioMgr == nil {
		panic("audioMgr was nil")
	}
	if world == nil {
		panic("world context was nil")
	}
	if obj.Ellipse {
		panic("object was an ellipse; these aren't used in the actual active map, just for planning.")
	}
	if obj.Text != nil {
		panic("object was text; these should only be used for planning, and so they should be ignored")
	}

	o := newObjectScaffolding(
		obj.ID,
		obj.Name,
		eventBus,
		audioMgr,
		dataman,
		world,
		mapID,
		int(obj.Width),
		int(obj.Height),
	)

	// We need to load all properties for an object. an Object can come in two forms:
	//
	// 1) an object with a tile embedded; used when we want to place an object with an image in it somewhere, like placing barrels, or torches, etc.
	//
	// 2) an object without a tile; used when we want to just insert data at a certain position, like spawn points, or light sources that don't have tiles, etc.

	objectInfo := m.GetObjectPropsAndTile(obj)
	allProps := objectInfo.AllProps
	if objectInfo.HasEmbeddedTile {
		var tileProps []properties.Property
		if objectInfo.Tile != nil {
			tileProps = objectInfo.Tile.Properties
		}

		// also, since there is a tile embedded, load all tile-related info, including tile frames
		o.loadTileData(obj.GID, tileProps, *objectInfo.Tileset, m)
	}

	// sanity check: does the runtime object width/height match the actual width/height from the Tiled object?
	// if there's an embedded object, the runtime object sets its width/height to the actual dimensions of the embedded tile.
	// if this were ever not true, we'd definitely wanna know and investigate further.
	utils.PanicAssert(o.Width == int(obj.Width), fmt.Sprintf("widths were not the same: %v vs %v", o.Width, obj.Width))
	utils.PanicAssert(o.Height == int(obj.Height), fmt.Sprintf("heights were not the same: %v vs %v", o.Height, obj.Height))

	o.SetPosition(obj.X, obj.Y, objectInfo.HasEmbeddedTile)

	// get the type first - so we know what values to parse out
	objType, found := GetObjectType(allProps)
	if !found {
		// Note: I ran into this issue before when I had a tile object in a map and deleted its data for the tile in its tileset.
		// the object pretty much disappeared and I could only see it in the JSON. If this happens, add some pixel data back to the tile where the object's tile was (in the tileset),
		// then go back to the map and it should be there again; delete it from the map, then you can delete it from the tileset.
		logz.Panicln("Object", "no object type property found. ID:", obj.ID, "obj coords:", obj.X, obj.Y)
	}
	o.Type = objType
	// a type without a metadata row is an unfinished type; fail here, not mid-gameplay
	meta := getMeta(o.Type)

	o.loadSharedProps(allProps)

	noCollision, _ := properties.GetBoolProperty(properties.PropNoCollision, allProps)

	// default collision comes from the type's metadata row; door and gate
	// manage their own (always / never-missing) collision in the switch below
	if !noCollision && meta.defaultCollision {
		o.addDefaultCollision()
	}

	switch o.Type {
	case TypeDoor:
		// doors always get the default collision rect: step-activated doors
		// are excluded for the player via IsCollidable's toPlayer check, not here.
		utils.PanicAssert(!noCollision, "door object had noCollision set")
		o.loadDoorObject(allProps)
	case TypeGate:
		utils.PanicAssert(!noCollision, "gate object had noCollision set")
		o.loadGateObject(allProps)
	case TypeSpawnPoint:
		o.loadSpawnObject(allProps)
	case TypeLight:
		o.loadLightObject(objectInfo)
	case TypeWindow:
		o.loadWindowObject(allProps)
	case TypeContainer:
		o.loadContainerObject(allProps)
	case TypeChair:
		o.loadChairObject(allProps)
	case TypeTaskArea:
		o.loadTaskAreaObject(allProps)
	case TypeItem:
		o.loadItemObject(allProps)
	case TypeHarvest:
		o.loadHarvestObject(objectInfo)
	case TypeSign:
		o.loadSignObject(allProps)
	}

	o.loadGlobal(allProps)

	return o
}

// loadSharedProps parses the object properties that apply to every object
// type: display name, custom action text, locks, render stacking, collision
// dimensions, ownership/roles, particle emitters, and ambient sound.
func (o *Object) loadSharedProps(allProps []properties.Property) {
	// display name
	if displayName, found := properties.GetStringProperty(properties.PropDisplayName, allProps); found {
		o.DisplayName = displayName
	}
	// custom action text (overrides the type's default in GetActivateText)
	if actionText, found := properties.GetStringProperty(properties.PropActionText, allProps); found {
		o.actionTextOverride = actionText
	}

	// check if there's a lock; all locks have a lock level defined, but some don't come with lock IDs
	if _, found := properties.GetIntProperty(properties.PropLockLevel, allProps); found {
		if !getMeta(o.Type).lockable {
			logz.Panicln("Object", "cannot put lock on object type:", o.Type)
		}
		lockID, found := properties.GetStringProperty(properties.PropLockID, allProps)
		if !found {
			lockID = GetDefaultLockID(o.ID)
		}
		// confirm that this lockID is in the map state
		mapState := o.dataman.MapStates.Get(o.mapID)
		if _, exists := mapState.MapLocks[lockID]; !exists {
			logz.Panicln("LoadObject", "lock ID not found in map state:", lockID, "mapID:", o.mapID)
		}
		o.lockID = lockID
	}

	// check for render order stuff
	onTopOfObj, found := properties.GetIntProperty(properties.PropOnObjID, allProps)
	if found {
		if onTopOfObj < 0 {
			panic("onTopOfObj was negative!")
		}
		o.OnTopOfObjID = onTopOfObj
		// once all objects have been loaded, we will come back and set the customY value to ensure this renders ontop of the other object
	}

	// collision dimensions
	collisionHeight, found := properties.GetIntProperty(properties.PropCollisionHeight, allProps)
	if found {
		if collisionHeight*config.TileSize > o.Height {
			logz.Panicln("Object", "collision height property is too tall for object. collision_height:", collisionHeight, "objID:", o.ID)
		}
		if collisionHeight <= 1 {
			logz.Panicln("Object", "collision_height property set, but it was <= 1 (shouldn't set to 1, since that's default...):", collisionHeight, "objID:", o.ID)
		}
		o.collisionHeight = collisionHeight
	}
	collisionWidth, found := properties.GetIntProperty(properties.PropCollisionWidth, allProps)
	if found {
		if collisionWidth*config.TileSize > o.Width {
			logz.Panicln("Object", "collision width is too wide for object. collision_width:", collisionWidth, "objID:", o.ID)
		}
		if collisionWidth*config.TileSize == o.Width {
			logz.Panicln("Object", "collision_width became the same as regular object width, which is unnecessary.", o.ID, o.mapID)
		}
		if collisionWidth <= 0 {
			logz.Panicln("Object", "collision_width property set, but it was <= 0:", collisionWidth, "objID:", o.ID)
		}
		o.collisionWidth = collisionWidth
	}

	// check ownership and roles
	ownerID, found := properties.GetStringProperty(properties.PropOwnerCharID, allProps)
	if found {
		o.OwnerID = id.CharacterStateID(ownerID)
	}
	roleID, found := properties.GetStringProperty(properties.PropRoleID, allProps)
	if found {
		o.RoleID = id.RoleID(roleID)
	}
	if o.OwnerID != "" && o.RoleID != "" {
		logz.Panicln("LoadObject", "object has both an owner and role ID; this can cause problems with NPCs correctly identifying who should use this object. only set one.")
	}

	// check for emitter
	emitterID, found := properties.GetStringProperty(properties.PropEmitterID, allProps)
	if found {
		emitterParams := o.dataman.Emitters.Get(emitterID)
		o.Emitter = particle.NewEmitter(emitterParams)
		emitterOffsetY, found := properties.GetIntProperty(properties.PropEmitterOffsetY, allProps)
		if found {
			o.emitterOffsetY = float64(emitterOffsetY)
		}
	}

	// ambient sound
	ambientSoundID, found := properties.GetStringProperty(properties.PropSoundAmbient, allProps)
	if found {
		o.ambientSoundID = id.SoundID(ambientSoundID)
		// Note: don't play the sound here, because LoadObject may be called asynchronously/outside of the main update thread
	}
}

func (obj *Object) Validate() {
	switch obj.Type {
	case TypeDoor:
		obj.validateDoorObject()
	case TypeGate:
		obj.validateGateObject()
	}
}

func (obj *Object) loadGlobal(props []properties.Property) {
	zOffset, found := properties.GetIntProperty(properties.PropZOffset, props)
	if found {
		obj.zOffset = zOffset
	}
	obj.seeThrough, _ = properties.GetBoolProperty(properties.PropSeeThrough, props)
}

func (obj *Object) loadTileData(tileGID int, tileProps []properties.Property, tileset tiled.Tileset, m tiled.Map) {
	if !tileset.Loaded {
		logz.Println("Load Object", "tileset for object tile hasn't been loaded yet; loading now...")
		err := tileset.LoadJSONData(m.AbsSourcePath)
		if err != nil {
			logz.Panicf("failed to load tileset data (while loading object data): %s", err.Error())
		}
	}

	// gather the image frames in this slice first, then set them all on the object with SetImageFrames
	imgFrames := make([]*ebiten.Image, 0)

	tileData, exists := m.TileImageMap[tileGID]
	if !exists {
		panic("tile attached to object, but tile not found in map's TileImageMap")
	}
	imgFrames = append(imgFrames, tileData.CurrentFrame)

	// also link the tileData itself, in case it contains a base animation for the tile
	obj.tileData = tileData

	if len(tileProps) == 0 {
		// No properties, so no chance for other image frames from things like PropNextTile
		obj.SetImageFrames(imgFrames)
		return
	}

	// animation speed for the change-state animation
	obj.animSpeedMs = 100

	// attached tile has properties
	// if this tile has a "nextTile" property, that means there is a state change animation
	// load all the tiles in this "nextTile" chain until the "nextTile" property stops appearing
	var nextTileID int
	var propFound bool
	nextTileID, propFound = properties.GetIntProperty(properties.PropNextTile, tileProps)
	numberFound := 0
	for propFound {
		numberFound++
		gid := nextTileID + tileset.FirstGID

		// load tile image
		img, exists := m.TileImageMap[gid]
		if !exists {
			panic("tile attached to object, but tile not found in map's TileImageMap")
		}
		imgFrames = append(imgFrames, img.CurrentFrame)

		// load next tile
		nextTile, _, tileFound := m.GetTileByGID(gid)
		if !tileFound {
			// if tile not found, that means no properties exist for this tile; should be the last one in the chain.
			break
		}
		nextTileID, propFound = properties.GetIntProperty(properties.PropNextTile, nextTile.Properties)
	}
	if numberFound == 1 {
		// wait, only one tile was found in the "nextTile" chain? something must be wrong
		panic("LoadObject: only one tile was found in a nextTile chain; something must be wrong...")
	}

	// set the image frames onto the object
	obj.SetImageFrames(imgFrames)
}

func (obj *Object) validateGateObject() {
	if len(obj.imgFrames) < 2 {
		panic("gate: must have at least two tile frames to represent the open and closed states")
	}
}

func (obj *Object) addDefaultCollision() {
	xPos := obj.xPos

	tileHeight := 1
	if obj.collisionHeight > 0 {
		tileHeight = obj.collisionHeight
	}
	collisionHeight := float64(config.TileSize * tileHeight)

	yPos := obj.yPos + float64(obj.Height) - collisionHeight

	collisionWidth := float64(obj.Width)
	if obj.collisionWidth > 0 {
		collisionWidth = float64(obj.collisionWidth * config.TileSize)

		// if collision width is less than object width, then we need to center the collision rect horizontally
		xPos += (float64(obj.Width) - collisionWidth) / 2
	}

	obj.collisionRect = model.Rect{
		X: xPos,
		Y: yPos,
		W: collisionWidth,
		H: collisionHeight,
	}
	obj.collidable = true
}

func (obj *Object) loadSpawnObject(props []properties.Property) {
	if spawnIndex, found := properties.GetIntProperty(properties.PropSpawnIndex, props); found {
		obj.SpawnPoint.SpawnIndex = spawnIndex
	}
	if faceDirection, found := properties.GetStringProperty(properties.PropFaceDirection, props); found {
		obj.SpawnPoint.FaceDirection = parseSpawnFaceDirection(faceDirection)
	}
}

func parseSpawnFaceDirection(dir string) byte {
	switch dir {
	case "":
		return 0
	case "L":
		return model.Left
	case "R":
		return model.Right
	case "U":
		return model.Up
	case "D":
		return model.Down
	default:
		logz.Panicln("loadSpawnObject", "invalid face_direction value:", dir)
		return 0
	}
}

// IsTodoOnlyObject reports whether an object is an authoring-only placeholder:
// it has no TYPE property, but does have a todo property. Runtime systems should
// ignore these objects entirely.
func IsTodoOnlyObject(allObjProperties []properties.Property) bool {
	objType, _ := properties.GetStringProperty(properties.PropType, allObjProperties)
	if objType != "" {
		return false
	}

	_, hasTodo := properties.GetStringProperty(properties.PropTodo, allObjProperties)
	return hasTodo
}

func GetObjectType(allObjProperties []properties.Property) (defs.ObjectType, bool) {
	objType, found := properties.GetStringProperty(properties.PropType, allObjProperties)
	if !found {
		return "", false
	}

	if !IsValidType(objType) {
		logz.Panicln("Object", "invalid object type:", objType)
	}

	return defs.ObjectType(objType), true
}

func GetDefaultLockID(objID int) string {
	return fmt.Sprintf("object:%v", objID)
}
