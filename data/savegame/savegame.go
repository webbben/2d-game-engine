// Package savegame contains logic that handles saving a game
package savegame

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/datamanager"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/data/state"
	characterstate "github.com/webbben/2d-game-engine/entity/characterState"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/quest"
	"github.com/webbben/2d-game-engine/utils"
	"github.com/webbben/2d-game-engine/utils/files"
)

const (
	TimestampLayout string = "20060102150405"

	// bump on any semantic change to save format, so that old save file versions can be properly identified
	SaveFileVersion = 1
)

// SaveFile contains all the data that can be saved and loaded for an individual playthrough.
type SaveFile struct {
	Version  int // save file version at write time
	SaveTime time.Time

	// Player data that is only defined in the save file:
	// we store the player's character def directly in the save file, instead of a JSON file like the other character defs.
	// the same for the classDef - the default ones are saved in code, but we only store the player's class def here.

	PlayerCustomClass  defs.ClassDef
	PlayerCharacterDef defs.CharacterDef

	// player location, general world info where the player exists
	CurrentMapID    id.MapID
	MapCoords       model.Coords
	CurrentGameTime clock.GameTime

	// TODO: do we need to store information about NPCs around the player?
	// Or, should saves only happen in private maps where other NPCs aren't around?
	// Currently, I'm thinking that saves will only happen when you sleep, and the "save" will be
	// set for the moment you are awake (similar to Stardew Valley). So, I'm not sure that it's important
	// to save NPC state, since they would theoretically have moved to different places and be doing different things
	// by the time the player has woken up.

	// state data for the rest of the game world

	CharacterStates     []state.CharacterState
	DialogProfileStates []state.DialogProfileState
	MapStates           []state.MapState
	ShopkeeperStates    []state.ShopkeeperState
	Quests              QuestStates
	GuardSystemStates   []state.GuardSystemState

	// events state

	FutureScheduledEvents map[clock.GameTime][]defs.Event
}

func (sf SaveFile) validate() {
	if sf.SaveTime.IsZero() {
		logz.Panic("save time is zero value")
	}
	if sf.CurrentMapID == "" {
		logz.Panic("current map ID is empty")
	}
	if sf.CurrentGameTime < 0 {
		logz.Panic("CurrentGameTime is negative")
	}
	if len(sf.CharacterStates) == 0 {
		logz.Warnln("SaveFile", "no character states... this probably shouldn't happen, right?")
	}
	if len(sf.DialogProfileStates) == 0 {
		logz.Warnln("SaveFile", "no dialog profile states... this probably shouldn't happen, right?")
	}
	if len(sf.MapStates) == 0 {
		logz.Warnln("SaveFile", "no map states... this probably shouldn't happen, right?")
	}
	if len(sf.ShopkeeperStates) == 0 {
		logz.Warnln("SaveFile", "no shopkeeper states... this probably shouldn't happen, right?")
	}
}

type QuestStates struct {
	Active    []state.QuestState
	Completed []state.QuestState
	Failed    []state.QuestState
}

func SaveGame(
	dataman *datamanager.DataManager,
	questMgr *quest.QuestManager,
	eventBus *pubsub.EventBus,
	gameTime clock.GameTime,
	mapID id.MapID,
	mapCoords model.Coords,
) (saveFilePath string) {
	sf := SaveFile{
		Version:         SaveFileVersion,
		SaveTime:        time.Now(),
		CurrentGameTime: gameTime,
		CurrentMapID:    mapID,
		MapCoords:       mapCoords,
	}

	// sanity checks; make sure things exist
	utils.PanicAssert(dataman.MapDefs.Exists(mapID), "map def not found in datamanager!")
	_ = dataman.CharacterStates.Get(id.PlayerStateID)

	// get player def
	playerDef := dataman.CharacterDefs.Get(id.PlayerDefID)
	sf.PlayerCharacterDef = playerDef

	// if the player is using a custom class, save that off too.
	if playerDef.IsCustomClassDef {
		playerClass := dataman.ClassDefs.Get(playerDef.ClassDefID)
		sf.PlayerCustomClass = playerClass
	}

	uniqueID := sf.PlayerCharacterDef.UniquePlayerID
	characterstate.ValidateUniquePlayerID(uniqueID)

	// CHARACTER, DIALOG, MAPS, SHOPKEEPER STATES

	for _, st := range dataman.CharacterStates.All() {
		if st.Temp {
			// skip temporary character states, since they shouldn't be saved. (e.g. character states from scenarios)
			continue
		}
		sf.CharacterStates = append(sf.CharacterStates, *st)
	}
	for _, st := range dataman.DialogProfileStates.All() {
		sf.DialogProfileStates = append(sf.DialogProfileStates, *st)
	}
	for _, st := range dataman.MapStates.All() {
		sf.MapStates = append(sf.MapStates, *st)
	}
	for _, st := range dataman.ShopkeeperStates.All() {
		sf.ShopkeeperStates = append(sf.ShopkeeperStates, *st)
	}

	// QUEST STATES

	for _, questState := range questMgr.GetAllQuestStates() {
		// we put them into buckets for the save file just for human ease of accessibility
		switch questState.Status {
		case quest.NotStarted:
			logz.PanicCtx("SaveGame", "state was found for NotStarted quest:", questState.DefID)
		case quest.Active:
			sf.Quests.Active = append(sf.Quests.Active, *questState)
		case quest.Completed:
			sf.Quests.Completed = append(sf.Quests.Completed, *questState)
		case quest.Failed:
			sf.Quests.Failed = append(sf.Quests.Failed, *questState)
		default:
			logz.Panicln("SaveFile", "unrecognized quest status:", questState.Status)
		}
	}

	// GUARD SYSTEMS

	sf.GuardSystemStates = []state.GuardSystemState{}
	for _, st := range dataman.GuardSystemStates.All() {
		sf.GuardSystemStates = append(sf.GuardSystemStates, *st)
	}

	// FUTURE EVENT SCHEDULE

	sf.FutureScheduledEvents = maps.Clone(eventBus.GetFutureEventSchedule())

	// Done: Prepare to Save

	sf.validate()

	timestamp := time.Now().Format(TimestampLayout)
	filename := fmt.Sprintf("%s.json", timestamp)

	config.EnsurePlayerSaveDirExists(uniqueID)
	saveFilePath = config.ResolveSaveFilePath(uniqueID, filename)

	err := files.WriteToJSON(sf, saveFilePath)
	if err != nil {
		logz.Panicln("SAVEGAME", "error while writing save game file:", err.Error())
	}

	logz.Println("GAME SAVED", saveFilePath)

	return saveFilePath
}

type LoadedWorldInfo struct {
	CurrentTime      clock.GameTime
	CurrentMapID     id.MapID
	CurrentMapCoords model.Coords
}

// LoadSave loads the data from a save file. You must pass data and quest managers that already have all of their defs loaded into them.
// The various states will be loaded into these managers.
func LoadSave(saveFilePath string, dataman *datamanager.DataManager, questMgr *quest.QuestManager, eventBus *pubsub.EventBus) (LoadedWorldInfo, error) {
	if dataman == nil {
		panic("dataman was nil")
	}
	if questMgr == nil {
		panic("questMgr was nil")
	}
	if eventBus == nil {
		panic("eventBus was nil")
	}

	info := LoadedWorldInfo{}

	// find save file
	if !config.FileExists(saveFilePath) {
		logz.Warnln("LOADGAME", "failed to find save file:", saveFilePath)
		return info, fmt.Errorf("failed to find save file: %s", saveFilePath)
	}

	// load JSON data into SaveFile
	sf := loadSaveFileStruct(saveFilePath)

	if sf.Version != SaveFileVersion {
		logz.PanicCtx("LOADGAME", "save file version mismatch.", "expected:", SaveFileVersion, "got:", sf.Version)
	}

	// get world info
	info.CurrentTime = sf.CurrentGameTime
	info.CurrentMapID = sf.CurrentMapID
	info.CurrentMapCoords = sf.MapCoords

	// load data and quest managers
	// player defs
	dataman.CharacterDefs.Load(sf.PlayerCharacterDef)

	if sf.PlayerCharacterDef.IsCustomClassDef {
		// player uses a custom class def; load it into dataman from the save file
		dataman.ClassDefs.Load(sf.PlayerCustomClass)
	}

	// states
	for _, st := range sf.CharacterStates {
		if st.AttributeDamage == nil {
			st.AttributeDamage = make(map[id.AttributeID]float64)
		}
		if st.SkillDamage == nil {
			st.SkillDamage = make(map[id.SkillID]float64)
		}
		dataman.CharacterStates.Load(&st)
	}
	for _, st := range sf.DialogProfileStates {
		dataman.DialogProfileStates.Load(&st)
	}
	for _, st := range sf.ShopkeeperStates {
		dataman.ShopkeeperStates.Load(&st)
	}
	for _, st := range sf.MapStates {
		dataman.MapStates.Load(&st)
	}
	for _, st := range sf.GuardSystemStates {
		dataman.GuardSystemStates.Load(&st)
	}

	// quest states
	allQuestStates := []state.QuestState{}
	allQuestStates = append(allQuestStates, sf.Quests.Active...)
	allQuestStates = append(allQuestStates, sf.Quests.Completed...)
	allQuestStates = append(allQuestStates, sf.Quests.Failed...)
	for _, st := range allQuestStates {
		questMgr.LoadQuestState(&st)
	}

	questMgr.CreateEventTypeIndices()

	// future events schedule
	for k, v := range sf.FutureScheduledEvents {
		for _, e := range v {
			eventBus.ScheduleFutureEvent(e, k)
		}
	}

	return info, nil
}

func GetAllExistingCharacters() []defs.ExistingCharacterInfo {
	existingChars := []defs.ExistingCharacterInfo{}

	// each of these should be directories for a single character's saves
	characterSaveDirs := config.GetAllSaveDirs()

	if len(characterSaveDirs) == 0 {
		logz.Println("GetAllExistingCharacters", "no character save directories found.")
		return existingChars
	}

	// for each character save directory, get info about the character and the recent save
	for _, saveDir := range characterSaveDirs {
		charInfo := defs.ExistingCharacterInfo{}
		saveFiles := files.GetListOfFiles(saveDir, true)
		if len(saveFiles) == 0 {
			logz.Panicln("GetAllExistingCharacters", "a character saves directory was empty, and had no save files.")
		}
		// find the most recent save file
		var mostRecentSavePath string
		var mostRecentTime time.Time
		for _, saveFilePath := range saveFiles {
			charInfo.SaveFilePaths = append(charInfo.SaveFilePaths, saveFilePath)
			// the time of the save is in the filename; it's a timestamp.
			// so, parse the filenames into time data, and get the most recent one.
			name := filepath.Base(saveFilePath)
			timestamp := strings.Split(name, ".")[0]
			t, err := time.Parse(TimestampLayout, timestamp)
			if err != nil {
				logz.Panicln("GetAllExistingCharacters", "found save file with malformed timestamp filename. error:", err)
			}
			if t.After(mostRecentTime) || mostRecentSavePath == "" {
				mostRecentTime = t
				mostRecentSavePath = saveFilePath
			}
		}

		// load the data of the most recent save
		charInfo.RecentSave = GetSaveInfo(mostRecentSavePath)
		charInfo.DisplayName = charInfo.RecentSave.CharacterName
		charInfo.UniquePlayerID = charInfo.RecentSave.UniquePlayerID

		existingChars = append(existingChars, charInfo)
	}

	return existingChars
}

func GetSaveInfo(saveFilePath string) defs.SaveInfo {
	logz.Println("GetSaveInfo", saveFilePath)
	si := defs.SaveInfo{}
	si.SaveFilePath = saveFilePath

	sf := loadSaveFileStruct(saveFilePath)

	si.CharacterName = sf.PlayerCharacterDef.DisplayName
	si.LastPlay = sf.SaveTime
	si.UniquePlayerID = sf.PlayerCharacterDef.UniquePlayerID
	si.CurrentMapID = sf.CurrentMapID
	si.CurrentGameTime = sf.CurrentGameTime

	return si
}

func loadSaveFileStruct(saveFilePath string) SaveFile {
	var sf SaveFile

	fileData, err := os.ReadFile(saveFilePath)
	if err != nil {
		logz.Panicln("loadSaveFileStruct", "failed to read save file:", err)
	}

	err = json.Unmarshal(fileData, &sf)
	if err != nil {
		logz.Panicln("loadSaveFileStruct", "failed to unmarshal save file data:", err)
	}

	sf.validate()

	return sf
}
