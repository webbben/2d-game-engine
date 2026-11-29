// Package datamanager provides a centralized place for fetching definitions of items, shopkeepers, dialogs, etc.
package datamanager

import (
	"fmt"

	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/state"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/utils"
)

type DataManager struct {
	CombatSystemCalc  defs.CombatSystemCalc
	StealthSystemCalc defs.StealthSystemCalc
	LevelSysParams    *defs.LevelSystemParameters

	GuardSystemDefs   Registry[id.GuardSystemID, defs.GuardSystemDef]
	GuardSystemStates Registry[id.GuardSystemID, *state.GuardSystemState]

	MapDefs             map[defs.MapID]defs.MapDef
	MapStates           map[defs.MapID]*state.MapState
	MapGenerators       map[string]defs.MapGenerator
	ContainerDefs       map[string]defs.ContainerDef
	ContainerGenerators map[string]defs.ContainerGenerator
	BookDefs            map[defs.BookID]defs.BookDef
	Emitters            map[string]defs.EmitterParams

	ScenarioDef map[defs.ScenarioID]defs.ScenarioDef

	ItemDefs map[defs.ItemID]defs.ItemDef

	ShopkeeperDefs      map[defs.ShopID]*defs.ShopkeeperDef
	ShopkeeperStates    map[defs.ShopID]*state.ShopkeeperState
	DialogProfiles      map[defs.DialogProfileID]*defs.DialogProfileDef
	DialogProfileStates map[defs.DialogProfileID]*state.DialogProfileState
	DialogTopics        map[defs.TopicID]*defs.DialogTopic

	NPCSchedules map[defs.ScheduleID]defs.ScheduleDef

	BodyPartDefs    map[defs.BodyPartID]defs.SelectedPartDef // only for body "skin" parts (not for equipment, since those are part of item defs)
	FootstepSFXDefs map[defs.FootstepSFXDefID]defs.FootstepSFXDef

	CharacterDefs        map[id.CharacterDefID]defs.CharacterDef
	CharacterStates      map[id.CharacterStateID]*state.CharacterState
	characterLevelsCache map[id.CharacterStateID]*characterLevelsCache
	CharacterGenerators  map[string]defs.CharacterGenerator

	AttributeDefs    map[defs.AttributeID]defs.AttributeDef
	SkillDefs        map[defs.SkillID]defs.SkillDef
	TraitDefs        map[defs.TraitID]defs.Trait
	ClassDefs        map[defs.ClassDefID]defs.ClassDef
	CultureDefs      map[defs.CultureID]defs.CultureDef
	CultureGroupDefs map[defs.CultureGroupID]defs.CultureGroupDef

	DriveDefs map[defs.DriveID]defs.DriveDef
}

type characterLevelsCache struct {
	skills map[defs.SkillID]int
	attrs  map[defs.AttributeID]int
	dirty  bool
}

func NewDataManager() *DataManager {
	dataman := DataManager{
		ItemDefs:             make(map[defs.ItemID]defs.ItemDef),
		BookDefs:             make(map[defs.BookID]defs.BookDef),
		MapDefs:              make(map[defs.MapID]defs.MapDef),
		MapStates:            make(map[defs.MapID]*state.MapState),
		MapGenerators:        make(map[string]defs.MapGenerator),
		Emitters:             make(map[string]defs.EmitterParams),
		ContainerDefs:        make(map[string]defs.ContainerDef),
		ContainerGenerators:  make(map[string]defs.ContainerGenerator),
		ScenarioDef:          make(map[defs.ScenarioID]defs.ScenarioDef),
		ShopkeeperDefs:       make(map[defs.ShopID]*defs.ShopkeeperDef),
		ShopkeeperStates:     make(map[defs.ShopID]*state.ShopkeeperState),
		BodyPartDefs:         make(map[defs.BodyPartID]defs.SelectedPartDef),
		FootstepSFXDefs:      make(map[defs.FootstepSFXDefID]defs.FootstepSFXDef),
		AttributeDefs:        make(map[defs.AttributeID]defs.AttributeDef),
		SkillDefs:            make(map[defs.SkillID]defs.SkillDef),
		TraitDefs:            make(map[defs.TraitID]defs.Trait),
		DialogProfiles:       make(map[defs.DialogProfileID]*defs.DialogProfileDef),
		DialogTopics:         make(map[defs.TopicID]*defs.DialogTopic),
		DialogProfileStates:  make(map[defs.DialogProfileID]*state.DialogProfileState),
		CharacterDefs:        make(map[id.CharacterDefID]defs.CharacterDef),
		CharacterStates:      make(map[id.CharacterStateID]*state.CharacterState),
		characterLevelsCache: make(map[id.CharacterStateID]*characterLevelsCache),
		CharacterGenerators:  make(map[string]defs.CharacterGenerator),
		NPCSchedules:         make(map[defs.ScheduleID]defs.ScheduleDef),
		CultureDefs:          make(map[defs.CultureID]defs.CultureDef),
		CultureGroupDefs:     make(map[defs.CultureGroupID]defs.CultureGroupDef),
		ClassDefs:            make(map[defs.ClassDefID]defs.ClassDef),
		DriveDefs:            make(map[defs.DriveID]defs.DriveDef),
	}

	// TODO: migrate all to using Registry
	dataman.GuardSystemDefs = NewRegistry(
		"GuardSystemDefs",
		func(v defs.GuardSystemDef) id.GuardSystemID { return v.SystemID },
		func(v defs.GuardSystemDef) error {
			return nil
		},
	)
	dataman.GuardSystemStates = NewRegistry(
		"GuardSystemStates",
		func(v *state.GuardSystemState) id.GuardSystemID { return v.SystemID },
		func(v *state.GuardSystemState) error {
			return nil
		},
	)

	return &dataman
}

// ResolveCharacterLevels returns the character's resolved skill and attribute levels, computing them
// only when there's no cached copy or the cached copy is marked dirty. recalculate is never called on
// a hit, so a caller can't accidentally bypass the cache or forget to store the result.
//
// The returned maps are shared: they're the very maps held in the cache, handed to every caller until
// something marks them dirty. Callers -- including game-side code like CombatSystemCalc -- must treat
// them as read-only. Writing through them would corrupt the cache for every other reader, and the
// failure would look like wrong combat numbers rather than a crash. Anything that genuinely needs a
// private copy should call CalculateSkillsAndAttributes instead.
func (dataman *DataManager) ResolveCharacterLevels(
	charID id.CharacterStateID,
	recalculate func() (map[defs.SkillID]int, map[defs.AttributeID]int),
) (skills map[defs.SkillID]int, attrs map[defs.AttributeID]int) {
	if charID == "" {
		logz.Panicln("Dataman", "tried to resolve character levels, but charID was empty")
	}
	entry, exists := dataman.characterLevelsCache[charID]
	if !exists || entry.dirty {
		newSkills, newAttrs := recalculate()
		dataman.characterLevelsCache[charID] = &characterLevelsCache{
			skills: newSkills,
			attrs:  newAttrs,
		}
		return newSkills, newAttrs
	}

	return entry.skills, entry.attrs
}

// MarkCharacterLevelsDirty flags a character's cached levels as stale, so the next read recomputes them.
// Anything that changes a character's base skills, attributes, or traits must call this, or the change
// won't be reflected until something else forces a recompute.
//
// Deliberately a no-op when there's no cached entry. Marking a cache that's empty stale is meaningless
// rather than an error, because a miss recomputes anyway -- and it's very reachable: a character can
// change before anything has read their levels. Sneak XP is the clearest case, since the player earns
// it from moving alone, but nothing in the player's own update reads their levels, so a player can level
// up before any NPC has ever looked at them.
//
// Takes no lock. This is main-loop-only state: character mutation and level-up both happen on the main
// loop, and the background NPC manager reads levels only through its own per-engagement profile cache.
func (dataman *DataManager) MarkCharacterLevelsDirty(charID id.CharacterStateID) {
	if charID == "" {
		logz.Panicln("Dataman", "tried to mark character levels as dirty, but charID was empty")
	}
	entry, exists := dataman.characterLevelsCache[charID]
	if !exists {
		return
	}
	entry.dirty = true
}

func (dataman *DataManager) LoadEmitter(params defs.EmitterParams) {
	if params.ID == "" {
		logz.Panic("id was empty")
	}
	dataman.Emitters[params.ID] = params
}

func (dataman *DataManager) GetEmitter(id string) defs.EmitterParams {
	e, exists := dataman.Emitters[id]
	if !exists {
		logz.Panicln("DataManager", "emitter doesn't exist:", id)
	}
	return e
}

func (dataman *DataManager) LoadCultureGroup(cg defs.CultureGroupDef) {
	dataman.CultureGroupDefs[cg.ID] = cg
}

func (dataman *DataManager) GetCultureGroup(id defs.CultureGroupID) defs.CultureGroupDef {
	cg, exists := dataman.CultureGroupDefs[id]
	if !exists {
		logz.Panicln("DataManager", "culture group not found:", id)
	}
	return cg
}

func (dataman *DataManager) LoadLevelSys(lvlSys *defs.LevelSystemParameters) {
	dataman.LevelSysParams = lvlSys
}

func (dataman *DataManager) LoadCombatSys(combatSys defs.CombatSystemCalc) {
	dataman.CombatSystemCalc = combatSys
}

func (dataman *DataManager) LoadStealthSys(stealthSys defs.StealthSystemCalc) {
	dataman.StealthSystemCalc = stealthSys
}

func (dataman *DataManager) LoadMapGenerator(gen defs.MapGenerator) {
	if gen.ID == "" {
		logz.Panicln("DataManager", "book def ID was empty")
	}

	if _, exists := dataman.MapGenerators[gen.ID]; exists {
		logz.Panicln("DataManager", "map generator already exists:", gen.ID)
	}

	dataman.MapGenerators[gen.ID] = gen
}

func (dataman *DataManager) GetMapGenerator(genID string) defs.MapGenerator {
	if genID == "" {
		logz.Panic("id was empty")
	}

	def, exists := dataman.MapGenerators[genID]
	if !exists {
		logz.Panicln("DataManager", "MapGenerator doesn't exist:", genID)
	}

	return def
}

func (dataman *DataManager) LoadBookDef(def defs.BookDef) {
	if def.ID == "" {
		logz.Panicln("DataManager", "book def ID was empty")
	}

	if _, exists := dataman.BookDefs[def.ID]; exists {
		logz.Panicln("DataManager", "book def already exists:", def.ID)
	}

	dataman.BookDefs[def.ID] = def
}

func (dataman *DataManager) GetBookDef(id defs.BookID) defs.BookDef {
	if id == "" {
		logz.Panic("id was empty")
	}

	def, exists := dataman.BookDefs[id]
	if !exists {
		logz.Panicln("DataManager", "book def doesn't exist:", id)
	}

	return def
}

func (dataman *DataManager) LoadContainerGenerator(gen defs.ContainerGenerator) {
	if gen.ID() == "" {
		logz.Panic("ID was empty")
	}
	if _, exists := dataman.ContainerDefs[gen.ID()]; exists {
		logz.Panicln("DataManager", "container def already exists:", gen.ID())
	}
	dataman.ContainerGenerators[gen.ID()] = gen
}

func (dataman *DataManager) GetContainerGenerator(id string) defs.ContainerGenerator {
	gen, exists := dataman.ContainerGenerators[id]
	if !exists {
		logz.Panicln("DataManager", "container generator doesn't exist:", id)
	}
	return gen
}

func (dataman *DataManager) LoadContainerDef(def defs.ContainerDef) {
	if def.ID == "" {
		logz.Panic("def ID was empty")
	}
	if _, exists := dataman.ContainerDefs[def.ID]; exists {
		logz.Panicln("DataManager", "container def already exists:", def.ID)
	}
	dataman.ContainerDefs[def.ID] = def
}

func (dataman *DataManager) GetContainerDef(id string) defs.ContainerDef {
	def, exists := dataman.ContainerDefs[id]
	if !exists {
		logz.Panicln("DataManager", "container def doesn't exist:", id)
	}
	return def
}

func (dataman *DataManager) LoadCharacterGenerator(chargen defs.CharacterGenerator) {
	if chargen.ID == "" {
		panic("id was empty")
	}
	if _, exists := dataman.CharacterGenerators[chargen.ID]; exists {
		logz.Panicln("DataManager", "tried to load character generator, but id already exists:", chargen.ID)
	}
	dataman.CharacterGenerators[chargen.ID] = chargen
}

func (dataman DataManager) GetCharacterGenerator(id string) defs.CharacterGenerator {
	if id == "" {
		panic("id was empty")
	}
	cg, exists := dataman.CharacterGenerators[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get character generator, but id didn't exist:", id)
	}
	return cg
}

func (dataman *DataManager) LoadCultureDef(def defs.CultureDef) {
	if def.ID == "" {
		panic("id was empty")
	}
	if _, exists := dataman.CultureDefs[def.ID]; exists {
		logz.Panicln("DataManager", "tried to load culture def, but id already exists:", def.ID)
	}
	dataman.CultureDefs[def.ID] = def
}

func (dataman *DataManager) GetCultureDef(id defs.CultureID) defs.CultureDef {
	if id == "" {
		panic("id was empty")
	}
	def, exists := dataman.CultureDefs[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get culture def, but id doesn't exist:", id)
	}
	return def
}

func (dataman *DataManager) LoadClassDef(def defs.ClassDef) {
	if def.ID == "" {
		panic("id was empty")
	}
	if _, exists := dataman.ClassDefs[def.ID]; exists {
		logz.Panicln("DataManager", "tried to load class def, but id already exists:", def.ID)
	}
	dataman.ClassDefs[def.ID] = def
}

func (dataman *DataManager) GetClassDef(id defs.ClassDefID) defs.ClassDef {
	if id == "" {
		panic("id was empty")
	}
	def, exists := dataman.ClassDefs[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get class def, but id doesn't exist:", id)
	}
	return def
}

func (dataman *DataManager) LoadScenarioDef(def defs.ScenarioDef) {
	if def.ID == "" {
		panic("id was empty")
	}
	if _, exists := dataman.ScenarioDef[def.ID]; exists {
		logz.Panicln("DataManager", "tried to load scenario def, but id already exists:", def.ID)
	}
	dataman.ScenarioDef[def.ID] = def
}

func (dataman *DataManager) GetScenarioDef(id defs.ScenarioID) defs.ScenarioDef {
	if id == "" {
		panic("id was empty")
	}
	def, exists := dataman.ScenarioDef[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get scenario def, but id doesn't exist:", id)
	}
	return def
}

func (dataman *DataManager) LoadMapDef(def defs.MapDef) {
	if def.ID == "" {
		panic("id was empty")
	}
	if _, exists := dataman.MapDefs[def.ID]; exists {
		logz.Panicln("DataManager", "tried to load map def, but id already exists:", def.ID)
	}
	dataman.MapDefs[def.ID] = def
}

func (dataman *DataManager) GetMapDef(id defs.MapID) defs.MapDef {
	if id == "" {
		panic("id was empty")
	}
	def, exists := dataman.MapDefs[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get map def, but id doesn't exist:", id)
	}
	return def
}

func (dataman *DataManager) LoadMapState(mapState state.MapState) {
	if mapState.ID == "" {
		panic("id was empty")
	}
	if _, exists := dataman.MapStates[mapState.ID]; exists {
		logz.Panicln("DataManager", "tried to load map state, but id already exists:", mapState.ID)
	}
	dataman.MapStates[mapState.ID] = &mapState
}

func (dataman *DataManager) GetMapState(id defs.MapID) *state.MapState {
	if id == "" {
		panic("id was empty")
	}
	mapState, exists := dataman.MapStates[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get map state, but id doesn't exist:", id)
	}
	return mapState
}

func (dataman *DataManager) MapStateExists(id defs.MapID) bool {
	_, exists := dataman.MapStates[id]
	return exists
}

func (dataman *DataManager) LoadScheduleDef(sched defs.ScheduleDef) {
	if sched.ID == "" {
		panic("id was empty")
	}
	if _, exists := dataman.NPCSchedules[sched.ID]; exists {
		logz.Panicln("DataManager", "tried to load schedule def, but id already exists:", sched.ID)
	}
	sched.Validate()
	dataman.NPCSchedules[sched.ID] = sched
}

func (dataman *DataManager) GetScheduleDef(id defs.ScheduleID) defs.ScheduleDef {
	if id == "" {
		panic("id was empty")
	}
	sched, exists := dataman.NPCSchedules[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get schedule def, but id doesn't exist:", id)
	}
	return sched
}

func (dataman *DataManager) LoadCharacterDef(charDef defs.CharacterDef) {
	if charDef.ID == "" {
		panic("id was empty")
	}

	if charDef.Version != defs.CharacterDefVersion {
		logz.Panicln("LoadCharacterDef", "Character def is wrong version! current version:", defs.CharacterDefVersion, "def version:", charDef.Version)
	}

	if _, exists := dataman.CharacterDefs[charDef.ID]; exists {
		logz.Panicln("DataManager", "tried to load character def, but ID already exists:", charDef.ID)
	}

	charDef.Validate()

	dataman.CharacterDefs[charDef.ID] = charDef
}

func (dataman *DataManager) GetCharacterDef(id id.CharacterDefID) defs.CharacterDef {
	if id == "" {
		panic("id was empty")
	}
	def, exists := dataman.CharacterDefs[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get characterDef, but ID was not found", id)
	}
	return def
}

func (dataman *DataManager) LoadCharacterState(charState *state.CharacterState) {
	if charState == nil {
		panic("charstate was nil")
	}
	if charState.ID == "" {
		panic("id was empty")
	}
	if _, exists := dataman.CharacterStates[charState.ID]; exists {
		logz.Panicln("DataManager", "tried to load character state, but ID already exists:", charState.ID)
	}
	dataman.CharacterStates[charState.ID] = charState
}

func (dataman *DataManager) GetCharacterState(id id.CharacterStateID) *state.CharacterState {
	if id == "" {
		panic("id was empty")
	}
	charState, exists := dataman.CharacterStates[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get character state, but ID was not found:", id)
	}
	return charState
}

// RemoveCharacterState deletes a character state entirely, so that GetCharacterState will no longer
// find it and a new World built from this DataManager won't recreate an NPC for it.
//
// Only for characters that were never meant to be permanent -- scenario NPCs, and anything else created
// on the fly. A character that exists in the authored world should not be deleted just because it died:
// its Dead flag is something quests and dialog conditions can ask about. See
// world.characterStateIsTransient for the rule used at corpse expiry.
//
// Panics if the state doesn't exist, since a caller reaching for this thinks the character is there.
func (dataman *DataManager) RemoveCharacterState(id id.CharacterStateID) {
	if id == "" {
		panic("id was empty")
	}
	if _, exists := dataman.CharacterStates[id]; !exists {
		logz.Panicln("DataManager", "tried to remove character state, but ID was not found:", id)
	}
	delete(dataman.CharacterStates, id)
	// Drop any cached resolved levels too. Generated NPCs are deleted at corpse expiry and can be
	// recreated with the same ID, and without this the new character would inherit the old one's skills
	// and attributes.
	delete(dataman.characterLevelsCache, id)
}

// GetNewCharStateID generates a new and unique CharacterStateID that is guaranteed to not be defined in definitionMgr yet.
// Also uses the charDefID as its base, for convenience and search-ability
func (dataman DataManager) GetNewCharStateID(defID id.CharacterDefID) id.CharacterStateID {
	charDef := dataman.GetCharacterDef(defID)
	var charID id.CharacterStateID
	if charDef.Unique {
		// if unique, we just use the def ID
		charID = id.CharacterStateID(defID)
	} else {
		charID = id.CharacterStateID(fmt.Sprintf("%s_%s", defID, utils.GenerateUUID()[:8]))
	}
	if _, exists := dataman.CharacterStates[charID]; exists {
		if charDef.Unique {
			logz.Panicln("DataManager", "Tried to get charStateID for a unique character def, but the base characterDefID was already taken. ensure this characterDef is not instantiated more than once:", defID)
		}
		logz.Panicln("DataManager", "Generated Unique ID for Character State was already registered... is this possible?")
	}
	return charID
}

func (dataman *DataManager) LoadDialogTopic(topic *defs.DialogTopic) {
	if topic.ID == "" {
		logz.Panicln("DataManager", "tried to load dialog topic, but ID was empty")
	}
	if _, exists := dataman.DialogTopics[topic.ID]; exists {
		logz.Panicln("DataManager", "tried to load dialog topic, but a topic with the same ID already exists:", topic.ID)
	}
	topic.Validate()
	dataman.DialogTopics[topic.ID] = topic
}

func (dataman DataManager) GetDialogTopic(id defs.TopicID) *defs.DialogTopic {
	topic, exists := dataman.DialogTopics[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get dialog topic, but no topic with the given id was found:", id)
	}
	return topic
}

func (dataman *DataManager) LoadDialogProfile(profile *defs.DialogProfileDef) {
	if profile.ProfileID == "" {
		logz.Panicln("DataManager", "tried to load dialog profile, but profile ID was empty")
	}
	if _, exists := dataman.DialogProfiles[profile.ProfileID]; exists {
		logz.Panicln("DataManager", "tried to load dialog profile, but a profile with the same ID already exists:", profile.ProfileID)
	}
	dataman.DialogProfiles[profile.ProfileID] = profile
}

func (dataman DataManager) GetDialogProfile(id defs.DialogProfileID) *defs.DialogProfileDef {
	profile, exists := dataman.DialogProfiles[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get dialog profile, but no profile with the given id was found:", id)
	}
	return profile
}

func (dataman *DataManager) LoadDialogProfileState(profileState *state.DialogProfileState) {
	if profileState.ProfileID == "" {
		logz.Panicln("DataManager", "tried to load dialog profile state, but profile ID was empty")
	}
	if _, exists := dataman.DialogProfileStates[profileState.ProfileID]; exists {
		logz.Panicln("DataManager", "tried to load dialog profile state, but a profile with the same ID already exists:", profileState.ProfileID)
	}
	dataman.DialogProfileStates[profileState.ProfileID] = profileState
}

func (dataman DataManager) GetDialogProfileState(id defs.DialogProfileID) *state.DialogProfileState {
	profileState, exists := dataman.DialogProfileStates[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get dialog profile state, but no profile with the given id was found:", id)
	}
	return profileState
}

func (dataman DataManager) DialogProfileStateExists(id defs.DialogProfileID) bool {
	if id == "" {
		panic("id was empty")
	}
	_, exists := dataman.DialogProfileStates[id]
	return exists
}

func (dataman *DataManager) LoadTraitDef(trait defs.Trait) {
	if trait.ID == "" {
		logz.Panicln("DataManager", "tried to load trait, but ID was empty")
	}
	if _, exists := dataman.TraitDefs[trait.ID]; exists {
		logz.Panicln("DataManager", "tried to load in a new trait, but an existing trait of the same ID already exists:", trait.ID)
	}
	dataman.TraitDefs[trait.ID] = trait
}

func (dataman DataManager) GetTraitDef(id defs.TraitID) defs.Trait {
	trait, exists := dataman.TraitDefs[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get trait by ID that doesn't exist:", id)
	}
	return trait
}

func (dataman *DataManager) LoadAttributeDef(attr defs.AttributeDef) {
	if attr.ID == "" {
		logz.Panicln("DataManager", "tried to load attribute, but ID was empty")
	}
	if _, exists := dataman.AttributeDefs[attr.ID]; exists {
		logz.Panicln("DataManager", "tried to load in a new attribute, but an existing attribute of the same ID already exists:", attr.ID)
	}
	dataman.AttributeDefs[attr.ID] = attr
}

func (dataman DataManager) GetAttributeDef(id defs.AttributeID) defs.AttributeDef {
	attrDef, exists := dataman.AttributeDefs[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get attribute by ID that doesn't exist:", id)
	}
	return attrDef
}

func (dataman *DataManager) LoadSkillDef(sk defs.SkillDef) {
	if sk.ID == "" {
		logz.Panicln("DataManager", "tried to load skill, but ID was empty")
	}
	if _, exists := dataman.SkillDefs[sk.ID]; exists {
		logz.Panicln("DataManager", "tried to load in a new skill, but an existing skill of the same ID already exists:", sk.ID)
	}
	dataman.SkillDefs[sk.ID] = sk
}

func (dataman DataManager) GetSkillDef(id defs.SkillID) defs.SkillDef {
	if id == "" {
		panic("id was empty")
	}
	skillDef, exists := dataman.SkillDefs[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get skill by ID that doesn't exist:", id)
	}
	return skillDef
}

// LoadDriveDef registers a personality drive's catalog entry.
//
// Drives are authored by the game project as a closed list, so a duplicate ID here means two catalog
// entries claiming the same drive and every lookup by that ID would be ambiguous. That's a data bug, so
// it panics rather than overwriting, matching the other def loaders.
func (dataman *DataManager) LoadDriveDef(drive defs.DriveDef) {
	if drive.ID == "" {
		logz.Panicln("DataManager", "tried to load drive, but ID was empty")
	}
	if _, exists := dataman.DriveDefs[drive.ID]; exists {
		logz.Panicln("DataManager", "tried to load in a new drive, but an existing drive of the same ID already exists:", drive.ID)
	}
	dataman.DriveDefs[drive.ID] = drive
}

// GetDriveDef returns a drive's catalog entry.
//
// Note this panics on an unknown ID, but nothing writes to Drives for a drive that was never loaded, so
// a trait referencing a drive with no DriveDef is a data bug worth catching loudly rather than a
// legitimate lookup miss.
func (dataman DataManager) GetDriveDef(id defs.DriveID) defs.DriveDef {
	if id == "" {
		panic("id was empty")
	}
	driveDef, exists := dataman.DriveDefs[id]
	if !exists {
		logz.Panicln("DataManager", "tried to get drive by ID that doesn't exist:", id)
	}
	return driveDef
}

func (dataman *DataManager) LoadBodyPartDef(partDef defs.SelectedPartDef) {
	if partDef.ID == "" {
		logz.Panicln("DataManager", "tried to load body part def, but ID is empty")
	}
	if _, exists := dataman.BodyPartDefs[partDef.ID]; exists {
		logz.Panicln("DataManager", "tried to load in a new entity body part def, but the id already exists:", partDef.ID)
	}
	dataman.BodyPartDefs[partDef.ID] = partDef
}

func (dataman DataManager) GetBodyPartDef(id defs.BodyPartID) defs.SelectedPartDef {
	partDef, exists := dataman.BodyPartDefs[id]
	if !exists {
		logz.Panicln("DataManager", "entity body part def not found:", id)
	}
	return partDef
}

func (dataman *DataManager) LoadItemDefs(itemDefs []defs.ItemDef) {
	for _, itemDef := range itemDefs {
		itemDef.Validate()
		id := itemDef.ID
		if _, exists := dataman.ItemDefs[id]; exists {
			logz.Panicln("DataManager", "tried to load item def, but item with same idea already existed:", id)
		}
		dataman.ItemDefs[id] = itemDef
	}
}

func (dataman *DataManager) GetItemDef(defID defs.ItemID) defs.ItemDef {
	itemDef, exists := dataman.ItemDefs[defID]
	if !exists {
		logz.Panicln("DataManager", "item def not found:", defID)
	}
	return itemDef
}

func (dataman *DataManager) LoadShopkeeperDef(sk defs.ShopkeeperDef) {
	dataman.ShopkeeperDefs[sk.ID] = &sk
}

func (dataman *DataManager) GetShopkeeperDef(id defs.ShopID) *defs.ShopkeeperDef {
	shopkeeper, exists := dataman.ShopkeeperDefs[id]
	if !exists {
		logz.Panicf("shopkeeperID not found in defintionManager: %s", id)
	}
	return shopkeeper
}

func (dataman *DataManager) LoadShopkeeperState(sk state.ShopkeeperState) {
	dataman.ShopkeeperStates[sk.ShopID] = &sk
}

func (dataman DataManager) ShopkeeperStateExists(id defs.ShopID) bool {
	_, exists := dataman.ShopkeeperStates[id]
	return exists
}

func (dataman *DataManager) GetShopkeeperState(id defs.ShopID) *state.ShopkeeperState {
	shopkeeper, exists := dataman.ShopkeeperStates[id]
	if !exists {
		logz.Panicf("shopkeeperID not found in defintionManager: %s", id)
	}
	return shopkeeper
}

func (dataman *DataManager) LoadFootstepSFXDef(sfxDef defs.FootstepSFXDef) {
	id := sfxDef.ID
	if id == "" {
		panic("id was empty")
	}

	if _, exists := dataman.FootstepSFXDefs[id]; exists {
		logz.Panicln("DataManager", "tried to load footstep sfx def that already exists:", id)
	}
	dataman.FootstepSFXDefs[id] = sfxDef
}

func (dataman *DataManager) GetFootstepSFXDef(id defs.FootstepSFXDefID) defs.FootstepSFXDef {
	if id == "" {
		panic("id was empty")
	}
	sfxDef, exists := dataman.FootstepSFXDefs[id]
	if !exists {
		logz.Panicln("DataManager", "tried to load footstepSfxDef that doesn't exist yet:", id)
	}
	return sfxDef
}

func (dataman *DataManager) Validate() {
	fail := false
	// ensure that all topics mentioned in dialog profiles are defined
	for _, dp := range dataman.DialogProfiles {
		for _, topic := range dp.TopicsIDs {
			if _, exists := dataman.DialogTopics[topic]; !exists {
				logz.Printf("Dialog Topic", "dialog topic %s was found in profile %s topics list, but dialog topic def does not exist.", topic, dp.ProfileID)
				fail = true
			}
		}
		for _, topic := range dp.KnowledgeTopics {
			if _, exists := dataman.DialogTopics[topic]; !exists {
				logz.Printf("Dialog Topic", "dialog topic %s was found in profile %s knowledge topics, but dialog topic def does not exist.", topic, dp.ProfileID)
				fail = true
			}
		}
	}

	if fail {
		panic("Datamanager validation failed!")
	}
}
