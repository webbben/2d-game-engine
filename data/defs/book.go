package defs

import (
	"github.com/webbben/2d-game-engine/data/id"
	"golang.org/x/image/font"
)

// BookDef defines a "book" in the game. Books are basically just
// a body of text that can appear somewhere in the game, like book items, letter items,
// sign posts, etc.
type BookDef struct {
	ID    id.BookID
	Title string
	Text  string
	Font  font.Face

	OpenSFX  id.SoundID
	CloseSFX id.SoundID

	KnowledgeTopics []TopicID
}
