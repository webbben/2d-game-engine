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
	PersuasionSystem  defs.PersuasionSystem
	CombatSystemCalc  defs.CombatSystemCalc
	StealthSystemCalc defs.StealthSystemCalc
	LevelSysParams    *defs.LevelSystemParameters

	GuardSystemDefs   Registry[id.GuardSystemID, defs.GuardSystemDef]
	GuardSystemStates Registry[id.GuardSystemID, *state.GuardSystemState]

	MapDefs             Registry[id.MapID, defs.MapDef]
	MapStates           Registry[id.MapID, *state.MapState]
	MapGenerators       Registry[string, defs.MapGenerator]
	ContainerDefs       Registry[string, defs.ContainerDef]
	ContainerGenerators Registry[string, defs.ContainerGenerator]
	BookDefs            Registry[id.BookID, defs.BookDef]
	Emitters            Registry[string, defs.EmitterParams]

	ScenarioDefs Registry[defs.ScenarioID, defs.ScenarioDef]

	ItemDefs         Registry[id.ItemID, defs.ItemDef]
	HarvestYieldDefs Registry[id.HarvestYieldID, defs.HarvestYieldDef]

	ShopkeeperDefs      Registry[defs.ShopID, *defs.ShopkeeperDef]
	ShopkeeperStates    Registry[defs.ShopID, *state.ShopkeeperState]
	DialogProfiles      Registry[defs.DialogProfileID, *defs.DialogProfileDef]
	DialogProfileStates Registry[defs.DialogProfileID, *state.DialogProfileState]
	DialogTopics        Registry[defs.TopicID, *defs.DialogTopic]

	NPCSchedules Registry[defs.ScheduleID, defs.ScheduleDef]

	BodyPartDefs    Registry[defs.BodyPartID, defs.SelectedPartDef] // only for body "skin" parts (not for equipment, since those are part of item defs)
	FootstepSFXDefs Registry[id.FootstepSFXDefID, defs.FootstepSFXDef]

	CharacterDefs        Registry[id.CharacterDefID, defs.CharacterDef]
	CharacterStates      Registry[id.CharacterStateID, *state.CharacterState]
	characterLevelsCache map[id.CharacterStateID]*characterLevelsCache
	CharacterGenerators  Registry[string, defs.CharacterGenerator]

	AttributeDefs    Registry[id.AttributeID, defs.AttributeDef]
	SkillDefs        Registry[id.SkillID, defs.SkillDef]
	TraitDefs        Registry[id.TraitID, defs.Trait]
	ClassDefs        Registry[defs.ClassDefID, defs.ClassDef]
	CultureDefs      Registry[id.CultureID, defs.CultureDef]
	CultureGroupDefs Registry[id.CultureGroupID, defs.CultureGroupDef]

	DriveDefs Registry[id.DriveID, defs.DriveDef]
}

type characterLevelsCache struct {
	skills map[id.SkillID]int
	attrs  map[id.AttributeID]int
	dirty  bool
}

func NewDataManager() *DataManager {
	dataman := DataManager{
		characterLevelsCache: make(map[id.CharacterStateID]*characterLevelsCache),
	}

	dataman.MapDefs = NewRegistry("MapDefs", func(v defs.MapDef) id.MapID { return v.ID }, func(md defs.MapDef) error { md.Validate(); return nil })
	dataman.MapStates = NewRegistry("MapStates", func(ms *state.MapState) id.MapID { return ms.ID }, func(ms *state.MapState) error { return nil })
	dataman.MapGenerators = NewRegistry("MapGenerators", func(mg defs.MapGenerator) string { return mg.ID }, func(mg defs.MapGenerator) error { mg.Validate(); return nil })
	dataman.ContainerDefs = NewRegistry("ContainerDefs", func(cd defs.ContainerDef) string { return cd.ID }, func(cd defs.ContainerDef) error { return nil })
	dataman.ContainerGenerators = NewRegistry("ContainerGenerators", func(cg defs.ContainerGenerator) string { return cg.ID() }, func(cg defs.ContainerGenerator) error { return nil })
	dataman.GuardSystemDefs = NewRegistry("GuardSystemDefs", func(v defs.GuardSystemDef) id.GuardSystemID { return v.SystemID }, func(v defs.GuardSystemDef) error { return nil })
	dataman.GuardSystemStates = NewRegistry("GuardSystemStates", func(v *state.GuardSystemState) id.GuardSystemID { return v.SystemID }, func(v *state.GuardSystemState) error { return nil })
	dataman.BookDefs = NewRegistry("BookDefs", func(bd defs.BookDef) id.BookID { return bd.ID }, func(bd defs.BookDef) error { return nil })
	dataman.Emitters = NewRegistry("Emitters", func(ep defs.EmitterParams) string { return ep.ID }, func(ep defs.EmitterParams) error { return nil })
	dataman.ScenarioDefs = NewRegistry("ScenarioDefs", func(sd defs.ScenarioDef) defs.ScenarioID { return sd.ID }, func(sd defs.ScenarioDef) error { return nil })

	dataman.ItemDefs = NewRegistry("ItemDefs", func(v defs.ItemDef) id.ItemID { return v.ID }, func(v defs.ItemDef) error { v.Validate(); return nil })
	dataman.HarvestYieldDefs = NewRegistry(
		"HarvestYieldDefs",
		func(hyd defs.HarvestYieldDef) id.HarvestYieldID { return hyd.ID },
		func(hyd defs.HarvestYieldDef) error {
			hyd.Validate()
			return nil
		},
	)
	dataman.ShopkeeperDefs = NewRegistry("ShopkeeperDefs", func(v *defs.ShopkeeperDef) defs.ShopID { return v.ID }, func(v *defs.ShopkeeperDef) error { return nil })
	dataman.ShopkeeperStates = NewRegistry("ShopkeeperStates", func(v *state.ShopkeeperState) defs.ShopID { return v.ShopID }, func(v *state.ShopkeeperState) error { return nil })
	dataman.DialogProfiles = NewRegistry("DialogProfiles", func(v *defs.DialogProfileDef) defs.DialogProfileID { return v.ProfileID }, func(v *defs.DialogProfileDef) error {
		for _, moment := range v.Moments {
			moment.Validate()
		}
		return nil
	})
	dataman.DialogProfileStates = NewRegistry("DialogProfileStates", func(v *state.DialogProfileState) defs.DialogProfileID { return v.ProfileID }, func(v *state.DialogProfileState) error { return nil })
	dataman.DialogTopics = NewRegistry("DialogTopics", func(v *defs.DialogTopic) defs.TopicID { return v.ID }, func(v *defs.DialogTopic) error { v.Validate(); return nil })

	dataman.NPCSchedules = NewRegistry("NPCSchedules", func(v defs.ScheduleDef) defs.ScheduleID { return v.ID }, func(v defs.ScheduleDef) error { v.Validate(); return nil })
	dataman.BodyPartDefs = NewRegistry("BodyPartDefs", func(v defs.SelectedPartDef) defs.BodyPartID { return v.ID }, func(v defs.SelectedPartDef) error { return nil })
	dataman.FootstepSFXDefs = NewRegistry("FootstepSFXDefs", func(v defs.FootstepSFXDef) id.FootstepSFXDefID { return v.ID }, func(v defs.FootstepSFXDef) error { return nil })

	dataman.CharacterDefs = NewRegistry("CharacterDefs", func(v defs.CharacterDef) id.CharacterDefID { return v.ID }, func(v defs.CharacterDef) error {
		if v.Version != defs.CharacterDefVersion {
			return fmt.Errorf("character def wrong version: current=%d def=%d id=%s", defs.CharacterDefVersion, v.Version, v.ID)
		}
		v.Validate()
		return nil
	})
	dataman.CharacterStates = NewRegistry("CharacterStates", func(v *state.CharacterState) id.CharacterStateID { return v.ID }, func(v *state.CharacterState) error { return nil })
	dataman.CharacterGenerators = NewRegistry("CharacterGenerators", func(v defs.CharacterGenerator) string { return v.ID }, func(v defs.CharacterGenerator) error { return nil })

	dataman.AttributeDefs = NewRegistry("AttributeDefs", func(v defs.AttributeDef) id.AttributeID { return v.ID }, func(v defs.AttributeDef) error { return nil })
	dataman.SkillDefs = NewRegistry("SkillDefs", func(v defs.SkillDef) id.SkillID { return v.ID }, func(v defs.SkillDef) error { return nil })
	dataman.TraitDefs = NewRegistry("TraitDefs", func(v defs.Trait) id.TraitID { return v.ID }, func(v defs.Trait) error { return nil })
	dataman.ClassDefs = NewRegistry("ClassDefs", func(v defs.ClassDef) defs.ClassDefID { return v.ID }, func(v defs.ClassDef) error { return nil })
	dataman.CultureDefs = NewRegistry("CultureDefs", func(v defs.CultureDef) id.CultureID { return v.ID }, func(v defs.CultureDef) error { return nil })
	dataman.CultureGroupDefs = NewRegistry("CultureGroupDefs", func(v defs.CultureGroupDef) id.CultureGroupID { return v.ID }, func(v defs.CultureGroupDef) error { return nil })
	dataman.DriveDefs = NewRegistry("DriveDefs", func(v defs.DriveDef) id.DriveID { return v.ID }, func(v defs.DriveDef) error { return nil })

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
	recalculate func() (map[id.SkillID]int, map[id.AttributeID]int),
) (skills map[id.SkillID]int, attrs map[id.AttributeID]int) {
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

func (dataman *DataManager) LoadLevelSys(lvlSys *defs.LevelSystemParameters) {
	dataman.LevelSysParams = lvlSys
}

func (dataman *DataManager) LoadCombatSys(combatSys defs.CombatSystemCalc) {
	dataman.CombatSystemCalc = combatSys
}

func (dataman *DataManager) LoadStealthSys(stealthSys defs.StealthSystemCalc) {
	dataman.StealthSystemCalc = stealthSys
}

func (dataman *DataManager) LoadPersuasionSys(persuasionSys defs.PersuasionSystem) {
	dataman.PersuasionSystem = persuasionSys
}

func (dataman *DataManager) RemoveCharacterState(id id.CharacterStateID) {
	if id == "" {
		panic("id was empty")
	}
	if !dataman.CharacterStates.Remove(id) {
		logz.Panicln("DataManager", "tried to remove character state, but ID was not found:", id)
	}
	delete(dataman.characterLevelsCache, id)
}

func (dataman DataManager) GetNewCharStateID(defID id.CharacterDefID) id.CharacterStateID {
	charDef := dataman.CharacterDefs.Get(defID)
	var charID id.CharacterStateID
	if charDef.Unique {
		charID = id.CharacterStateID(defID)
	} else {
		charID = id.CharacterStateID(fmt.Sprintf("%s_%s", defID, utils.GenerateUUID()[:8]))
	}
	if dataman.CharacterStates.Exists(charID) {
		if charDef.Unique {
			logz.Panicln("DataManager", "Tried to get charStateID for a unique character def, but the base characterDefID was already taken. ensure this characterDef is not instantiated more than once:", defID)
		}
		logz.Panicln("DataManager", "Generated Unique ID for Character State was already registered... is this possible?")
	}
	return charID
}

func (dataman *DataManager) Validate() {
	fail := false
	// ensure that all topics mentioned in dialog profiles are defined
	for _, dp := range dataman.DialogProfiles.All() {
		for _, topic := range dp.TopicsIDs {
			if !dataman.DialogTopics.Exists(topic) {
				logz.Printf("Dialog Topic", "dialog topic %s was found in profile %s topics list, but dialog topic def does not exist.", topic, dp.ProfileID)
				fail = true
			}
		}
		for _, topic := range dp.KnowledgeTopics {
			if !dataman.DialogTopics.Exists(topic) {
				logz.Printf("Dialog Topic", "dialog topic %s was found in profile %s knowledge topics, but dialog topic def does not exist.", topic, dp.ProfileID)
				fail = true
			}
		}
	}

	if fail {
		panic("Datamanager validation failed!")
	}
}
