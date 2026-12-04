// Package utils contains useful utility functions for use anywhere
package utils

import (
	"math"
	"math/rand"

	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/display"
	"github.com/webbben/2d-game-engine/logz"
	"golang.org/x/text/message"
)

func EuclideanDist(x1, y1, x2, y2 float64) float64 {
	// 2026-04-08 apparently I can "expand" this by just using regular multiplication (x*x instead of x^2)
	// but, for now just leaving as is (despite the annoying warning) since I don't like having to type out x2-x1 twice or putting it in a variable lol.
	return math.Sqrt(math.Pow(x2-x1, 2) + math.Pow(y2-y1, 2))
}

func ManhattanDist(x1, y1, x2, y2 int) int {
	return int(math.Abs(float64(x2-x1)) + math.Abs(float64(y2-y1)))
}

func ManhattanDistCoords(pointA, pointB model.Coords) int {
	return ManhattanDist(pointA.X, pointA.Y, pointB.X, pointB.Y)
}

// EuclideanDistCoords is a euclidean distance function for coords structs, for ease of use
func EuclideanDistCoords(pointA, pointB model.Coords) float64 {
	return EuclideanDist(float64(pointA.X), float64(pointA.Y), float64(pointB.X), float64(pointB.Y))
}

// EuclideanDistCenter calculates euclidean distance based on the center of the given rects.
// gives a more "real" distance compared to getting distance of the top left corner of, say, two entities
func EuclideanDistCenter(r1, r2 model.Rect) float64 {
	r1.X += r1.W / 2
	r1.Y += r1.H / 2
	r2.X += r2.W / 2
	r2.Y += r2.H / 2
	return EuclideanDist(r1.X, r1.Y, r2.X, r2.Y)
}

func RandInt(min, max int) int {
	return rand.Intn(max-min+1) + min
}

func RoundToDecimal(val float64, decimals int) float64 {
	factor := math.Pow(10, float64(decimals))
	return math.Round(val*factor) / factor
}

// IsHovering returns true if the mouse cursor is hovering within the given coordinates box
func IsHovering(x1, y1, x2, y2 int) bool {
	x, y := ebiten.CursorPosition()
	return x >= x1 && x <= x2 && y >= y1 && y <= y2
}

// DetectMouse returns two bools: the first is true if the mouse is hovering over the given coordinates box, the second is true if the left mouse button is clicked within the box
func DetectMouse(x1, y1, x2, y2 int) (bool, bool) {
	if !IsHovering(x1, y1, x2, y2) {
		return false, false
	}
	return true, ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft)
}

func GenerateUUID() string {
	id := uuid.New()
	return id.String()
}

// RemoveIndexUnordered Removes the element at index i of slice s, without preserving order.
// Apparently much faster, but only use this if you don't care about the ordering of the elements
func RemoveIndexUnordered[T any](s []T, i int) []T {
	if i >= len(s) {
		logz.Panicf("index (%v) out of range (len=%v)", i, len(s))
	}
	s[i] = s[len(s)-1]
	return s[:len(s)-1]
}

// RemoveIndex Removes element at index i of slice s, preserving the original order.
// Apparently somewhat slow since it involves moving all the elements.
func RemoveIndex[T any](s []T, i int) []T {
	if i >= len(s) {
		logz.Panicf("index (%v) out of range (len=%v)", i, len(s))
	}
	return append(s[:i], s[i+1:]...)
}

func ConvertIntToCommaString(n int) string {
	p := message.NewPrinter(message.MatchLanguage("en"))
	return p.Sprintf("%d", n)
}

func Int(v int) *int {
	return &v
}

func Bool(v bool) *bool {
	return &v
}

func Str(s string) *string {
	return &s
}

func CenterInScreen(dx, dy int) (x, y float64) {
	screenDx := float64(display.SCREEN_WIDTH)
	screenDy := float64(display.SCREEN_HEIGHT)
	x = screenDx/2 - float64(dx)/2
	y = screenDy/2 - float64(dy)/2
	return x, y
}

// DifferentSigns - if either is 0, then it returns false (0 is considered the "same sign" as both positive and negative here)
func DifferentSigns(a, b float64) bool {
	return a != 0 && b != 0 && ((a < 0) != (b < 0))
}

func RoundDownToTile(v int, tilesize int) int {
	return v - (v % tilesize)
}

func RoundUpToTile(v int, tilesize int) int {
	if v%tilesize == 0 {
		return v
	}
	return RoundDownToTile(v+tilesize, tilesize)
}

// PanicAssert is a quick way to add assertions into code.
// It's just meant for short sanity checks; if you need to give extra context, it's better to use something like logz.PanicCtx
func PanicAssert(assertTrue bool, failMsg string) {
	if !assertTrue {
		logz.Panicln("Assert", failMsg)
	}
}

func GetPositionNearMouse(distFromMouse int, dx, dy int) (x, y int) {
	// draw next to the mouse
	mouseX, mouseY := ebiten.CursorPosition()
	// make sure the window doesn't go off screen
	x = mouseX + distFromMouse
	y = mouseY + distFromMouse
	if x+dx > display.SCREEN_WIDTH {
		x = mouseX - distFromMouse - dx
	}
	if y+dy > display.SCREEN_HEIGHT {
		y = mouseY - distFromMouse - dy
	}

	return x, y
}

// GetFrameRects returns up to 4 non-overlapping rects covering the part of outer that inner does
// not cover - i.e. the area around inner, as a frame. Use this to express hit zones as "everywhere
// except this panel", which a single rect can't represent.
//
// Panics if inner is not strictly inside outer
func GetFrameRects(outer, inner model.Rect) []model.Rect {
	if !outer.Contains(inner) {
		logz.PanicCtx("GetFrameRects", "outer does not contain inner!", outer.String(), inner.String())
	}

	var rects []model.Rect
	if inner.Y > outer.Y {
		rects = append(rects, model.Rect{X: outer.X, Y: outer.Y, W: outer.W, H: inner.Y - outer.Y})
	}
	if bottom := inner.Y + inner.H; bottom < outer.Y+outer.H {
		rects = append(rects, model.Rect{X: outer.X, Y: bottom, W: outer.W, H: outer.Y + outer.H - bottom})
	}
	if inner.X > outer.X {
		rects = append(rects, model.Rect{X: outer.X, Y: inner.Y, W: inner.X - outer.X, H: inner.H})
	}
	if right := inner.X + inner.W; right < outer.X+outer.W {
		rects = append(rects, model.Rect{X: right, Y: inner.Y, W: outer.X + outer.W - right, H: inner.H})
	}

	return rects
}

// GetRelativeDirection returns a direction relative to the change in position given.
func GetRelativeDirection(dx, dy float64) byte {
	if dx == 0 && dy == 0 {
		// defaults to down if same position
		return 'D'
	}
	// since we can't "face" diagonally, first find out which value (dx or dy) is of greater magnitude.
	horizontal := math.Abs(dx) >= math.Abs(dy)

	if horizontal {
		if dx < 0 {
			return 'L'
		} else {
			return 'R'
		}
	} else {
		if dy < 0 {
			return 'U'
		} else {
			return 'D'
		}
	}
}

func ConvertPxToTilePos(x, y float64) model.Coords {
	return model.Coords{
		X: int(x) / config.TileSize,
		Y: int(y) / config.TileSize,
	}
}

// GetTilePosOfRectCenter gets the Tile coordinates position for a rect (wherever the rect lies in its center)
func GetTilePosOfRectCenter(r model.Rect) model.Coords {
	x := r.X + (r.W / 2)
	y := r.Y + (r.H / 2)
	return ConvertPxToTilePos(x, y)
}

// GetOverlappingTiles returns a slice of all tile positions that this rect overlaps with.
func GetOverlappingTiles(r model.Rect) []model.Coords {
	result := []model.Coords{}

	minC := ConvertPxToTilePos(r.X, r.Y)
	// subtract width and height by 1, to ensure that we don't spill over into the next tile
	maxC := ConvertPxToTilePos(r.X+r.W-1, r.Y+r.H-1)

	// add 1 to the max position, so that those end positions will actually be reached
	for x := minC.X; x < maxC.X+1; x++ {
		for y := minC.Y; y < maxC.Y+1; y++ {
			result = append(result, model.Coords{X: x, Y: y})
		}
	}

	return result
}
