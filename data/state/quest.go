package state

import (
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
)

// QuestState defines the current state of a quest.
type QuestState struct {
	DefID        id.QuestID
	CurrentStage id.QuestStageID
	Status       defs.QuestStatus
}
