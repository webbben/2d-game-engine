// Package textfield provides a textfield input UI component
package textfield

import (
	"image"
	"image/color"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/exp/textinput"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"github.com/webbben/2d-game-engine/imgutil/rendering"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/mouse"
	"github.com/webbben/2d-game-engine/utils"
	"golang.org/x/image/font"

	internaltext "github.com/webbben/2d-game-engine/ui/text"
)

const (
	textPaddingX    = 5
	cursorBlinkTick = 30
)

// TextField is a single-line text input field backed by textinput.Composer.
//
// TextField must be used through a pointer. The Composer callbacks are bound to the receiver,
// so copying a TextField by value would route IME events to the original instance.
type TextField struct {
	bounds image.Rectangle

	text     string
	selStart int // byte offsets
	selEnd   int

	composer            textinput.Composer
	composition         string
	compositionSelStart int

	// imeTextStart/End are the absolute byte bounds in t.text
	// of the TextBeforeCaret + TextAfterCaret slice handed to the IME.
	imeTextStart int
	imeTextEnd   int

	offset int // horizontal scroll offset in pixels

	fontFace     text.Face
	numericOnly  bool
	allowSpecial bool
	maxCharLen   int

	textColor   color.Color
	borderColor color.Color
	bgColor     color.Color

	mouseBehavior mouse.MouseBehavior

	textBox *ebiten.Image // holds the text so it can be clipped to the bounds

	showCursor  bool
	cursorTicks int

	focused bool
}

type TextFieldParams struct {
	WidthPx            int
	FontFace           font.Face
	AllowSpecial       bool // if set, special characters can be input. NumericOnly disables this.
	NumericOnly        bool // if set, only numbers can be input. no decimals, just integers.
	TextColor          color.Color
	BorderColor        color.Color
	BgColor            color.Color
	MaxCharacterLength int
}

func NewTextField(params TextFieldParams) *TextField {
	utils.PanicAssert(params.FontFace != nil, "no font set")

	if params.TextColor == nil {
		params.TextColor = color.Black
	}
	if params.BorderColor == nil {
		params.BorderColor = params.TextColor
	}

	h, _ := internaltext.GetRealisticFontMetrics(params.FontFace)

	t := &TextField{
		bounds:       image.Rect(0, 0, params.WidthPx, h*2),
		fontFace:     text.NewGoXFace(params.FontFace),
		textBox:      ebiten.NewImage(params.WidthPx, h*2),
		numericOnly:  params.NumericOnly,
		allowSpecial: params.AllowSpecial,
		maxCharLen:   params.MaxCharacterLength,
		textColor:    params.TextColor,
		borderColor:  params.BorderColor,
		bgColor:      params.BgColor,
	}

	t.composer.OnNewSession = t.onNewSession
	t.composer.OnComposition = t.onComposition
	t.composer.OnCommit = t.onCommit
	t.composer.OnEndByUser = t.Blur

	if t.numericOnly {
		t.SetNumber(0)
	}

	return t
}

func (t *TextField) GetText() string {
	return t.text
}

func (t *TextField) GetNumber() int {
	utils.PanicAssert(t.numericOnly, "tried to get number from non-numeric textfield")
	if t.text == "" {
		if t.focused {
			return 0 // user is still editing, so no problem
		}
		logz.Panic("numeric textfield seems to be inactive, but has an empty string value. it should be 0 in this case.")
	}
	v, err := strconv.Atoi(t.text)
	if err != nil {
		logz.Panicf("error converting string to int: %s", err)
	}
	return v
}

func (t *TextField) Dimensions() (dx, dy int) {
	return t.bounds.Dx(), t.bounds.Dy()
}

func (t *TextField) Clear() {
	t.composer.Confirm()
	if t.numericOnly {
		t.SetNumber(0)
		return
	}
	t.text = ""
	t.selStart = 0
	t.selEnd = 0
	t.offset = 0
}

func (t *TextField) SetText(s string) {
	t.composer.Confirm()

	t.text = s
	t.selStart = len(s)
	t.selEnd = len(s)
	t.offset = 0
}

func (t *TextField) SetNumber(v int) {
	utils.PanicAssert(t.numericOnly, "tried to set number on non-numeric field. for regular text, use SetText.")
	utils.PanicAssert(v >= 0, "negative numbers not supported yet") // TODO: what would it take to add support?
	t.SetText(strconv.Itoa(v))
}

// SetPosition stores the field's sceen-space position. Call this before Update when the position is already known
// so IME caret bounds are correct on the first frame. Draw also calls it for compatibility
func (t *TextField) SetPosition(x, y float64) {
	width := t.bounds.Dx()
	height := t.bounds.Dy()
	t.bounds = image.Rect(int(x), int(y), int(x)+width, int(y)+height)
}

func (t *TextField) Contains(x, y int) bool {
	return image.Pt(x, y).In(t.bounds)
}

func (t *TextField) Focus() {
	t.cursorTicks = 0
	t.showCursor = true
	t.focused = true
}

func (t *TextField) Blur() {
	t.composer.Confirm()
	t.focused = false

	// ensure numeric fields don't end up as an empty string
	if t.numericOnly && t.text == "" {
		t.SetNumber(0)
	}
}

func (t *TextField) IsFocused() bool {
	return t.focused
}

func (t *TextField) Update() {
	x := float64(t.bounds.Min.X)
	y := float64(t.bounds.Min.Y)
	w, h := t.Dimensions()
	t.mouseBehavior.Update(x, y, w, h, false)
	if t.mouseBehavior.LeftClick.ClickReleased {
		t.Focus()
	} else if t.mouseBehavior.LeftClickOutside.ClickReleased {
		t.Blur()
	}

	if t.mouseBehavior.IsHovering {
		mouse.SetCursorShape(mouse.TextShape)
	}

	if !t.focused {
		t.composer.Confirm()
		return
	}

	// focus updates

	t.cursorTicks++
	if t.cursorTicks > cursorBlinkTick {
		t.cursorTicks = 0
		t.showCursor = !t.showCursor
	}

	handled, err := t.composer.Update()
	if err != nil {
		// composer can return errors, but composer already recovers on these errors and just dispatches an empty composition.
		// the errors are either invalid UTF-8 errors, or some OS-specific errors (just windows I think).
		logz.Warnln("TextField", "a composer error occurred:", err)
		return
	}
	if handled {
		t.resetCursorBlink()
		t.updateOffset()
		return
	}

	if t.handleEditingKeys() {
		t.resetCursorBlink()
	}

	t.updateOffset()
}

func (t *TextField) resetCursorBlink() {
	t.cursorTicks = 0
	t.showCursor = true
}

func (t *TextField) handleEditingKeys() bool {
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyBackspace):
		t.composer.Confirm()
		if t.selStart != t.selEnd {
			t.replaceSelection("")
		} else if t.selStart > 0 {
			_, l := utf8.DecodeLastRuneInString(t.text[:t.selStart])
			t.text = t.text[:t.selStart-l] + t.text[t.selStart:]
			t.selStart -= l
			t.selEnd = t.selStart
		}
		return true
	case inpututil.IsKeyJustPressed(ebiten.KeyDelete):
		t.composer.Confirm()
		if t.selStart != t.selEnd {
			t.replaceSelection("")
		} else if t.selStart < len(t.text) {
			_, l := utf8.DecodeRuneInString(t.text[t.selStart:])
			t.text = t.text[:t.selStart] + t.text[t.selStart+l:]
			t.selEnd = t.selStart
		}
		return true
	case inpututil.IsKeyJustPressed(ebiten.KeyLeft):
		t.composer.Confirm()
		if t.selStart != t.selEnd {
			t.selStart = t.selEnd
		} else if t.selStart > 0 {
			_, l := utf8.DecodeLastRuneInString(t.text[:t.selStart])
			t.selStart -= l
			t.selEnd = t.selStart
		}
		return true
	case inpututil.IsKeyJustPressed(ebiten.KeyRight):
		t.composer.Confirm()
		if t.selStart != t.selEnd {
			t.selStart = t.selEnd
		} else if t.selStart < len(t.text) {
			_, l := utf8.DecodeRuneInString(t.text[t.selStart:])
			t.selEnd = t.selStart + l
			t.selStart = t.selEnd
		}
		return true
	case inpututil.IsKeyJustPressed(ebiten.KeyHome):
		t.composer.Confirm()
		t.selStart = 0
		t.selEnd = 0
		return true
	case inpututil.IsKeyJustPressed(ebiten.KeyEnd):
		t.composer.Confirm()
		t.selStart = len(t.text)
		t.selEnd = t.selStart
		return true
	}
	return false
}

func (t *TextField) updateOffset() {
	fieldWidth := t.bounds.Dx() - 2*textPaddingX
	if fieldWidth <= 0 {
		t.offset = 0
		return
	}

	txt := t.textForRendering()
	totalWidth := int(text.AdvanceAt(txt, len(txt), t.fontFace))
	cursorX := t.cursorX()

	if totalWidth < fieldWidth {
		t.offset = 0
		return
	}

	if cursorX-t.offset > fieldWidth {
		t.offset = cursorX - fieldWidth + 5
	} else if cursorX < t.offset {
		t.offset = cursorX - 5
	}

	// ensure bounds
	maxOffset := totalWidth - fieldWidth
	t.offset = min(t.offset, maxOffset)
	t.offset = max(t.offset, 0)
}

// textForRendering returns the text that is actually visible (e.g. if text is longer than width of textbox)
func (t *TextField) textForRendering() string {
	if t.composition == "" {
		return t.text
	}
	return t.text[:t.selStart] + t.composition + t.text[t.selStart:]
}

func (t *TextField) Draw(screen *ebiten.Image, x, y float64) {
	t.SetPosition(x, y)

	if t.textBox == nil {
		panic("no textbox created yet")
	}
	t.textBox.Clear()

	width := t.bounds.Dx()
	height := t.bounds.Dy()

	if t.bgColor != nil {
		vector.FillRect(screen, float32(x), float32(y), float32(width), float32(height), t.bgColor, false)
	}
	vector.StrokeRect(screen, float32(x), float32(y), float32(width), float32(height), 1, t.borderColor, false)

	op := text.DrawOptions{}
	op.GeoM.Translate(float64(textPaddingX-t.offset), float64(t.textY()))
	op.ColorScale.ScaleWithColor(t.textColor)
	op.LineSpacing = t.lineHeight()
	text.Draw(t.textBox, t.textForRendering(), t.fontFace, &op)

	rendering.DrawImage(screen, t.textBox, x, y, 0)

	if t.focused && t.showCursor {
		cursorX := int(x) + textPaddingX + t.cursorX() - t.offset
		cursorY := int(y) + t.cursorY()
		vector.StrokeLine(
			screen,
			float32(cursorX),
			float32(cursorY),
			float32(cursorX),
			float32(cursorY+t.cursorHeight()),
			1,
			t.textColor,
			false,
		)
	}
}

func (t *TextField) onNewSession() *textinput.SessionOptions {
	t.clampSelection()

	before, after := t.lineAroundSelection()
	t.imeTextStart = t.selStart - len(before)
	t.imeTextEnd = t.selStart + len(after)

	return &textinput.SessionOptions{
		CaretBounds:     t.caretBounds(),
		TextBeforeCaret: before,
		TextAfterCaret:  after,
	}
}

func (t *TextField) onComposition(c *textinput.Composition) {
	t.composition = c.Text()
	t.compositionSelStart, _ = c.SelectionRangeInBytes()
}

func (t *TextField) onCommit(c *textinput.Commit) {
	if before, after := c.IsSurroundingTextReplaced(); before || after {
		newBefore, newAfter := c.SurroundingText()
		t.text = t.text[:t.imeTextStart] + newBefore + c.Text() + newAfter + t.text[t.imeTextEnd:]
		t.selStart = t.imeTextStart + len(newBefore) + len(c.Text())
		t.selEnd = t.selStart
	} else {
		t.replaceSelection(c.Text())
	}
	t.sanitizeInput()
}

func (t *TextField) sanitizeInput() {
	t.clampSelection()

	oldToNew := make(map[int]int, len(t.text)+1)
	var b strings.Builder
	b.Grow(len(t.text))
	oldToNew[0] = 0

	newLen := 0
	runeCount := 0

	for i, r := range t.text {
		oldToNew[i] = newLen
		if !t.allowedRune(r) {
			continue
		}
		if t.maxCharLen > 0 && runeCount >= t.maxCharLen {
			continue
		}
		b.WriteRune(r)
		newLen += utf8.RuneLen(r)
		runeCount++
	}
	oldToNew[len(t.text)] = newLen

	t.text = b.String()
	t.selStart = newIndexForOldIndex(oldToNew, t.selStart)
	t.selEnd = newIndexForOldIndex(oldToNew, t.selEnd)
	t.clampSelection()
}

func newIndexForOldIndex(oldToNew map[int]int, old int) int {
	if n, ok := oldToNew[old]; ok {
		return n
	}

	// selection indices should always be rune boundaries. If an IME replacement
	// landed mid-rune, snap back to the nearest boundary.

	for old > 0 {
		old--
		if n, ok := oldToNew[old]; ok {
			return n
		}
	}

	return 0
}

func (t *TextField) allowedRune(r rune) bool {
	if r == '\n' || r == '\r' || r == '\t' {
		return false
	}
	if t.numericOnly {
		return r >= '0' && r <= '9'
	}
	if t.allowSpecial {
		return !unicode.IsControl(r)
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r)
}

func (t *TextField) lineAroundSelection() (before, after string) {
	// NOTE: currently, we only do a single line for text input. the below is just in case we had multiline textfields.
	// but, as of now, the strings.LastIndexByte call will always return -1 since there are no new lines.
	lineStart := strings.LastIndexByte(t.text[:t.selStart], '\n') + 1
	rel := strings.IndexByte(t.text[t.selStart:], '\n')
	lineEnd := len(t.text)

	if rel >= 0 {
		lineEnd = t.selStart + rel
	}

	return t.text[lineStart:t.selStart], t.text[t.selStart:lineEnd]
}

func (t *TextField) replaceSelection(s string) {
	t.text = t.text[:t.selStart] + s + t.text[t.selEnd:]
	t.selStart += len(s)
	t.selEnd = t.selStart
}

func (t *TextField) clampSelection() {
	if t.selStart > t.selEnd {
		t.selStart, t.selEnd = t.selEnd, t.selStart
	}

	// ensure start and end are between 0 and len(t.text)
	t.selStart = max(t.selStart, 0)
	t.selStart = min(t.selStart, len(t.text))
	t.selEnd = max(t.selEnd, 0)
	t.selEnd = min(t.selEnd, len(t.text))
}

func (t *TextField) cursorX() int {
	txt := t.textForRendering()
	idx := t.caretIndex()
	idx = max(idx, 0)
	idx = min(idx, len(txt))
	return int(text.AdvanceAt(txt, idx, t.fontFace))
}

func (t *TextField) caretIndex() int {
	if t.composition == "" {
		return t.selStart
	}
	return t.selStart + t.compositionSelStart
}

func (t *TextField) caretBounds() image.Rectangle {
	x := t.bounds.Min.X + textPaddingX + t.cursorX() - t.offset
	y := t.bounds.Min.Y + t.textY()
	return image.Rect(x, y, x+1, y+t.cursorHeight())
}

func (t *TextField) lineHeight() float64 {
	m := t.fontFace.Metrics()
	return m.HLineGap + m.HAscent // + m.HDescent
}

func (t *TextField) baselineY() int {
	return (t.bounds.Dy() + int(t.fontFace.Metrics().CapHeight)) / 2
}

func (t *TextField) textY() int {
	return t.baselineY() - int(t.fontFace.Metrics().HAscent)
}

func (t *TextField) cursorY() int {
	return (t.bounds.Dy() - t.cursorHeight()) / 2
}

func (t *TextField) cursorHeight() int {
	h := int(t.lineHeight())
	if h < 1 {
		return 1
	}
	return h
}
