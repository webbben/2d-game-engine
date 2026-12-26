package defs

import (
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/data/id"
)

/*

The purpose of GameContext is to group together all the different context interfaces that different parts of the
game engine use. Ultimately, all of these contexts end up pointing to the Game struct, and some of them may share overlaps in
functions.

TODO: These contexts have gotten really messy, and on top of that it seems like a lot of things just simply use GameContext instead
of a more specific context. That's not necessarily a big problem, but one structural issue it does pose is everything therefore has to route through the Game
struct (since the GameContext is effectively the Game struct). This means that even if ALL of the logic for a given context (Like WorldEffectContext)
lies in a more specific place (like the World struct), we have to still make all the functions at a "top level" in the Game struct, and then just have them
pass directly into World.
.
I think in the future it would be good to continue to refine the groupings of these contexts, but also start passing those
specific contexts to the places that would specifically use them. For example, Screens should take the GameScreenContext, and if needed, maybe some other
context too. If we need more than one type of "Screen" that has different capabilities (like MainScreen vs InGameScreen) we can consider that too.
.
Anytime a new function is needed for a context somewhere, let's take care to analyze what that function is for in a more general purpose.

*/

type GameStage string

// GameContext is a context that contains all other contexts. Basically, the Game struct.
type GameContext interface {
	SaveFileContext
	EventContext
	DataContext // for when you don't have a datamanager

	GameDialogContext
	GameQuestContext
	GameScreenContext

	ActiveMapContext

	ExecuteCommand(commandString string) (output []string, success bool)
}

type DataContext interface {
	GetItemDef(itemID id.ItemID) ItemDef
}

type SaveFileContext interface {
	SaveGame() (saveFileName string)
	GetAllExistingCharacters() []ExistingCharacterInfo
	LoadGame(saveFilePath string)
}

type GameDialogContext interface {
	WorldInfoContext
	WorldEffectContext
}

type GameQuestContext interface {
	WorldEffectContext
}

type WorldInfoContext interface {
	GetCurrentGameTime() clock.GameTime
	GetMapID() id.MapID
	GetActiveMapDef() MapDef
	GetPlayerInfo() PlayerInfo
}

// WorldEffect is an effect you can apply to the game world. They are generally intended to be used
// by dialogs, quests, or other things that might give the player items, change his gold, or manipulate the in-game world in some way.
type WorldEffect interface {
	Apply(ctx WorldEffectContext)
}

// WorldEffectContext represents specific "effects" that can be applied to the world.
// These are for specifically changing something, like adding items or gold to the player or altering the state of a map, etc.
type WorldEffectContext interface {
	// Map and world

	// moves the player to a new map, with the option of time passage too.
	// Note: if hours is set, then this function calls a TimeLapse which is async; you will need to listen for the SysTimeLapse event to know
	// when the time lapse is done.
	TravelToMap(mapID id.MapID, spawnIndex int, hours int)
	QueueScenario(id ScenarioID)
	UnlockMapLock(mapID id.MapID, lockID string)
	SetMapLock(mapID id.MapID, lockID string, lockLevel int)
	GetCurrentGameTime() clock.GameTime // needed for scheduling future effects
	EventContext

	// Player specific

	AddGold(amount int)
	RemoveGold(amount int)
	AddItem(itemID id.ItemID, quantity int)
	RemoveItem(itemID id.ItemID, quantity int)
	ConsumeItem(itemID id.ItemID)
	DropItemOnGround(itemID id.ItemID, quantity int, durability float64)
	AddRole(roleID id.RoleID)
	RemoveRole(roleID id.RoleID)
	GainXP(skillID id.SkillID, xp int)

	// NPCs

	AssignTaskToNPC(id id.CharacterDefID, taskDef TaskDef, requireListener bool)
	AddOpinionModifier(holder, subject id.CharacterStateID, mod OpinionModifier)
	GetDialogNPC() id.CharacterStateID // if not in a dialog, returns empty string

	// AssignFollower makes followerCharStateID follow leaderCharStateID from now on. The assignment is
	// durable (CharacterState.LeaderID), so it survives map transitions, time lapses, and task
	// preemption. It replaces any schedule the follower had.
	AssignFollower(followerCharStateID id.CharacterStateID, leaderCharStateID id.CharacterStateID, followID string)
	// DismissFollower ends a follower's assignment. Their schedule resumes normally.
	DismissFollower(followerCharStateID id.CharacterStateID)

	// InitiateCombat makes the given NPC start a fight against the given character (can be an NPC or the player).
	// The initiator must be a current in-world NPC. Entity resolution happens inside the world; no entity pointers are exposed.
	InitiateCombat(charStateID id.CharacterStateID, targetCharStateID id.CharacterStateID)

	// HasNPCSurrenderOffer reports whether the given npc currently has a surrender offer on the table.
	// Named distinctly from ConditionContext.IsNPCOfferingSurrender because Go has no overloading, and
	// dialog contexts satisfy both interfaces.
	HasNPCSurrenderOffer(charStateID id.CharacterStateID) bool
	// AcceptNPCSurrender records that the player accepted the given npc's surrender: the npc stops
	// fighting, and its current task is ended so normal scheduling resumes.
	AcceptNPCSurrender(charStateID id.CharacterStateID)
}

type EventContext interface {
	BroadcastEvent(event Event)
}

type GetEntityAvatarParams struct {
	Direction byte // defaults to Down

	// TODO: at some point we should add support for customizing the animation, animation frame, etc
}

type WorldInitOptions struct {
	// If true, NPCs with a Role associated with a guard system will be assigned a guard post.
	// Causes any existing guard post assignments to be reset.
	AssignGuardPosts bool
}

// GameScreenContext isn't actually directly used anywhere; we just have it here to keep these functions organized by intended use,
// and to prevent the other contexts from using them. Screens just have direct access to GameContext.
type GameScreenContext interface {
	EnterMap(mapID id.MapID, spawnIndex int, doTransition bool)
	PlacePlayerInMap(mapID id.MapID, x, y float64, doTransition bool)

	// NOTE: not ideal that we ref clock in here, but clock doesn't import anything so it works.
	// we could consider moving types like GameTime into defs, but just gonna leave things as they are for now.
	InitializeGameWorld(initTime clock.GameTime, ops WorldInitOptions)

	// starts a time lapse. could take an extra update loop or two if the simulation loop is actively doing something; time lapse doesn't occur
	// until the simulation loop is successfully paused.
	StartTimeLapse(newTime clock.GameTime)

	GetLoadingStatus() (complete bool)
	GetGameStage() GameStage
	SetGameStage(stage GameStage)

	// Gets the image of an entity. Each time this is called, a new ebiten image is created, so don't call this repeatedly in a loop.
	GetEntityAvatar(charStateID id.CharacterStateID, params GetEntityAvatarParams) *ebiten.Image

	TransitionContext

	SaveFileContext

	WorldInfoContext
}

type ActiveMapContext interface {
	StartDialogSession(dialogProfileID DialogProfileID, charStateID id.CharacterStateID)
	StartBookSession(bookID id.BookID)
	TogglePlayerMenu()

	ShowMiscScreen(scrID id.ScreenID, params any)

	GetHoverTargetInfo() (*NPCInfo, *ObjectInfo)
}

type TransitionContext interface {
	StartLoadScreen(loadFunction func(GameContext))
	StartCustomLoadScreen(scrID id.ScreenID, open, close Transition, loadFunction func(ctx GameContext))
	StartSyncTransition(open, close Transition, lightWeightSetup func(ctx GameContext))
}

// PlayerInfo is information about the player that dialogs might use
type PlayerInfo struct {
	PlayerName    string
	PlayerCulture id.CultureID
}

// SaveInfo is just an overview of a single save file - NOT the actual save data.
// This is used for showing a preview of a save file, without actually loading all the data.
type SaveInfo struct {
	UniquePlayerID  id.UniquePlayerID
	CharacterName   string
	LastPlay        time.Time
	CurrentMapID    id.MapID
	CurrentGameTime clock.GameTime
	SaveFilePath    string
}

// ExistingCharacterInfo gives info about an existing character that has save files.
// A single character can have multiple save files, so this just gives you an overview of that character's info and save data.
type ExistingCharacterInfo struct {
	UniquePlayerID id.UniquePlayerID
	DisplayName    string
	RecentSave     SaveInfo
	SaveFilePaths  []string
}
