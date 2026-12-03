// Package lights has logic for drawing lights in the map
package lights

import (
	_ "embed"
	"fmt"
	"math"
	"math/rand"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/display"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/tiled/properties"
)

//go:embed shaders/light.kage
var lightShaderSrc []byte

//go:embed shaders/window_light.kage
var windowLightShaderSrc []byte

var (
	lightShader     *ebiten.Shader
	lightShaderInit bool // if this shader has been loaded

	windowLightShaderInit bool
	windowLightShader     *ebiten.Shader
)

// MaxLights determines the number of lights than can be rendered at once in a map.
// Note: remember to update the corresponding shader code.
// 2026-12-03: increased from 16 to 32
const MaxLights = 32

// MaxWindowLights determines the number of window lights that can be rendered at once in a map.
const MaxWindowLights = 16

func LoadShaders() error {
	fmt.Println("Loading shaders...")
	var err error
	lightShader, err = ebiten.NewShader(lightShaderSrc)
	if err != nil {
		return err
	}
	lightShaderInit = true
	windowLightShader, err = ebiten.NewShader(windowLightShaderSrc)
	if err != nil {
		return err
	}
	windowLightShaderInit = true
	fmt.Println("All shaders successfully loaded.")
	return nil
}

type LightFader struct {
	TargetColor           defs.LightColor
	currentColor          defs.LightColor
	TargetDarknessFactor  float32
	currentDarknessFactor float32
	changeFactor          float32
	changeInterval        time.Duration
	lastChange            time.Time

	overallFactor float32 // this factor influences all light colors; used for eliminating light or increasing its strength
}

func (l LightFader) GetCurrentColor() defs.LightColor {
	return l.currentColor.Scale(l.overallFactor)
}

func (l LightFader) GetDarknessFactor() float32 {
	return l.currentDarknessFactor * l.overallFactor
}

// GetLightIntensity represents the intensity/brightness of the actual daylight.
func (l LightFader) GetLightIntensity() float32 {
	return (l.currentColor[0] + l.currentColor[1] + l.currentColor[2]) / 3 * l.overallFactor
}

func (l *LightFader) SetOverallFactor(val float32) {
	l.overallFactor = val
}

func NewLightFader(initialColor defs.LightColor, initialDarknessFactor float32, changeFactor float32, changeInterval time.Duration) LightFader {
	if changeFactor <= 0 {
		changeFactor = 0.1
	}
	if changeInterval == 0 {
		changeInterval = time.Second
	}

	lf := LightFader{
		currentColor:          initialColor,
		TargetColor:           initialColor,
		changeFactor:          changeFactor,
		lastChange:            time.Now(),
		changeInterval:        changeInterval,
		currentDarknessFactor: initialDarknessFactor,
		TargetDarknessFactor:  initialDarknessFactor,
		overallFactor:         1,
	}

	return lf
}

func (lf *LightFader) SetCurrentColor(light defs.LightColor) {
	lf.currentColor = light
	lf.lastChange = time.Now()
}

func (lf *LightFader) SetCurrentDarknessFactor(factor float32) {
	lf.currentDarknessFactor = factor
	lf.lastChange = time.Now()
}

func (l *LightFader) Update() {
	if l.currentColor.Equals(l.TargetColor) {
		return
	}
	if time.Since(l.lastChange) < l.changeInterval {
		return
	}
	l.lastChange = time.Now()

	l.currentColor[0] += (l.TargetColor[0] - l.currentColor[0]) * l.changeFactor
	l.currentColor[1] += (l.TargetColor[1] - l.currentColor[1]) * l.changeFactor
	l.currentColor[2] += (l.TargetColor[2] - l.currentColor[2]) * l.changeFactor

	l.currentDarknessFactor += (l.TargetDarknessFactor - l.currentDarknessFactor) * l.changeFactor
}

type Light struct {
	X, Y                 float32
	MaxRadius, MinRadius float32

	// the "inner radius" is a percentage of the light's radius that is at full brightness. Outside of this radius, brightness starts fading out.
	// this should be a decimal value in the range (0, 1), but typically somewhere around 0.5
	innerRadiusFactor float32

	// the "core radius" is a percentage of the light's radius that is at extra high brightness, and represents the area close to the flame.
	// should not be too big, and must be less than the inner radius (if defined).
	coreRadiusFactor float32

	FlickerTickInterval int
	LightColor          defs.LightColor

	// a value between 0 and 1 which is the percent brightness. lower this value for a dimmer light.
	// defaults to 0.8
	MaxBrightness float32

	flickerProgress int
	glowing         bool
	currentRadius   float32

	DebugInfo string
}

type WindowLight struct {
	X float32
	Y float32

	// Direction the sunlight travels into the room
	DirectionX float32
	DirectionY float32

	Width        float32
	Length       float32
	MaxIntensity float32

	Color defs.LightColor
}

func (l Light) String() string {
	return fmt.Sprintf("pos=(%.2f, %.2f) radius=(%v, %v) info=(%s)", l.X, l.Y, l.MinRadius, l.MaxRadius, l.DebugInfo)
}

func NewLight(x, y int, lightDef defs.LightDef) Light {
	if lightDef.InnerRadiusFactor < 0 || lightDef.InnerRadiusFactor >= 1 {
		logz.Panicf("inner radius factor must be positive and < 1. got: %v", lightDef.InnerRadiusFactor)
	}

	if lightDef.FlickerInterval < 50 {
		lightDef.FlickerInterval = 50
	}

	if lightDef.MaxBrightness < 0 {
		panic("tried creating light with negative max brightness")
	}
	if lightDef.MaxBrightness == 0 {
		lightDef.MaxBrightness = 0.8
	}

	if lightDef.CoreRadiusFactor < 0 || lightDef.CoreRadiusFactor >= 1 {
		logz.Panicf("core radius factor must be positive and < 1. got: %v", lightDef.CoreRadiusFactor)
	}
	if lightDef.InnerRadiusFactor > 0 && lightDef.CoreRadiusFactor >= lightDef.InnerRadiusFactor {
		panic("if an inner radius is defined, the core radius must be smaller than it")
	}

	// randomize initial flicker progress so that all lights aren't too synchronized
	flickerProgress := rand.Intn(lightDef.FlickerInterval)

	return Light{
		X:                   float32(x + lightDef.OffsetX),
		Y:                   float32(y + lightDef.OffsetY),
		MinRadius:           float32(lightDef.Radius),
		MaxRadius:           float32(lightDef.Radius) + (float32(lightDef.Radius) * float32(lightDef.GlowFactor)),
		LightColor:          lightDef.Color,
		FlickerTickInterval: lightDef.FlickerInterval,
		flickerProgress:     flickerProgress,
		innerRadiusFactor:   float32(lightDef.InnerRadiusFactor),
		coreRadiusFactor:    float32(lightDef.CoreRadiusFactor),
		MaxBrightness:       float32(lightDef.MaxBrightness),
	}
}

// CalculateIllumination takes logical x/y positions (not tile coordinates or draw positions) and returns how much this light contributes to illuminating this area.
func (l Light) CalculateIllumination(x, y float64) float32 {
	dx := float64(l.X) - x
	dy := float64(l.Y) - y
	dist := float32(math.Sqrt(dx*dx + dy*dy))

	if dist > l.MaxRadius {
		return 0
	}
	return (1 - dist/l.MaxRadius) * l.MaxBrightness
}

// CalculateIllumination takes logical x/y positions (pixel coordinates) and returns how much this directional window light contributes.
func (w WindowLight) CalculateIllumination(x, y float64) float32 {
	// Direction vector
	dx := float64(w.DirectionX)
	dy := float64(w.DirectionY)
	dirLen := math.Sqrt(dx*dx + dy*dy)
	if dirLen == 0 {
		return 0
	}
	nx := dx / dirLen
	ny := dy / dirLen

	// Vector from window position to point
	vx := x - float64(w.X)
	vy := y - float64(w.Y)

	// Distance along beam axis
	distAlong := vx*nx + vy*ny
	if distAlong < 0 || distAlong > float64(w.Length) {
		return 0
	}

	// Perpendicular offset from beam centerline
	perp := vx*(-ny) + vy*nx
	if math.Abs(perp) > float64(w.Width)/2 {
		return 0
	}

	// Intensity falloff with distance along beam
	return float32(w.MaxIntensity) * float32(1-distAlong/float64(w.Length))
}

func NewLightFromTiledProps(x, y int, lightProp properties.LightProps) Light {
	var lightColor defs.LightColor

	// otherwise, there must be a light defined in the props
	lightColor[0] = float32(lightProp.R)
	lightColor[1] = float32(lightProp.G)
	lightColor[2] = float32(lightProp.B)

	lightDef := defs.LightDef{
		Radius:            lightProp.Radius,
		GlowFactor:        lightProp.GlowFactor,
		InnerRadiusFactor: lightProp.InnerRadiusFactor,
		CoreRadiusFactor:  lightProp.CoreRadiusFactor,
		FlickerInterval:   lightProp.FlickerInterval,
		MaxBrightness:     lightProp.MaxBrightness,
		Color:             lightColor,
		OffsetY:           lightProp.OffsetY, // TODO: should we add an OffsetX? not sure if we really need it for tiled map objects
	}

	return NewLight(x, y, lightDef)
}

func NewWindowFromTiledProps(x, y int, windowProps properties.WindowProps) WindowLight {
	if windowProps.Length <= 0 {
		logz.Panicln("NewWindow", "length was <= 0")
	}
	if windowProps.Width <= 0 {
		logz.Panicln("NewWindow", "width was <= 0")
	}
	if windowProps.MaxIntensity <= 0 {
		logz.Panicln("NewWindow", "max intensity was <= 0")
	}
	if windowProps.DirX == 0 && windowProps.DirY == 0 {
		windowProps.DirY = 1
	}

	return WindowLight{
		X:            float32(x),
		Y:            float32(y),
		DirectionX:   float32(windowProps.DirX),
		DirectionY:   float32(windowProps.DirY),
		Width:        float32(windowProps.Width),
		Length:       float32(windowProps.Length),
		MaxIntensity: float32(windowProps.MaxIntensity),
		Color: [3]float32{
			1.0,
			0.85,
			0.65,
		},
	}
}

func (l *Light) calculateNextRadius() {
	if l.glowing {
		l.flickerProgress++
		if l.flickerProgress >= l.FlickerTickInterval {
			l.glowing = false
		}
	} else {
		l.flickerProgress--
		if l.flickerProgress <= 0 {
			l.glowing = true
		}
	}

	flickerPercent := float64(l.flickerProgress) / float64(l.FlickerTickInterval)

	maxRadius := l.MaxRadius * float32(config.GameScale)
	minRadius := l.MinRadius * float32(config.GameScale)
	l.currentRadius = ((maxRadius - minRadius) * float32(flickerPercent)) + minRadius
}

func DrawMapLighting(
	dst, scene *ebiten.Image,
	lights []*Light,
	daylight defs.LightColor,
	nightFx float32,
	offsetX, offsetY float64,
) {
	if !lightShaderInit {
		logz.Panic("shaders weren't initialized!")
	}
	if len(lights) > MaxLights {
		logz.Panicln("DrawMapLighting", "number of lights exceeded max light count! max lights:", MaxLights, "num lights:", len(lights))
	}

	lightPositions := make([]float32, MaxLights*2)        // X, Y
	lightRadii := make([]float32, MaxLights)              // radius
	lightInnerRadiusFactors := make([]float32, MaxLights) // inner radius factors
	lightCoreRadiusFactors := make([]float32, MaxLights)  // core radius factors
	lightMaxBrightness := make([]float32, MaxLights)      // max brightness at center of light
	lightColors := make([]float32, MaxLights*3)           // R, G, B

	i := 0
	for range lights {
		lights[i].calculateNextRadius()
		l := lights[i]

		// light position
		lightPositions[i*2] = (l.X - float32(offsetX)) * float32(config.GameScale)
		lightPositions[i*2+1] = (l.Y - float32(offsetY)) * float32(config.GameScale)

		// light radius
		lightRadii[i] = l.currentRadius
		lightInnerRadiusFactors[i] = l.innerRadiusFactor
		lightCoreRadiusFactors[i] = l.coreRadiusFactor

		// brightness
		lightMaxBrightness[i] = l.MaxBrightness

		// light color
		lightColors[i*3] = l.LightColor[0]
		lightColors[i*3+1] = l.LightColor[1]
		lightColors[i*3+2] = l.LightColor[2]

		i++
	}

	maxBrightness := 0.5 + (0.5 * (1 - min(1, nightFx)))

	if maxBrightness == 0 {
		panic("max brightness is somehow zero!")
	}

	op := &ebiten.DrawRectShaderOptions{}
	op.Images[0] = scene
	op.Uniforms = map[string]any{
		"LightPositions":          lightPositions,
		"LightRadii":              lightRadii,
		"LightInnerRadiusFactors": lightInnerRadiusFactors,
		"LightCoreRadiusFactors":  lightCoreRadiusFactors,
		"LightMaxBrightness":      lightMaxBrightness,
		"LightColors":             lightColors,
		"NightTint":               daylight,
		"ExtraDarken":             nightFx,
		"MaxBrightness":           maxBrightness,
	}
	dst.DrawRectShader(display.SCREEN_WIDTH, display.SCREEN_HEIGHT, lightShader, op)
}

func DrawWindowLighting(
	dst, scene *ebiten.Image,
	windows []*WindowLight,
	offsetX, offsetY float64,
) {
	if !windowLightShaderInit {
		logz.Panic("shaders weren't initialized!")
	}

	if len(windows) > MaxWindowLights {
		logz.Panicln("DrawWindowLighting", "too many window lights! max windows:", MaxWindowLights, "num windows:", len(windows))
	}

	windowPositions := make([]float32, MaxWindowLights*2)
	windowDirections := make([]float32, MaxWindowLights*2)
	windowWidths := make([]float32, MaxWindowLights)
	lightLengths := make([]float32, MaxWindowLights)
	lightIntensities := make([]float32, MaxWindowLights)
	lightColors := make([]float32, MaxWindowLights*3)

	for i, window := range windows {
		windowPositions[i*2] = (window.X - float32(offsetX)) * float32(config.GameScale)
		windowPositions[i*2+1] = (window.Y - float32(offsetY)) * float32(config.GameScale)

		windowDirections[i*2] = window.DirectionX
		windowDirections[i*2+1] = window.DirectionY

		windowWidths[i] = window.Width * float32(config.GameScale)
		lightLengths[i] = window.Length * float32(config.GameScale)

		lightIntensities[i] = window.MaxIntensity

		lightColors[i*3] = window.Color[0]
		lightColors[i*3+1] = window.Color[1]
		lightColors[i*3+2] = window.Color[2]
	}

	op := &ebiten.DrawRectShaderOptions{}
	op.Images[0] = scene
	op.Blend = ebiten.BlendLighter

	op.Uniforms = map[string]any{
		"WindowPositions":  windowPositions,
		"WindowDirections": windowDirections,
		"WindowWidths":     windowWidths,
		"LightLengths":     lightLengths,
		"LightIntensities": lightIntensities,
		"LightColors":      lightColors,
	}

	dst.DrawRectShader(display.SCREEN_WIDTH, display.SCREEN_HEIGHT, windowLightShader, op)
}

func CalculateDaylight(hour int) (daylightColor defs.LightColor, nightFx float32) {
	if hour < 0 || hour > 23 {
		panic("invalid hour!")
	}

	switch hour {
	// midnight: 0 - 4
	// dark blue to black
	case 0:
		return defs.LightColor{0.15, 0.2, 0.8}, 1.2
	case 1:
		return defs.LightColor{0.15, 0.2, 0.8}, 1.2
	case 2:
		return defs.LightColor{0.15, 0.15, 0.6}, 1
	case 3:
		return defs.LightColor{0.15, 0.15, 0.4}, 0.9
	case 4:
		return defs.LightColor{0.25, 0.15, 0.4}, 0.8
	// dawn: 5 - 7
	// black to red
	case 5:
		return defs.LightColor{0.35, 0.2, 0.45}, 0.7
	case 6:
		return defs.LightColor{0.55, 0.35, 0.5}, 0.5
	case 7:
		return defs.LightColor{0.7, 0.55, 0.55}, 0.3
	// morning: 8 - 11
	// red to light blue
	case 8:
		return defs.LightColor{0.8, 0.7, 0.7}, 0.1
	case 9:
		return defs.LightColor{0.8, 0.8, 0.9}, 0
	case 10:
		return defs.LightColor{0.8, 0.85, 1}, 0
	case 11:
		return defs.LightColor{0.85, 0.85, 1}, 0
	// midday: 12 - 15
	// light blue to yellow
	case 12:
		return defs.LightColor{0.9, 0.9, 1}, 0
	case 13:
		return defs.LightColor{1.0, 0.9, 0.9}, 0
	case 14:
		return defs.LightColor{1.0, 0.9, 0.8}, 0
	case 15:
		return defs.LightColor{1.0, 0.9, 0.7}, 0
	// evening: 16 - 19
	// yellow to red
	case 16:
		return defs.LightColor{1.0, 0.8, 0.6}, 0
	case 17:
		return defs.LightColor{0.9, 0.75, 0.5}, 0.1
	case 18:
		return defs.LightColor{0.8, 0.5, 0.5}, 0.2
	case 19:
		return defs.LightColor{0.7, 0.4, 0.5}, 0.4
	// night: 20 - 23
	// red to dark blue
	case 20:
		return defs.LightColor{0.4, 0.4, 0.6}, 0.6
	case 21:
		return defs.LightColor{0.3, 0.3, 0.7}, 0.7
	case 22:
		return defs.LightColor{0.2, 0.2, 0.8}, 0.8
	case 23:
		return defs.LightColor{0.15, 0.2, 0.9}, 0.9
	default:
		panic("unknown hour")
	}
}
