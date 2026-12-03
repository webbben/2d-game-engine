package entity

import (
	"fmt"
	"image/color"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/webbben/2d-game-engine/audio"
	"github.com/webbben/2d-game-engine/config"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/model"
	"github.com/webbben/2d-game-engine/data/state"
	"github.com/webbben/2d-game-engine/entity/body"
	characterstate "github.com/webbben/2d-game-engine/entity/characterState"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/utils"
)

const ticksPerSecond = 60 // ebiten ticks run at 60 per second

type attackManager struct {
	attackQueued          bool
	waitingToFinishAttack bool // gets set if FinishMeleeAttack is called before the attack start animation is complete
	queuedAttack          AttackInfo
	waitingToAttack       bool // set when entity should trigger attack once movement or other things are done

	// intendedAttackTarget is who the most recent StartMeleeAttack call was aimed at, remembered so
	// the waitingToAttack retry can re-supply it. That retry runs from generic entity code with no
	// caller to ask again, and losing the target there would silently turn a targeted NPC swing back
	// into area damage -- reintroducing the friendly fire this whole mechanism exists to prevent.
	intendedAttackTarget *Entity

	chargeStartTick int64 // tick at which the attack began charging (when the wind-up/start animation finished)
}

func (am *attackManager) clearAttack() {
	am.attackQueued = false
	am.queuedAttack = AttackInfo{}
	am.chargeStartTick = 0
	am.intendedAttackTarget = nil
}

func (am *attackManager) queueAttack(attackInfo AttackInfo) bool {
	if am.attackQueued {
		return false
	}
	am.attackQueued = true
	am.queuedAttack = attackInfo
	return true
}

func (e *Entity) updateAttackManager() {
	// once the wind-up (start) animation has finished and is holding its pose, charging has begun.
	// record the tick this first happens so the power attack multiplier reflects actual hold time.
	if e.chargeStartTick == 0 && e.Body.GetCurrentAnimation() == body.AnimSlashStart && e.Body.AnimationFinished() {
		e.chargeStartTick = ebiten.Tick()
	}

	if e.waitingToAttack {
		if !e.Movement.IsMoving && e.Body.GetCurrentAnimation() == body.AnimIdle {
			e.StartMeleeAttack(e.intendedAttackTarget)
			e.waitingToAttack = false
		}
		return
	}

	if e.waitingToFinishAttack {
		if !e.IsAttacking() {
			logz.PanicCtx("updateAttackManager", "waiting to finish attack, but entity is not attacking...", e.ID(), e.Body.GetCurrentAnimation(), e.queuedAttack)
		}
		if e.Body.AnimationFinished() {
			// attack start animation is done, so proceed to finish the attack
			e.waitingToFinishAttack = false
			e.FinishMeleeAttack()
		}
	}
}

type AttackInfo struct {
	StartTick     int64
	Attacker      id.CharacterStateID
	Damage        defs.RealDamage
	StunTicks     int
	TargetRect    model.Rect
	ExcludeEntIds []string
	Origin        model.Vec2

	// IntendedTarget is the character this swing is aimed at, or empty when the attack has no
	// designated target.
	//
	// Set, the attack lands on that character and nothing else -- see ActiveMap.AttackArea. Empty,
	// it damages everything overlapping TargetRect, which is how the player attacks: they have no
	// chosen target, so cross-fire and friendly fire are possible and consequential by design.
	//
	// This is what stops NPCs hitting their own side. TargetRect alone can't, because it is a 12x12
	// box one tile in front of the attacker and a cluster of fighters puts allies inside it. An NPC
	// already knows which opponent it is engaging (FightTask picks one every tick and won't swing
	// unless that opponent is in reach), so recording the choice here costs nothing and makes the
	// swing unable to land on anyone else.
	IntendedTarget id.CharacterStateID
}

// GetFrontRect returns the tile rect that is right in front of the entity
func (e Entity) GetFrontRect() model.Rect {
	// we want to make a rect that's a little smaller, so that we can't reach things that are too far away.
	// It seems like a rect that is a full tilesize is a little too big
	targetRectSize := float64(config.TileSize * 3 / 4)
	collisionRect := e.CollisionRect()
	offsetX := (collisionRect.W - targetRectSize) / 2
	offsetY := (collisionRect.H - targetRectSize) / 2
	targetRect := model.Rect{
		X: collisionRect.X + offsetX,
		Y: collisionRect.Y + offsetY,
		W: targetRectSize,
		H: targetRectSize,
	}
	switch e.Movement.Direction {
	case model.Left:
		targetRect.X -= config.TileSize
	case model.Right:
		targetRect.X += config.TileSize
	case model.Up:
		targetRect.Y -= config.TileSize
	case model.Down:
		targetRect.Y += config.TileSize
	}
	return targetRect
}

// TargetInMeleeReach returns true if the target is within the area this entity's melee attack would hit.
func (e Entity) TargetInMeleeReach(target *Entity) bool {
	return e.GetFrontRect().Intersects(target.CollisionRect())
}

type StartAttackResult struct {
	Success bool
	Info    string
}

// StartMeleeAttack begins a melee attack. Once started, we await "FinishMeleeAttack" to actually perform the attack and do damage.
// Until that function is called, it just holds the "start melee attack" pose.
// This is split into two functions to allow "charge ups" for power attacks.
//
// target is the entity this swing is aimed at, or nil for an attack with no designated target. See
// AttackInfo.IntendedTarget for what that changes: an attack with a target lands on it and nothing
// else, one without damages everything in the attack area. NPCs pass their chosen opponent; the
// player passes nil.
func (e *Entity) StartMeleeAttack(target *Entity) StartAttackResult {
	// Remembered before anything can fail, so the waitingToAttack retry below can re-supply it.
	e.intendedAttackTarget = target

	charDef := e.dataman.CharacterDefs.Get(e.characterStateRef.DefID)

	if !e.IsWeaponEquiped() && !charDef.CanFightUnarmed {
		logz.PanicCtx("Combat", "tried to swing weapon, but no weapon is equiped", e.DisplayName(), "canFightUnarmed:", charDef.CanFightUnarmed)
	}
	if e.IsStunned() {
		return StartAttackResult{
			Success: false,
			Info:    "stunned",
		}
	}
	if e.IsAttacking() {
		logz.PanicCtx("Combat", "tried to start melee attack, but entity is already attacking", e.DisplayName())
	}
	e.chargeStartTick = 0

	intendedTargetID := id.CharacterStateID("")
	if target != nil {
		intendedTargetID = target.ID()
	}

	// TODO: why are we directly calling Body.SetAnimation instead of the Entity.SetAnimation function?
	// 2026-10-02: verified - Entity.SetAnimation can't be used here, because it panics on exactly the
	// failure case combat needs to handle. Entity.SetAnimation panics when SetAnimation returns
	// !Success && !AlreadySet && the current animation is AnimIdle. Combat instead treats that case as
	// a cooperative retry (sets waitingToAttack, then waits for the current animation to finish).
	// The call order also differs: this sets the animation tick count BEFORE the SetAnimation call,
	// whereas Entity.SetAnimation sets it AFTER, and only on success. So routing this through the
	// wrapper would panic in combat's designed-for path. Keep calling Body directly.
	animationInterval := 6
	e.Body.SetAnimationTickCount(animationInterval)
	res := e.Body.SetAnimation(body.AnimSlashStart, body.SetAnimationOps{
		HoldLastFrame: true,
	})
	if !res.Success {
		logz.Println(string(e.ID()), "melee attack failed:", res.String())
		if !res.AlreadySet {
			// if not already attacking, then just wait to do the attack once whatever the current animation is finishes
			e.waitingToAttack = true
		}
		return StartAttackResult{
			Success: false,
			Info:    fmt.Sprintf("SetAnimation failed: %s", res.String()),
		}
	}

	if !e.queueAttack(AttackInfo{
		StartTick:      ebiten.Tick(),
		Attacker:       e.ID(),
		StunTicks:      20,
		TargetRect:     e.GetFrontRect(),
		ExcludeEntIds:  []string{string(e.ID())},
		Origin:         model.Vec2{X: e.X, Y: e.Y},
		IntendedTarget: intendedTargetID,
	}) {
		return StartAttackResult{
			Success: false,
			Info:    "failed to queue attack",
		}
	}
	return StartAttackResult{
		Success: true,
	}
}

func (e *Entity) FinishMeleeAttack() {
	if !e.attackQueued {
		logz.PanicCtx("FinishMeleeAttack", "no attack was in the queue", e.ID(), "current anim:", e.Body.GetCurrentAnimation())
	}
	if !e.IsAttacking() {
		logz.PanicCtx("FinishMeleeAttack", "entity is not currently attacking...", e.ID(), "current anim:", e.Body.GetCurrentAnimation(), "queued attack:", e.queuedAttack)
	}
	if !e.Body.AnimationFinished() {
		// wait until the start animation is done first; player or NPC probably called StartMeleeAttack but didn't try to charge the attack at all.
		e.waitingToFinishAttack = true
		return
	}

	charDef := e.dataman.CharacterDefs.Get(e.characterStateRef.DefID)
	isUnarmedAttack := !e.IsWeaponEquiped() && charDef.CanFightUnarmed

	// power attacks: the longer the attack was charged (held in the wind-up pose after the start
	// animation finished), the higher the damage multiplier. this is computed outside of the engine
	// via CombatSystemCalc since different games may want different balance.
	currentTick := ebiten.Tick()
	chargeTicks := currentTick - e.chargeStartTick
	if e.chargeStartTick == 0 {
		// charge start was never recorded (e.g. release landed on the same tick the wind-up finished);
		// treat this as an uncharged attack.
		chargeTicks = 0
	}
	if chargeTicks < 0 {
		// tick overflow/wrap-around; shouldn't happen, but don't let it break the attack.
		logz.Warnln("FinishMeleeAttack", "charge start tick was greater than current tick! did the tick integer overflow/wrap back to 0?", "charge start tick:", e.chargeStartTick, "current tick:", currentTick)
		chargeTicks = 0
	}
	chargeDuration := time.Duration(chargeTicks) * time.Second / ticksPerSecond
	mult := e.dataman.CombatSystemCalc.PowerAttackMultiplier(chargeDuration)

	// determine weapon info
	var weaponInfo defs.WeaponInfo

	if isUnarmedAttack {
		utils.PanicAssert(charDef.UnarmedDamage > 0, "charDef unarmed damage must be greater than 0")
		weaponInfo = defs.WeaponInfo{
			UnarmedAttack:       true,
			UnarmedAttackDamage: charDef.UnarmedDamage,
		}
	} else {
		weaponInfo = defs.WeaponInfo{
			ID:         e.equipedWeapon.ID,
			Condition:  e.characterStateRef.EquipedWeapon.Durability,
			WeaponType: e.equipedWeapon.GoverningSkill,
		}
	}

	// calculate damage and multiplier now that melee attack charging is done
	skills, attrs := characterstate.GetSkillsAndAttributes(e.characterStateRef.ID, e.dataman)

	attackerInfo := defs.AttackerInfo{
		Attrs:  attrs,
		Skills: skills,
	}
	dmg := e.dataman.CombatSystemCalc.MeleeWeaponDamage(mult, weaponInfo, attackerInfo)
	e.queuedAttack.Damage = dmg

	if e.characterStateRef.EquipedWeapon != nil {
		weaponDef := e.dataman.ItemDefs.Get(e.characterStateRef.EquipedWeapon.DefID)
		if weaponDef.SwingSFX != "" {
			volFactor := e.distanceVolumeFactor(1, config.TileSize*10)
			e.footstepSFX.AudioMgr.PlaySound(weaponDef.SwingSFX, volFactor, audio.PlaySoundParams{})
		}
	}

	e.World.AttackArea(e.queuedAttack)
	e.clearAttack()

	e.SetAnimation(AnimationOptions{
		AnimationName:         body.AnimSlashFinish,
		AnimationTickInterval: 6, // TODO: should this be a const or calculated from something? we already used this value before for melee attacks
		SetAnimationOps: body.SetAnimationOps{
			DoOnce: true,
			Force:  true, // TODO: is force needed?
		},
	})
}

// CancelMeleeAttack drops an attack that has been started but not yet released, putting the body back
// to idle. It is a no-op when there is nothing to drop.
//
// The line it draws is released vs still waiting. FinishMeleeAttack clears the queued attack before it
// sets the slash-finish animation, so an attack that has already gone out has attackQueued false and is
// left entirely alone -- a finish animation already playing runs to its end untouched. What this cleans
// up is the wind-up: an attack sitting in the queue, waiting for someone to call FinishMeleeAttack.
//
// That waiting state has no timeout of its own, which is why cancelling has to be explicit. A charged
// attack's countdown is owned by the fight task, and the retry that releases an uncharged one runs from
// generic entity code -- so if a fight ends while one is in flight, nothing is left driving it and the
// entity stays frozen in its wind-up pose with an attack that never resolves.
func (e *Entity) CancelMeleeAttack() {
	if e.waitingToAttack {
		e.waitingToAttack = false
		e.intendedAttackTarget = nil
	}
	if !e.attackQueued {
		return
	}
	e.waitingToFinishAttack = false
	e.clearAttack()
	// Only reachable while holding the wind-up pose: an attack that got as far as the finish animation
	// has already cleared itself, so this can't cut one short.
	if e.Body.IsAttacking() {
		e.Body.StopAnimation()
	}
}

func (e *Entity) ReceiveAttack(attack AttackInfo) {
	logz.Printf("ReceiveAttack", "entity %s received an attack", e.ID())
	utils.PanicAssert(!e.IsDead(), "entity received attack while dead")
	utils.PanicAssert(attack.Damage > 0, "attack damage was <= 0")
	utils.PanicAssert(attack.Attacker != "", "no attacker info")

	realDamage := attack.Damage
	finalDamage := e.dataman.CombatSystemCalc.CalculateFinalDamage(realDamage, e.equippedArmorProtection)
	// damage is applied to health and shown to the player as a whole number; the calculation itself stays in floats.
	damageDealt := int(finalDamage)

	eventInfo := map[string]any{
		"attacker": attack.Attacker,
		"receiver": e.ID(),
		"damage":   damageDealt,
	}

	params := FloatTextParams{
		Font:     config.DefaultInfoFont,
		Color:    color.RGBA{255, 0, 0, 0},
		Duration: time.Second * 2,
	}
	txt := fmt.Sprintf("-%v", damageDealt)

	if e.IsUsingShield() && e.IsFacingTowards(attack.Origin.X-e.X, attack.Origin.Y-e.Y) {
		if !e.IsShieldEquiped() {
			logz.Panicln("ReceiveAttack", "entity is using shield, but no shield is equipped")
		}

		// attack was blocked; still some bump back, but no other change
		eventInfo["blocked"] = true
		moveError := e.TryBumpBack(config.TileSize/2, defaultWalkSpeed, attack.Origin, body.AnimShield, defaultIdleAnimationTickInterval)
		if !moveError.Success {
			// perhaps there was a collision?
			logz.Println(string(e.ID()), "shielded bump back failed:", moveError)
		}

		// play shield hit sound
		e.playHitSFX(e.characterStateRef.EquipedAuxiliary)

		wear := e.dataman.CombatSystemCalc.ShieldBlockDurabilityLoss(realDamage)
		e.characterStateRef.EquipedAuxiliary.Durability = max(0, e.characterStateRef.EquipedAuxiliary.Durability-wear)

		// TODO: once damage reduction/partial blocks are calculated, the damage dealt (blockedDamage) may be greater than 0.
		blockedDamage := 0
		e.FloatMGMT.AddFloatText(NewFloatText(fmt.Sprintf("%v", blockedDamage), FloatTextParams{
			Font:     config.DefaultInfoFont,
			Color:    color.RGBA{200, 200, 200, 0},
			Duration: time.Second * 2,
		}))

		e.eventBus.Publish(defs.Event{
			Type: pubsub.EventAttackEntity,
			Data: eventInfo,
		})
		return
	}

	// unset all attacks or pending attack logic
	if e.Body.IsAttacking() {
		// attack animations should be interrupted
		e.Body.StopAnimation()
	}
	if e.attackQueued {
		// if an attack is interrupted, clear the queued damage signal
		e.clearAttack()
	}
	e.waitingToAttack = false
	e.waitingToFinishAttack = false

	// apply armor deterioration
	// each equipped armor item rolls independently to take wear, weighted by its share of the total
	// base (authored) protection. base protection is used rather than real (condition-scaled) protection,
	// so the selection probabilities stay stable regardless of each piece's current durability.
	type armorWearCandidate struct {
		armorItem *state.ItemState
		itemDef   defs.ItemDef
	}
	var candidates []armorWearCandidate
	var totalBaseProtection defs.BaseProtection
	armorItems := []*state.ItemState{
		e.characterStateRef.EquipedHeadwear,
		e.characterStateRef.EquipedBodywear,
		e.characterStateRef.EquipedFootwear,
		e.characterStateRef.EquipedAuxiliary,
	}
	for _, armorItem := range armorItems {
		if armorItem == nil {
			continue
		}
		itemDef := e.dataman.ItemDefs.Get(armorItem.DefID)
		if itemDef.Protection <= 0 {
			// only do armor items
			continue
		}
		candidates = append(candidates, armorWearCandidate{armorItem: armorItem, itemDef: itemDef})
		totalBaseProtection += itemDef.Protection
	}
	armorWorn := false
	for _, c := range candidates {
		tookWear, wear := e.dataman.CombatSystemCalc.ArmorDurabilityLoss(c.itemDef.Protection, totalBaseProtection, realDamage)
		if tookWear {
			c.armorItem.Durability = max(0, c.armorItem.Durability-wear)
			armorWorn = true
			// TODO: add some kind of effect (breaking sfx?) to show that the armor is broken.
			// we could even unequip it, but not sure if that's the best option or not. Maybe there's some kind of visual effect and/or float text we could show though.
		}
	}
	if armorWorn {
		// armor protection scales with durability, so refresh the cached value
		e.equippedArmorProtection = e.calculateArmorProtection()
	}

	e.characterStateRef.Health -= damageDealt
	logz.Println(string(e.ID()), "current health:", e.characterStateRef.Health)

	e.Body.SetDamageFlicker(15)

	// if sitting or sleeping, get out of the chair or bed so that collisions are no longer disabled and bump back can be effected
	if e.IsSitting {
		e.LeaveChair()
	} else if e.IsSleeping {
		e.LeaveBed()
	}
	moveError := e.TryBumpBack(config.TileSize, defaultRunSpeed, attack.Origin, body.AnimIdle, defaultIdleAnimationTickInterval)
	if !moveError.Success {
		logz.Println(string(e.ID()), "failed to bump back:", moveError)
		if !moveError.Collision {
			logz.Panic("bump back failed, but it wasn't due to a collision. the bump back should always succeed unless the entity is up against a wall")
		}
	}

	if attack.StunTicks > 0 {
		e.stun(attack.StunTicks)
	}

	// play armor hit sound (body armor, or default if none)
	e.playHitSFX(e.characterStateRef.EquipedBodywear)

	e.FloatMGMT.AddFloatText(NewFloatText(txt, params))

	e.eventBus.Publish(defs.Event{
		Type: pubsub.EventAttackEntity,
		Data: eventInfo,
	})
}

func (e *Entity) stun(ticks int) {
	e.stunTicks = ticks
}

func (e Entity) IsStunned() bool {
	return e.stunTicks > 0
}

func (e Entity) IsWeaponEquiped() bool {
	// ensure that weapon set matches equiped weapon
	partIsNone := e.Body.WeaponSet.PartSrc.None
	weaponIsNil := e.characterStateRef.EquipedWeapon == nil
	if weaponIsNil == partIsNone {
		return !weaponIsNil
	}
	// uh oh - we have a bugged case here. let's panic so it can be noticed and fixed.
	logz.Println(string(e.ID()), weaponIsNil, "part is none?:", partIsNone)
	logz.Panicln("Combat", "equiped weapon slot and weapon body part don't seem to match")
	return false
}

func (e Entity) IsShieldEquiped() bool {
	if e.characterStateRef.EquipedAuxiliary != nil {
		return e.equipedAuxiliary.Protection > 0
	}
	return false
}

// UseShield attempts to get the entity to use his shield. panics if no shield item is equipped, and fails if entity is stunned, moving, or not idle.
func (e *Entity) UseShield() bool {
	if !e.IsShieldEquiped() {
		logz.Println(string(e.ID()), "tried to use shield, but shield is not equipped")
		logz.Panicln("Combat", "tried to use shield, but shield is not equipped")
	}
	if e.IsStunned() {
		return false
	}
	if e.IsMoving() {
		// can't use shield while moving because moving is a different animation; would look like the entity is gliding across the map
		return false
	}
	if !e.IsIdle() {
		// cannot use shield unless currently Idle
		// don't allow attacks to be interrupted, and movement is supposed to disallow blocking anyway
		return false
	}

	res := e.Body.SetAnimation(body.AnimShield, body.SetAnimationOps{Force: true})
	return res.Success
}

func (e *Entity) StopUsingShield() {
	if !e.IsUsingShield() {
		logz.Println(string(e.ID()), "trying to stop using shield, but shield isn't being used")
		logz.Panicln("Combat", "trying to stop using shield, but shield isn't being used")
	}

	res := e.Body.SetAnimation(body.AnimIdle, body.SetAnimationOps{Force: true})
	if !res.Success {
		logz.Println(string(e.ID()), "failed to unset shield animation...")
		logz.Panicln("Combat", "failed to unset shield animation...")
	}
}

func (e Entity) IsUsingShield() bool {
	return e.Body.GetCurrentAnimation() == body.AnimShield
}

func (e Entity) IsIdle() bool {
	return e.Body.GetCurrentAnimation() == body.AnimIdle
}

// IsAttacking returns true if the entity is currently carrying out an attack.
// This is determined by the current animation.
func (e Entity) IsAttacking() bool {
	return e.Body.IsAttacking()
}

// AttackQueued returns true if an attack is already queued up to launch (possibly awaiting the "finish" phase)
func (e Entity) AttackQueued() bool {
	return e.attackQueued
}

func (e *Entity) playHitSFX(equipedItem *state.ItemState) {
	volFactor := e.distanceVolumeFactor(0.5, config.TileSize*10)
	if equipedItem != nil {
		itemDef := e.dataman.ItemDefs.Get(equipedItem.DefID)
		if itemDef.HitSFX != "" {
			e.footstepSFX.AudioMgr.PlaySound(itemDef.HitSFX, volFactor, audio.PlaySoundParams{})
			return
		}
	}
	if config.DefaultHitSfx != "" {
		e.footstepSFX.AudioMgr.PlaySound(config.DefaultHitSfx, volFactor, audio.PlaySoundParams{})
	}
}

func (e *Entity) HandleWeaponHit(target *Entity) {
	if e.characterStateRef.EquipedWeapon == nil {
		charDef := e.dataman.CharacterDefs.Get(e.characterStateRef.DefID)
		if charDef.CanFightUnarmed {
			return
		}
		logz.PanicCtx("HandleWeaponHit", "no weapon was equipped", e.ID())
	}
	wear := e.dataman.CombatSystemCalc.WeaponDurabilityLoss(target.equippedArmorProtection)
	e.characterStateRef.EquipedWeapon.Durability = max(0, e.characterStateRef.EquipedWeapon.Durability-wear)
}
