// Package player is the layer that contains all the logic for the player
package player

import (
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/entity"
	"github.com/webbben/2d-game-engine/entity/body"
	characterstate "github.com/webbben/2d-game-engine/entity/characterState"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/object"
	"github.com/webbben/2d-game-engine/utils"
	"github.com/webbben/2d-game-engine/world/npc"
)

// MovementMechanics keep track of variables or state related to managing movement mechanics
type MovementMechanics struct {
	ticksSinceLastMouseDirect int
}

func (p Player) Draw(screen *ebiten.Image, offsetX, offsetY float64) {
	if p.Entity == nil {
		panic("tried to draw player that doesn't have entity")
	}
	p.Entity.Draw(screen, p.World.GetOverlayManager(), offsetX, offsetY)
}

func (p *Player) Update(blockPlayerChanges bool) {
	// ensure all input processing is gated by ebiten.IsFocused, so that key presses don't do things while the user is
	// away from the game window
	if ebiten.IsFocused() {
		if !blockPlayerChanges && p.handleMovement() {
			p.LastUserInput = time.Now()
		}

		if !blockPlayerChanges && p.handleActions() {
			p.LastUserInput = time.Now()
		}
	}

	p.Entity.Update()
	p.updateSneakXP()

	characterstate.ProcessEntityEffects(p.CharacterStateRef, p.dataman, p.eventBus, p.World.GetCurrentGameTime())
}

func (p *Player) updateSneakXP() {
	if p.dataman.StealthSystemCalc == nil {
		logz.Panic("stealth system calc is nil")
	}

	p.sneakXPTicks++
	if p.sneakXPTicks < sneakXPCheckInterval {
		return
	}
	p.sneakXPTicks = 0

	if !p.Entity.IsSneaking || !p.Entity.Movement.IsMoving {
		return
	}

	nearby := p.World.GetNearbyNPCs(p.X(), p.Y(), npc.SightDist*config.TileSize)
	if len(nearby) == 0 {
		return
	}
	nearestDist := math.MaxFloat64
	hidden := true
	for _, n := range nearby {
		dist := utils.EuclideanDist(p.X(), p.Y(), n.X(), n.Y())
		if dist < nearestDist {
			nearestDist = dist
		}
		if seen, _ := n.CanSeeEntity(id.PlayerStateID); seen {
			hidden = false
		}
	}

	skillID, xp := p.dataman.StealthSystemCalc.SneakXPGain(defs.SneakXPGainContext{
		CharacterStateID: id.PlayerStateID,
		Hidden:           hidden,
		NearestNPCDist:   nearestDist / config.TileSize, // reduce back to tiles instead of pixels
	})
	if xp < 0 {
		logz.PanicCtx("updateSneakXP", "xp as negative", xp)
	}
	if xp > 0 {
		characterstate.AddSkillXP(id.PlayerStateID, skillID, xp, p.dataman, p.eventBus)
	}
}

func (p *Player) handleMovement() bool {
	if p.Entity.Body.IsAttacking() {
		return false
	}
	if p.Entity.IsSleeping || p.Entity.IsSitting {
		return false
	}

	curPos := model.Vec2{X: p.Entity.X, Y: p.Entity.Y}
	targetPos := model.Vec2{X: p.Entity.TargetX, Y: p.Entity.TargetY}

	// if we are still far from the target position, there's no reason to allow more player movement input
	if curPos.Dist(targetPos) > p.Entity.Movement.Speed {
		return false
	}

	v := model.Vec2{}

	if ebiten.IsKeyPressed(ebiten.KeyA) {
		v.X -= 1
	} else if ebiten.IsKeyPressed(ebiten.KeyD) {
		v.X += 1
	}
	if ebiten.IsKeyPressed(ebiten.KeyW) {
		v.Y -= 1
	} else if ebiten.IsKeyPressed(ebiten.KeyS) {
		v.Y += 1
	}

	running := !p.Entity.IsSneaking && ebiten.IsKeyPressed(ebiten.KeyShift)
	faceMouse := ebiten.IsMouseButtonPressed(ebiten.MouseButtonRight)
	if faceMouse {
		// can't run while sidleing/facing mouse position
		running = false
	}
	if p.ticksSinceLastMouseDirect < 100 {
		p.ticksSinceLastMouseDirect++ // don't need to increment forever, just used to check for a small number of ticks
	}

	isDiagonal := v.X != 0 && v.Y != 0

	animationTickInterval := p.Entity.Movement.WalkAnimationTickInterval
	animation := body.AnimWalk
	speed := p.CharacterStateRef.WalkSpeed()
	if p.Entity.IsSneaking {
		speed *= 0.5
	}
	if running {
		animationTickInterval = p.Entity.Movement.RunAnimationTickInterval
		animation = body.AnimRun
		speed = p.CharacterStateRef.RunSpeed()
	}

	travelDistance := speed * 2

	scaled := v.Normalize().Scale(travelDistance)

	if isDiagonal {
		scaled.X = math.Round(scaled.X * 2)
		scaled.Y = math.Round(scaled.Y * 2)
	}

	// we need to detect if the player is actually trying to move, for tracking if a movement action is occurring
	tryingToMove := false

	// if there is movement input and we are not blocking with a shield, move
	if v.X != 0 || v.Y != 0 {
		if p.Entity.IsStunned() {
			return false
		}
		animRes := p.Entity.SetAnimation(entity.AnimationOptions{
			AnimationName:         animation,
			AnimationTickInterval: animationTickInterval,
		})
		if !animRes.Success && !animRes.AlreadySet {
			logz.Println(p.Entity.DisplayName(), "failed to set movement animation:", animRes)
			return false
		}
		e := p.Entity.TryMoveMaxPx(scaled.X, scaled.Y, speed)
		if !e.Success && !e.Collision {
			logz.Println(p.Entity.DisplayName(), "player failed to move:", e)
			logz.Println("", e.CollisionResult)
			p.Entity.Body.StopAnimation()
		}
		tryingToMove = true
	}
	if !p.Entity.Body.IsAttacking() {
		// if using faceMouse, make sure the player can't do it too rapidly
		if faceMouse {
			if p.ticksSinceLastMouseDirect > 5 {
				p.ticksSinceLastMouseDirect = 0
				mouseX, mouseY := ebiten.CursorPosition()
				r := p.Entity.GetScreenBodyRect()
				p.Entity.FaceTowards(float64(mouseX)-r.X, float64(mouseY)-r.Y)
				tryingToMove = true
			}
		} else {
			p.Entity.FaceTowards(scaled.X, scaled.Y)
		}
	}

	return tryingToMove
}

// handleActions handles all user actions. returns true if an action occurred.
func (p *Player) handleActions() bool {
	if inpututil.IsKeyJustPressed(ebiten.KeyF) {
		// TODO: commenting this out for now since combat system is out of date. need to fix it since so many updates have happened.
		// p.CharacterStateRef.UnequipWeapon()
		logz.TODO("toggle weapon equip")
		return true
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyE) {
		p.World.TogglePlayerMenu()
		return true
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyControlLeft) {
		p.Entity.IsSneaking = !p.Entity.IsSneaking
		logz.Println("Sneak toggled", p.Entity.IsSneaking)
		return true
	}

	if p.Entity.IsWeaponEquiped() {
		if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) && !p.Entity.IsAttacking() {
			// start attack and charge attack as long as mouse is pressed
			if p.Entity.IsUsingShield() {
				p.Entity.StopUsingShield()
			}
			// nil: the player has no chosen target, so their swing damages everything in the
			// attack area. Cross-fire and friendly fire are possible and consequential by design.
			res := p.Entity.StartMeleeAttack(nil)
			if !res.Success {
				logz.Warnln("handleActions", "failed to start melee attack:", res.Info)
			}
			return true
		}
		if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft) && p.Entity.AttackQueued() {
			// released the mouse after starting a power attack; let it fire
			if p.Entity.IsUsingShield() {
				logz.Panic("somehow we are using the shield even though we just released an attack?")
			}
			p.Entity.FinishMeleeAttack()
			return true
		}
	}
	if p.Entity.IsShieldEquiped() {
		if p.Entity.IsUsingShield() {
			// detect if we should stop using the shield
			// - entity is moving
			// - no longer holding the right click
			if !ebiten.IsMouseButtonPressed(ebiten.MouseButtonRight) || isTryingToMove() {
				p.Entity.StopUsingShield()
			}
		} else {
			// entity is not using shield; detect if we should start blocking
			if ebiten.IsMouseButtonPressed(ebiten.MouseButtonRight) {
				if !p.Entity.Movement.IsMoving {
					p.Entity.UseShield()
				}
			}
		}
	}

	if inpututil.IsKeyJustPressed(ebiten.KeySpace) {
		if p.Entity.IsSleeping {
			p.Entity.LeaveBed()
			return true
		}
		if p.Entity.IsSitting {
			p.Entity.LeaveChair()
			return true
		}
		x, y := p.Entity.X, p.Entity.Y
		// space bar can only activate NPCs, gates, doors, or containers. These are just the most commonly activated objects,
		// and adding this limitation stops the player from accidentally activating random misc things like lights
		// (you have to click on other specific objects directly if you want to activate them)
		if p.World.ActivateArea(p.Entity.GetFrontRect(), x, y, true, []defs.ObjectType{object.TypeDoor, object.TypeGate, object.TypeContainer}) {
			return true
		}
	}

	if !p.Entity.IsWeaponEquiped() {
		if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft) {
			if p.Entity.IsSleeping {
				p.Entity.LeaveBed()
				return true
			}
			if p.Entity.IsSitting {
				p.Entity.LeaveChair()
				return true
			}

			n, obj := p.World.GetHoverTarget()
			if n != nil {
				// prefer NPCs over objects
				n.Activate()
				return true
			} else if obj != nil {
				x, y := p.Entity.X, p.Entity.Y
				activateParams := object.ObjectActivationParams{
					ActivatorID: p.CharacterStateRef.ID,
					LockIDs:     characterstate.GetLockIDs(*p.CharacterStateRef, p.dataman),
				}
				result := obj.Activate(x, y, activateParams)
				if result.UpdateOccurred {
					p.World.HandleObjectUpdate(result, obj)
					return true
				}
			}
		}
	}

	return false
}

// isTryingToMove detects if there is currently input related to moving
func isTryingToMove() bool {
	return ebiten.IsKeyPressed(ebiten.KeyW) || ebiten.IsKeyPressed(ebiten.KeyA) || ebiten.IsKeyPressed(ebiten.KeyS) || ebiten.IsKeyPressed(ebiten.KeyD)
}
