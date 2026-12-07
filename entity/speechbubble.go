package entity

import (
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/imgutil/rendering"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/ui/box"
	"github.com/webbben/2d-game-engine/ui/overlay"
	"github.com/webbben/2d-game-engine/ui/text"
	"github.com/webbben/2d-game-engine/utils"
	"golang.org/x/image/font"
)

type SpeechBubble struct {
	speechBubbleFont     font.Face
	speechBubbleImg      *ebiten.Image
	speechBubbleText     string
	speechBubbleDuration time.Duration
	speechBubbleCreation time.Time
	showSpeechBubble     bool
	fader                rendering.Fader
	fading               bool // true once the bubble has started fading out
}

// speechBubbleFadeFactor is the per-frame exponential easing factor for fading the bubble in/out.
// At 60fps, ~0.4s to go from fully transparent to fully opaque (or back).
const speechBubbleFadeFactor = 0.12

func (sb SpeechBubble) Done() bool {
	if sb.speechBubbleCreation.IsZero() {
		logz.Panic("speech bubble creation time is zero? was it not set or was the speech bubble not made with constructor?")
	}
	return time.Since(sb.speechBubbleCreation) > sb.speechBubbleDuration
}

// Update advances the speech bubble's fade animation, and reports whether the bubble has fully
// faded out and should be removed from its entity.
func (sb *SpeechBubble) Update() bool {
	if !sb.fading && sb.Done() {
		sb.fading = true
		sb.fader.TargetScale = 0
	}
	sb.fader.Update()
	return sb.fading && sb.fader.ReachedTarget()
}

type SpeechBubbleParams struct {
	Font          font.Face
	Duration      time.Duration
	BoxTileset    string
	BoxTileOrigin int
}

func NewSpeechBubble(s string, params SpeechBubbleParams) *SpeechBubble {
	if params.BoxTileset == "" {
		logz.Panic("Box tileset was empty")
	}
	if params.Font == nil {
		params.Font = config.DefaultFont
	}
	sb := &SpeechBubble{
		speechBubbleFont:     params.Font,
		speechBubbleDuration: params.Duration,
		speechBubbleCreation: time.Now(),
	}
	// start fully transparent and fade in
	sb.fader = rendering.NewFader(0, speechBubbleFadeFactor)
	sb.fader.TargetScale = 1

	b := box.NewBox(params.BoxTileset, params.BoxTileOrigin)

	dx, _, _ := text.GetStringSize(s, params.Font)
	tilesize := int(config.TileSize * config.GameScale)
	// round up to minimum tiles to contain the string
	width := utils.RoundUpToTile(dx, tilesize)
	// speech bubbles have slim border tiles, so add extra width so text doesn't spill out
	width += tilesize * 2
	// ensure minimum width
	width = max(tilesize*3, width)
	height := tilesize * 3
	boxImg := b.BuildBoxImage(width, height, config.GameScale)
	sb.speechBubbleText = s
	sb.showSpeechBubble = true

	sb.speechBubbleImg = ebiten.NewImage(width, height)
	rendering.DrawImage(sb.speechBubbleImg, boxImg, 0, 0, 0)

	// center text in bubble
	x, y := text.CenterTextInRect(s, params.Font, model.NewRect(0, 0, float64(width), float64(height)))
	text.DrawShadowText(sb.speechBubbleImg, sb.speechBubbleText, sb.speechBubbleFont, float64(x), float64(y), nil, nil, 0, 0)

	return sb
}

func (sb *SpeechBubble) Draw(screen *ebiten.Image, x, y float64) {
	op := &ebiten.DrawImageOptions{}
	sb.fader.SetDrawOps(op)
	rendering.DrawImageWithOps(screen, sb.speechBubbleImg, x, y, 0, op)
}

func (sb *SpeechBubble) DrawOverlay(om *overlay.OverlayManager, x, y float64) {
	op := &ebiten.DrawImageOptions{}
	sb.fader.SetDrawOps(op)
	om.AddOverlayWithOps(sb.speechBubbleImg, x, y, op)
}
