package pubsub

import (
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
)

const (
	// for queueing up an event to broadcast in the future. not noticed by global event subscribers.
	//
	// data:
	// 	- "event" (defs.Event) the event that will be scheduled
	// 	- "time" (defs.GameTime) the future time when the event should fire. only is specific to the hour.
	//
	// 	WARNING: Since future scheduled events may be serialized into JSON in save files, event data must not be read and directly type-asserted to any specific custom types (e.g. alias types for IDs).
	// 	Data serialized into JSON loses its association with a custom type, and so type assertions would thereafter fail.
	EventScheduleFutureEvent defs.EventType = "schedule_future_event"

	// General world

	// EventVisitMap fires once a map is fully set up and the player is placed in it: after regular
	// NPCs and the player's followers have been added (published by World.publishVisitMap, after the
	// load sequence completes). Subscribe to this for location-based behavior such as dialog moments.
	//
	// data:
	// 	- "MapID" (string)
	// 	- "MapDisplayName" (string)
	// 	- "FromMapID" (string; the map the player just left, empty on the first load)
	EventVisitMap defs.EventType = "visit_map"
	// event called on every hour; can be used for tracking time passage
	// data: "hour" (int), "gameTime" (GameTime)
	EventTimePass defs.EventType = "time_pass"
	// called when an NPC changes maps
	// data: "charStateID" (charStateID), "to" (mapID), "from" (mapID),
	EventMapOccupancyChange defs.EventType = "npc_map_occupancy_change"

	// Maps

	EventUnlock  defs.EventType = "unlock"   // data: "mapID" (string), "lockID" (string)
	EventSetLock defs.EventType = "set_lock" // data: "mapID" (string), "lockID" (string)

	// Quests

	EventQuestStarted      defs.EventType = "quest_started"       // a quest is started by the player
	EventQuestStageEntered defs.EventType = "quest_stage_entered" // data: "questID" (string), "stageID" (string)

	// Dialog & Topics

	EventDialogStarted defs.EventType = "dialog_started"
	EventDialogEnded   defs.EventType = "dialog_ended"

	EventNewKnowledgeTopic defs.EventType = "new_knowledge_topic" // data: "topicID" (string), "topicDisplayName" (string)

	// Objects

	EventObjectActivated defs.EventType = "object_activated"

	// Items

	EventAddItem       defs.EventType = "add_item"    // data: "itemID" (string/itemID), "quantity" (int)
	EventGoldChange    defs.EventType = "gold_change" // data: "amount" (int, non-zero)
	EventInventoryFull defs.EventType = "inventory_full"
	EventDropItem      defs.EventType = "drop_item" // data: "itemID" (string/itemID), "quantity" (int), "droppedBy" (string/charStateID)

	// Player

	EventRoleAdded   defs.EventType = "role_added"   // data: "roleID" (string)
	EventRoleRemoved defs.EventType = "role_removed" // data: "roleID" (string)

	// Skills

	EventSkillLevelUp defs.EventType = "skill_level_up" // data: "struct" (pubsub.SkillLevelUpEventData)
	EventLevelUpReady defs.EventType = "level_up_ready" // data: "charID" (string/charStateID)

	// Entity Effects

	// data:
	// 	- "charID": string/charStateID
	// 	- "effectID": string/effectID
	// 	- "sourceID": string
	// 	- "sourceName": string
	// 	- "description": string
	EventEntityEffectExpired defs.EventType = "entity_effect_expired"

	// data:
	// 	- "charID": string/charStateID
	// 	- "effectID": string/effectID
	// 	- "sourceID": string
	// 	- "sourceName": string
	// 	- "description": string
	EventEntityEffectApplied defs.EventType = "entity_effect_applied"

	// Entity Interactions

	// data:
	// 	- "observer" (string/charStateID)
	// 	- "target" (string/charStateID)
	EventEntitySpotted defs.EventType = "entity_spotted"

	// data:
	// 	- "attacker" (string/charStateID)
	// 	- "receiver" (string/charStateID)
	// 	- "damage" (int)
	// 	- "blocked" (bool)
	EventAttackEntity defs.EventType = "attack_entity"
)

// DataKey is the commonly used key in the Data map of an event to store specific structs.
// If this isn't used, then the event type should include specific keys info in its own description.
//
// e.g. event.Data[DataKey]
const DataKey string = "struct"

type EventObjectActivatedData struct {
	ObjectType  string // the type of object that was activated
	ActivatorID string // who activated the object
}

type SkillLevelUpEventData struct {
	CharacterStateID id.CharacterStateID
	SkillID          id.SkillID
	NewLevel         int // new base level, after increase
}
