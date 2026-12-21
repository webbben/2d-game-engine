package defs

import "github.com/webbben/2d-game-engine/data/id"

// FootstepSFXDef defines all the sound IDs for SFX that play while walking or running
type FootstepSFXDef struct {
	ID             id.FootstepSFXDefID
	StepDefaultIDs []id.SoundID
	StepWoodIDs    []id.SoundID
	StepStoneIDs   []id.SoundID
	StepGrassIDs   []id.SoundID
	StepForestIDs  []id.SoundID
	StepSandIDs    []id.SoundID
	StepSnowIDs    []id.SoundID
}
