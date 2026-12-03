package object

import (
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/tiled/properties"
)

type Sign struct {
	bookID id.BookID
}

func (obj *Object) loadSignObject(allProps []properties.Property) {
	bookID, found := properties.GetStringProperty(properties.PropBookID, allProps)
	if !found {
		logz.Panicln("Object", "sign object didnt' have a book_id property.", obj.ID)
	}
	if bookID == "" {
		logz.Panicln("loadSignObject", "book_id was empty!", obj.ID)
	}
	obj.Sign.bookID = id.BookID(bookID)
}

func (obj *Object) activateSign() ObjectUpdateResult {
	if obj.Sign.bookID == "" {
		logz.Panicln("activateSign", "book ID was empty!", obj.ID)
	}

	return ObjectUpdateResult{
		UpdateOccurred: true,
		SignBookID:     obj.Sign.bookID,
	}
}
