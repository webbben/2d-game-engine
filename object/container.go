package object

import (
	"fmt"

	"github.com/webbben/2d-game-engine/audio"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/screen"
	"github.com/webbben/2d-game-engine/tiled/properties"
)

type Container struct {
	open          bool
	changingState bool
	openSFXID     id.SoundID
	closeSFXID    id.SoundID
}

func (obj *Object) activateContainer() ObjectUpdateResult {
	if obj.Type != TypeContainer {
		panic("tried to activate container, but object is not a container")
	}
	if obj.Container.changingState {
		// can't open or close a gate if it's already changing state
		return ObjectUpdateResult{}
	}

	obj.Container.changingState = true
	obj.Container.open = !obj.Container.open

	if obj.Container.open {
		if obj.Container.openSFXID != "" {
			obj.AudioMgr.PlaySound(obj.Container.openSFXID, 0.5, audio.PlaySoundParams{})
		}
	} else {
		if obj.Container.closeSFXID != "" {
			obj.AudioMgr.PlaySound(obj.Container.closeSFXID, 0.5, audio.PlaySoundParams{})
		}
	}

	return ObjectUpdateResult{
		UpdateOccurred: true,
	}
}

func (obj *Object) updateContainer() ObjectUpdateResult {
	if obj.Container.changingState {
		if obj.nextFrame(obj.Container.open) {
			obj.Container.changingState = false
			if obj.Container.open {
				// send event to show open container screen
				obj.eventBus.Publish(defs.Event{
					Type: pubsub.SysShowScreen,
					Data: map[string]any{
						"screen_id": config.OpenContainerScreen,
						"params": screen.OpenContainerScreenParams{
							MapID:       obj.mapID,
							ContainerID: obj.ID,
							DisplayName: obj.DisplayName,
						},
					},
				})
			}
		}
		obj.PlayerHovering = false
	}

	return ObjectUpdateResult{}
}

const (
	// data: "obj_id" (int)
	ObjCommandCloseContainer defs.EventType = "obj_cmd_close_container"
)

func (obj *Object) loadContainerObject(props []properties.Property) {
	if openSFX, found := properties.GetStringProperty(properties.PropSFXOpen, props); found {
		obj.Container.openSFXID = id.SoundID(openSFX)
	}
	if closeSFX, found := properties.GetStringProperty(properties.PropSFXClose, props); found {
		obj.Container.closeSFXID = id.SoundID(closeSFX)
	}

	subID := fmt.Sprintf("%s_obj_%v", obj.mapID, obj.ID)
	obj.eventBus.Subscribe(subID, ObjCommandCloseContainer, obj.closeContainerCmd)
	obj.subIDs = append(obj.subIDs, subID)
}

func (obj *Object) closeContainerCmd(e defs.Event) {
	objID, ok := e.Data["obj_id"]
	if !ok {
		logz.Panicln("Object", "obj_id not present in closeContainer command event data.", e.Data)
	}
	if objID != obj.ID {
		// wrong container object
		return
	}

	if obj.Container.open {
		obj.Container.open = false
		obj.Container.changingState = true
		if obj.Container.closeSFXID != "" {
			obj.AudioMgr.PlaySound(obj.Container.closeSFXID, 0.5, audio.PlaySoundParams{})
		}
	}
}
