package activemap

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/imgutil/rendering"
	"github.com/webbben/2d-game-engine/internal/path_finding"
	"github.com/webbben/2d-game-engine/world/npc"
)

type debugData struct {
	positionDot    *ebiten.Image
	yDot           *ebiten.Image
	rectImg        *ebiten.Image
	activateRect   *ebiten.Image
	costTile       *ebiten.Image
	collisionRects map[string]*ebiten.Image

	visionTile  *ebiten.Image
	visionRects map[string]*ebiten.Image

	pathTile1, pathTile2 *ebiten.Image

	playerSeenBy  strings.Builder
	maxVisibility float64
}

func (m *ActiveMap) drawGridLines(screen *ebiten.Image, offsetX float64, offsetY float64) {
	offsetX = offsetX * config.GameScale
	offsetY = offsetY * config.GameScale
	lineColor := color.RGBA{255, 0, 0, 255}
	maxWidth := float64(m.Map.Width*m.Map.TileWidth) * config.GameScale
	maxHeight := float64(m.Map.Height*m.Map.TileHeight) * config.GameScale

	// vertical lines
	for x := 0; x < m.Map.Width; x++ {
		drawX := (float64(x*config.TileSize) * config.GameScale) - offsetX
		drawY := -offsetY
		vector.StrokeLine(screen, float32(drawX), float32(drawY), float32(drawX), float32(maxHeight-offsetY), 1, lineColor, true)
	}
	// horizontal lines
	for y := 0; y < m.Map.Height; y++ {
		drawX := -offsetX
		drawY := (float64(y*config.TileSize) * config.GameScale) - offsetY
		vector.StrokeLine(screen, float32(drawX), float32(drawY), float32(maxWidth-offsetX), float32(drawY), 1, lineColor, true)
	}
}

func (m *ActiveMap) drawPaths(screen *ebiten.Image, offsetX, offsetY float64) {
	if m.debugData.pathTile1 == nil {
		color1 := color.RGBA{255, 0, 0, 50}
		m.debugData.pathTile1 = ebiten.NewImage(config.TileSize, config.TileSize)
		m.debugData.pathTile1.Fill(color1)
	}
	if m.debugData.pathTile2 == nil {
		m.debugData.pathTile2 = ebiten.NewImage(config.TileSize, config.TileSize)
		color2 := color.RGBA{0, 0, 255, 50}
		m.debugData.pathTile2.Fill(color2)
	}

	for _, n := range m.NPCs {
		if len(n.Entity.Movement.TargetPath) > 0 {
			for _, c := range n.Entity.Movement.TargetPath {
				op := &ebiten.DrawImageOptions{}
				drawX, drawY := rendering.GetImageDrawPos(m.debugData.pathTile1, float64(c.X)*config.TileSize, float64(c.Y)*config.TileSize, offsetX, offsetY)
				op.GeoM.Translate(drawX, drawY)
				op.GeoM.Scale(config.GameScale, config.GameScale)
				screen.DrawImage(m.debugData.pathTile1, op)
			}
		}
		if len(n.Entity.Movement.SuggestedTargetPath) > 0 {
			for _, c := range n.Entity.Movement.SuggestedTargetPath {
				op := &ebiten.DrawImageOptions{}
				drawX, drawY := rendering.GetImageDrawPos(m.debugData.pathTile2, float64(c.X)*config.TileSize, float64(c.Y)*config.TileSize, offsetX, offsetY)
				op.GeoM.Translate(drawX, drawY)
				op.GeoM.Scale(config.GameScale, config.GameScale)
				screen.DrawImage(m.debugData.pathTile2, op)
			}
		}
	}
}

func (m *ActiveMap) drawCollisions(screen *ebiten.Image, offsetX, offsetY float64) {
	if m.debugData.costTile == nil {
		m.debugData.costTile = ebiten.NewImage(config.TileSize, config.TileSize)
		color1 := color.RGBA{150, 0, 0, 50}
		m.debugData.costTile.Fill(color1)
	}
	if m.debugData.collisionRects == nil {
		m.debugData.collisionRects = make(map[string]*ebiten.Image)
	}

	color2 := color.RGBA{0, 0, 150, 50}

	for y, row := range m.CostMap() {
		for x, cost := range row {
			if cost >= path_finding.BlockThreshold {
				op := &ebiten.DrawImageOptions{}
				drawX, drawY := rendering.GetImageDrawPos(m.debugData.costTile, float64(x)*config.TileSize, float64(y)*config.TileSize, offsetX, offsetY)
				op.GeoM.Translate(drawX, drawY)
				op.GeoM.Scale(config.GameScale, config.GameScale)
				screen.DrawImage(m.debugData.costTile, op)
			}

			r := m.Map.CollisionRects[y][x]
			if r.IsCollision {
				key := fmt.Sprintf("w:%v/h:%v", r.Rect.W, r.Rect.H)
				rectImg, exists := m.debugData.collisionRects[key]
				if !exists {
					rectImg = ebiten.NewImage(int(r.Rect.W), int(r.Rect.H))
					rectImg.Fill(color2)
					m.debugData.collisionRects[key] = rectImg
				}

				op := &ebiten.DrawImageOptions{}
				drawX, drawY := (float64(x*config.TileSize)+r.Rect.X)-offsetX, (float64(y*config.TileSize)+r.Rect.Y)-offsetY
				op.GeoM.Translate(drawX, drawY)
				op.GeoM.Scale(config.GameScale, config.GameScale)
				screen.DrawImage(rectImg, op)
			}
		}
	}

	// objects are included in the cost map, but good to have a separate view of the actual rect here too, since cost map just shows which tiles are blocked
	// for pathfinding algorithms
	for _, obj := range m.Objects {
		if !obj.IsCollidable(false) {
			continue
		}
		objRect := obj.GetRect()
		key := fmt.Sprintf("obj:%s", objRect)
		rectImg, exists := m.debugData.collisionRects[key]
		if !exists {
			rectImg = ebiten.NewImage(int(objRect.W), int(objRect.H))
			rectImg.Fill(color2)
			m.debugData.collisionRects[key] = rectImg
		}
		op := &ebiten.DrawImageOptions{}
		drawX, drawY := objRect.X-offsetX, objRect.Y-offsetY
		op.GeoM.Translate(drawX, drawY)
		op.GeoM.Scale(config.GameScale, config.GameScale)
		screen.DrawImage(rectImg, op)
	}
}

func (m *ActiveMap) drawVisibility(screen *ebiten.Image, offsetX, offsetY float64) {
	if m.debugData.visionTile == nil {
		m.debugData.visionTile = ebiten.NewImage(config.TileSize, config.TileSize)
		m.debugData.visionTile.Fill(color.RGBA{100, 100, 0, 50})
	}
	if m.debugData.visionRects == nil {
		m.debugData.visionRects = make(map[string]*ebiten.Image)
	}

	if m.Map.VisionBlockers != nil {
		for y, row := range m.Map.VisionBlockers {
			for x, blocked := range row {
				if !blocked {
					continue
				}
				op := &ebiten.DrawImageOptions{}
				drawX, drawY := rendering.GetImageDrawPos(m.debugData.visionTile, float64(x)*config.TileSize, float64(y)*config.TileSize, offsetX, offsetY)
				op.GeoM.Translate(drawX, drawY)
				op.GeoM.Scale(config.GameScale, config.GameScale)
				screen.DrawImage(m.debugData.visionTile, op)
			}
		}
	}

	// draw the actual footprints of objects that block vision (they may not be tile-aligned)
	for _, obj := range m.Objects {
		if !obj.BlocksVisibility() {
			continue
		}
		objRect := obj.GetRect()
		key := fmt.Sprintf("obj:%s", objRect)
		rectImg, exists := m.debugData.visionRects[key]
		if !exists {
			rectImg = ebiten.NewImage(int(objRect.W), int(objRect.H))
			rectImg.Fill(color.RGBA{200, 200, 0, 50})
			m.debugData.visionRects[key] = rectImg
		}
		op := &ebiten.DrawImageOptions{}
		drawX, drawY := objRect.X-offsetX, objRect.Y-offsetY
		op.GeoM.Translate(drawX, drawY)
		op.GeoM.Scale(config.GameScale, config.GameScale)
		screen.DrawImage(rectImg, op)
	}

	// draw the vision cones of NPCs (edges of the ~90 deg cone centered on facing direction)
	coneLen := float64(npc.SightDist * config.TileSize)
	camRect := m.Camera.GetVisibleScreenRect()
	halfAngle := npc.VisionConeHalfAngle
	edgeColor := color.RGBA{200, 200, 50, 40}
	centerColor := color.RGBA{200, 200, 50, 20}

	for _, n := range m.NPCs {
		rect := n.Entity.CollisionRect()
		cx := n.X() + rect.W/2
		cy := n.Y() + rect.H/2

		// cull NPCs far off-screen
		if cx < camRect.X-coneLen || cx > camRect.X+camRect.W+coneLen || cy < camRect.Y-coneLen || cy > camRect.Y+camRect.H+coneLen {
			continue
		}

		facingAngle, ok := facingAngleForDirection(n.Entity.Direction())
		if !ok {
			continue
		}

		originX := (cx - offsetX) * config.GameScale
		originY := (cy - offsetY) * config.GameScale
		for _, a := range []float64{facingAngle - halfAngle, facingAngle + halfAngle} {
			ex := (cx + math.Cos(a)*coneLen - offsetX) * config.GameScale
			ey := (cy + math.Sin(a)*coneLen - offsetY) * config.GameScale
			vector.StrokeLine(screen, float32(originX), float32(originY), float32(ex), float32(ey), 1, edgeColor, true)
		}

		// faint center ray so the facing direction is visible
		ex := (cx + math.Cos(facingAngle)*coneLen - offsetX) * config.GameScale
		ey := (cy + math.Sin(facingAngle)*coneLen - offsetY) * config.GameScale
		vector.StrokeLine(screen, float32(originX), float32(originY), float32(ex), float32(ey), 1, centerColor, true)
	}
}

// facingAngleForDirection maps an entity's facing direction byte to its viewing angle in radians.
// Screen coordinates: +x is right, +y is down.
func facingAngleForDirection(dir byte) (float64, bool) {
	switch dir {
	case 'R':
		return 0, true
	case 'D':
		return math.Pi / 2, true
	case 'L':
		return math.Pi, true
	case 'U':
		return -math.Pi / 2, true
	}
	return 0, false
}

func (m *ActiveMap) drawEntityPositions(screen *ebiten.Image, offsetX, offsetY float64) {
	if m.debugData.positionDot == nil {
		yellow := color.RGBA{0, 255, 255, 50}
		m.debugData.positionDot = ebiten.NewImage(1, 1)
		m.debugData.positionDot.Fill(yellow)
	}
	if m.debugData.yDot == nil {
		red := color.RGBA{255, 0, 0, 50}
		m.debugData.yDot = ebiten.NewImage(1, 1)
		m.debugData.yDot.Fill(red)
	}
	if m.debugData.rectImg == nil {
		rect := m.PlayerRef.Entity.CollisionRect()
		m.debugData.rectImg = ebiten.NewImage(int(rect.W), int(rect.H))
		m.debugData.rectImg.Fill(color.RGBA{0, 0, 255, 50})
	}
	if m.debugData.activateRect == nil {
		rect := m.PlayerRef.Entity.GetFrontRect()
		m.debugData.activateRect = ebiten.NewImage(int(rect.W), int(rect.H))
		m.debugData.activateRect.Fill(color.RGBA{255, 0, 255, 50})
	}

	// tile2 := ebiten.NewImage(config.TileSize, config.TileSize)
	// color2 := color.RGBA{0, 0, 255, 50}
	// tile2.Fill(color2)

	op := &ebiten.DrawImageOptions{}
	drawX, drawY := m.PlayerRef.Entity.X-offsetX, m.PlayerRef.Entity.Y-offsetY
	op.GeoM.Translate(drawX, drawY)
	op.GeoM.Scale(config.GameScale, config.GameScale)
	screen.DrawImage(m.debugData.positionDot, op)

	op = &ebiten.DrawImageOptions{}
	rect := m.PlayerRef.Entity.CollisionRect()
	drawX, drawY = rect.X-offsetX, rect.Y-offsetY
	op.GeoM.Translate(drawX, drawY)
	op.GeoM.Scale(config.GameScale, config.GameScale)
	screen.DrawImage(m.debugData.rectImg, op)
	op = &ebiten.DrawImageOptions{}
	drawY = m.PlayerRef.Y() - offsetY
	op.GeoM.Translate(drawX, drawY)
	op.GeoM.Scale(config.GameScale, config.GameScale)
	screen.DrawImage(m.debugData.yDot, op)

	op = &ebiten.DrawImageOptions{}
	rect = m.PlayerRef.Entity.GetFrontRect()
	drawX, drawY = rect.X-offsetX, rect.Y-offsetY
	op.GeoM.Translate(drawX, drawY)
	op.GeoM.Scale(config.GameScale, config.GameScale)
	screen.DrawImage(m.debugData.activateRect, op)

	for _, n := range m.NPCs {
		op := &ebiten.DrawImageOptions{}
		// drawX, drawY := rendering.GetImageDrawPos(g.debugData.positionDot, n.Entity.X, n.Entity.Y, offsetX, offsetY)
		drawX, drawY := n.Entity.X-offsetX, n.Entity.Y-offsetY
		op.GeoM.Translate(drawX, drawY)
		op.GeoM.Scale(config.GameScale, config.GameScale)
		screen.DrawImage(m.debugData.positionDot, op)
		op = &ebiten.DrawImageOptions{}
		drawX, drawY = n.Entity.X-offsetX, n.Y()-offsetY
		op.GeoM.Translate(drawX, drawY)
		op.GeoM.Scale(config.GameScale, config.GameScale)
		screen.DrawImage(m.debugData.yDot, op)
	}

	for _, obj := range m.Objects {
		op = &ebiten.DrawImageOptions{}
		drawX, drawY = obj.X()-offsetX, obj.Y()-offsetY
		op.GeoM.Translate(drawX, drawY)
		op.GeoM.Scale(config.GameScale, config.GameScale)
		screen.DrawImage(m.debugData.yDot, op)
	}
}

func (m *ActiveMap) EntityDebugInfo(sb *strings.Builder) {
	fmt.Fprintf(sb,
		"PLAYER: [%v, %v] (%.2f, %.2f)\n",
		m.PlayerRef.Entity.TilePos().X,
		m.PlayerRef.Entity.TilePos().Y,
		m.PlayerRef.Entity.X,
		m.PlayerRef.Entity.Y)
	for _, n := range m.NPCs {
		currentTask := "no task"
		if n.Entity.IsDead() {
			currentTask = "DEAD"
		}
		if n.CurrentTask != nil {
			currentTask = string(n.CurrentTask.GetID())
		}
		fmt.Fprintf(sb,
			"%s: [%v, %v] (%.2f, %.2f) HP=%v %s\n",
			n.ID(),
			n.Entity.TilePos().X,
			n.Entity.TilePos().Y,
			n.Entity.X,
			n.Entity.Y,
			n.CharacterStateRef.GetHealth(),
			currentTask,
		)
	}
}

func (m *ActiveMap) GetDaylightData(s *strings.Builder) {
	lightColor := m.daylightFader.GetCurrentColor()
	fmt.Fprintf(s, "daylight (RGB scales): [%v %v %v]\n", lightColor[0], lightColor[1], lightColor[2])
	fmt.Fprintf(s, "darkness factor: %v\n", m.daylightFader.GetDarknessFactor())
}

func (m *ActiveMap) ActiveMapDebugData(s *strings.Builder) {
	s.WriteString("ACTIVE MAP\n")
	fmt.Fprintf(s, "blockPlayerChanges: %v | blockMapUpdates: %v\n", m.blockPlayerChanges, m.blockMapUpdates)
	fmt.Fprintf(s, "scenario: %v\n", m.InScenario)
}

func (m *ActiveMap) SneakDebugData(s *strings.Builder) {
	if m.PlayerRef == nil {
		return
	}

	s.WriteString("STEALTH\n")
	playerInfo := m.PlayerRef.Entity.GetEntityInfo()
	staticLighting := m.lightIntensityGrid[playerInfo.TilePos.Y][playerInfo.TilePos.X]
	daylight := m.daylightFader.GetLightIntensity()
	fmt.Fprintf(s, "IsSneaking: %v | hidden: %v\n", playerInfo.Sneaking, m.PlayerIsHidden())
	fmt.Fprintf(s, "staticLighting: %.2f | daylight: %.2f | combined: %.2f\n", staticLighting, daylight, staticLighting+daylight)
	if config.TrackVisibilityInfo {
		fmt.Fprintf(s, "%s\n", m.debugData.playerSeenBy.String())
	}
}
