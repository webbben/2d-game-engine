// Package characterstate defines everything that goes into a characters (npc, or player) state.
package characterstate

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/webbben/2d-game-engine/clock"
	"github.com/webbben/2d-game-engine/data/datamanager"
	"github.com/webbben/2d-game-engine/data/defs"
	"github.com/webbben/2d-game-engine/data/id"
	"github.com/webbben/2d-game-engine/data/state"
	"github.com/webbben/2d-game-engine/item"
	"github.com/webbben/2d-game-engine/logz"
	"github.com/webbben/2d-game-engine/pubsub"
	"github.com/webbben/2d-game-engine/skills"
	"github.com/webbben/2d-game-engine/utils"
)

func GenerateUniquePlayerID(displayName string) id.UniquePlayerID {
	displayName = strings.TrimSpace(displayName)
	displayName = strings.ReplaceAll(displayName, " ", "_")
	playerID := id.UniquePlayerID(fmt.Sprintf("%s_%s", displayName, utils.GenerateUUID()[:8]))
	ValidateUniquePlayerID(playerID)
	return playerID
}

func ValidateUniquePlayerID(uniquePlayerID id.UniquePlayerID) {
	s := string(uniquePlayerID)
	if s == "" {
		logz.Panicln("UniquePlayerID", "UniquePlayerID was empty! This should've been set at the start of a new game...")
	}
	if strings.Contains(s, " ") {
		logz.Panicln("UniquePlayerID", "UniquePlayerID had spaces in it! it should use other characters like underscores or dashes instead.")
	}
	if strings.Contains(s, "/") {
		logz.Panicln("UniquePlayerID", "UniquePlayerID had slashes in it! these must not be used, to avoid confusing the filepaths.")
	}
}

// GetNetDrives returns the character's net personality drives, as produced by the given traits.
//
// This allocates on every call. That's fine for the intended uses -- a decision made at a moment, like
// whether to offer a surrender -- but a caller needing this every tick should cache the result
func GetNetDrives(traits []id.TraitID, dataman *datamanager.DataManager) map[id.DriveID]int {
	if dataman == nil {
		panic("dataman was nil")
	}
	drives := make(map[id.DriveID]int)

	for _, traitID := range traits {
		trait := dataman.TraitDefs.Get(traitID)
		for id, change := range trait.Drives {
			if _, exists := drives[id]; !exists {
				drives[id] = 0
			}
			drives[id] += change
		}
	}

	return drives
}

func AddItemToInventory(cs *state.CharacterState, invItem state.ItemState, dataman *datamanager.DataManager) (bool, state.ItemState) {
	succ, remaining := item.AddItemToStandardInventory(&cs.StandardInventory, invItem, dataman)
	cs.Validate()
	return succ, remaining
}

func RemoveItemFromInventory(cs *state.CharacterState, itemToRemove state.ItemState, dataman *datamanager.DataManager) (bool, state.ItemState) {
	return item.RemoveItemFromStandardInventory(&cs.StandardInventory, itemToRemove, dataman)
}

// SpendMoney spends the given amount of money from the entity's coin purse and/or inventory
func SpendMoney(inv *state.StandardInventory, value int, dataman *datamanager.DataManager) {
	if dataman == nil {
		logz.Panicln("SpendMoney", "dataman passed was nil")
	}
	// first, calculate our wallet
	wallet := map[int]int{}
	for _, coin := range append(inv.CoinPurse, inv.InventoryItems...) {
		if coin == nil {
			continue
		}
		itemDef := dataman.ItemDefs.Get(coin.DefID)
		if itemDef.Type == defs.TypeCurrency {
			val := itemDef.Value
			_, exists := wallet[val]
			if !exists {
				wallet[val] = 0
			}
			wallet[val] += coin.Quantity
		}
	}

	payment, success := bestPayment(value, wallet)
	if !success {
		// wallet doesn't have enough money for payment!
		panic("player tried to spend money he doesn't have... add checks at transaction location")
	}

	totalPaid := 0
	for denom, numCoins := range payment {
		fmt.Println("denom:", denom, "num:", numCoins)
		totalPaid += denom * numCoins
	}
	fmt.Println("total paid", totalPaid)

	if totalPaid < value {
		logz.Panicln("SpendMoney", "total payment is less than what you're supposed to pay! did bestPayment calculate wrongly?")
	}

	overpaid := totalPaid - value

	// remove payment coins and add change coins
	for denom, numCoins := range payment {
		if numCoins == 0 {
			continue
		}
		itemID := fmt.Sprintf("currency_value_%v", denom)
		coinsToRemove := dataman.NewItemState(id.ItemID(itemID), numCoins)
		success, remaining := item.RemoveItemFromStandardInventory(inv, *coinsToRemove, dataman)
		if !success || remaining.Quantity != 0 {
			logz.Println("SpendMoney", "remaining unpaid coins:", remaining.String())
			logz.Panicf("failed to pay all coins")
		}
	}

	// if change was given, put it into the player's coin purse
	if overpaid > 0 {
		change := CalculateCoins(overpaid)
		for denom, numCoins := range change {
			if numCoins == 0 {
				continue
			}
			itemID := fmt.Sprintf("currency_value_%v", denom)
			coinItem := dataman.NewItemState(id.ItemID(itemID), numCoins)
			success, _ := item.AddItemToStandardInventory(inv, *coinItem, dataman)
			if !success {
				fmt.Println("failed to add coin to inventory")
			}
		}
	}
}

func EarnMoney(inv *state.StandardInventory, value int, dataman *datamanager.DataManager) {
	coins := CalculateCoins(value)
	for denom, numCoins := range coins {
		if numCoins == 0 {
			continue
		}
		itemID := fmt.Sprintf("currency_value_%v", denom)
		coinItem := dataman.NewItemState(id.ItemID(itemID), numCoins)
		success, _ := item.AddItemToStandardInventory(inv, *coinItem, dataman)
		if !success {
			fmt.Println("failed to add coin to inventory")
		}
	}
}

func bestPayment(price int, wallet map[int]int) (map[int]int, bool) {
	totalValue := 0
	for d, c := range wallet {
		totalValue += d * c
	}
	if totalValue < price {
		return nil, false
	}

	denoms := []int{1000, 100, 50, 10, 5, 1}
	bestOverpay := math.MaxInt
	bestUsed := math.MaxInt
	var bestCombo map[int]int

	var dfs func(idx, paid, used int, combo map[int]int)
	dfs = func(idx, paid, used int, combo map[int]int) {
		if paid >= price {
			overpay := paid - price
			if overpay < bestOverpay || (overpay == bestOverpay && used < bestUsed) {
				bestOverpay = overpay
				bestUsed = used
				bestCombo = make(map[int]int)
				maps.Copy(bestCombo, combo)
			}
			return
		}

		if idx >= len(denoms) {
			return
		}

		denom := denoms[idx]
		for count := 0; count <= wallet[denom]; count++ {
			newPaid := paid + denom*count
			if newPaid > price+1000 { // pruning
				break
			}
			combo[denom] = count
			dfs(idx+1, newPaid, used+count, combo)
			delete(combo, denom)
		}
	}

	dfs(0, 0, 0, map[int]int{})
	return bestCombo, true
}

func CalculateCoins(value int) map[int]int {
	coins := map[int]int{}
	coins[1000] = 0
	coins[100] = 0
	coins[50] = 0
	coins[10] = 0
	coins[5] = 0
	coins[1] = 0

	if value >= 1000 {
		value1000 := value / 1000
		value -= value1000 * 1000
		coins[1000] = value1000
	}
	if value >= 100 {
		value100 := value / 100
		value -= value100 * 100
		coins[100] = value100
	}
	if value >= 50 {
		value50 := value / 50
		value -= value50 * 50
		coins[50] = value50
	}
	if value >= 10 {
		value10 := value / 10
		value -= value10 * 10
		coins[10] = value10
	}
	if value >= 5 {
		value5 := value / 5
		value -= value5 * 5
		coins[5] = value5
	}
	if value >= 1 {
		value1 := value
		value = 0
		coins[1] = value1
	}

	if value != 0 {
		logz.Println("CalculateCoins", value)
		logz.Panicln("CalculateCoins", "remaining value ended up not being zero... is the logic here broken?")
	}

	return coins
}

func IsItemEquipped(itemID id.ItemID, charState state.CharacterState) bool {
	if itemID == "" {
		panic("itemID was empty")
	}

	if charState.EquipedHeadwear != nil && charState.EquipedHeadwear.DefID == itemID {
		return true
	}
	if charState.EquipedBodywear != nil && charState.EquipedBodywear.DefID == itemID {
		return true
	}
	if charState.EquipedFootwear != nil && charState.EquipedFootwear.DefID == itemID {
		return true
	}
	if charState.EquipedWeapon != nil && charState.EquipedWeapon.DefID == itemID {
		return true
	}
	if charState.EquipedAuxiliary != nil && charState.EquipedAuxiliary.DefID == itemID {
		return true
	}
	if charState.EquipedAmmo != nil && charState.EquipedAmmo.DefID == itemID {
		return true
	}
	if charState.EquipedRing1 != nil && charState.EquipedRing1.DefID == itemID {
		return true
	}
	if charState.EquipedRing2 != nil && charState.EquipedRing2.DefID == itemID {
		return true
	}
	if charState.EquipedAmulet != nil && charState.EquipedAmulet.DefID == itemID {
		return true
	}
	return false
}

func GetLockIDs(charState state.CharacterState, dataman *datamanager.DataManager) []string {
	// make a map, since there could be multiple keys that have the same lock IDs in them.
	seen := map[string]bool{}
	lockIDs := []string{}

	for _, is := range charState.InventoryItems {
		if is == nil {
			continue
		}

		itemDef := dataman.ItemDefs.Get(is.DefID)

		if itemDef.Type == defs.TypeKey {
			for _, id := range itemDef.LockIDs {
				if seen[id] {
					continue
				}
				seen[id] = true
				lockIDs = append(lockIDs, id)
			}
		}
	}

	return lockIDs
}

func AddKnowledge(topicID defs.TopicID, dataman *datamanager.DataManager, eventBus *pubsub.EventBus) {
	playerState := dataman.CharacterStates.Get(id.PlayerStateID)
	if _, exists := playerState.Knowledge[topicID]; exists {
		// knowledge already exists, so do nothing
		logz.Println("AddKnowledge", "topic already known:", topicID)
		return
	}

	logz.Warnln("AddKnowledge", "New knowledge topic:", topicID)

	playerState.Knowledge[topicID] = true

	topicDef := dataman.DialogTopics.Get(topicID)

	eventBus.Publish(defs.Event{
		Type: pubsub.EventNewKnowledgeTopic,
		Data: map[string]any{
			"topicID":          topicID,
			"topicDisplayName": topicDef.Prompt,
		},
	})
}

func ActivateItem(itemState *state.ItemState, dataman *datamanager.DataManager, eventBus *pubsub.EventBus) {
	if itemState == nil {
		logz.Panic("itemState was nil")
	}
	itemDef := dataman.ItemDefs.Get(itemState.DefID)

	switch itemDef.Type {
	case defs.TypeBook:
		if itemDef.BookID == "" {
			logz.Println("ActivateItem", itemState.DefID)
			logz.Panicln("ActivateItem", "book item didn't have a bookID")
		}
		bookDef := dataman.BookDefs.Get(itemDef.BookID)
		for _, topic := range bookDef.KnowledgeTopics {
			AddKnowledge(topic, dataman, eventBus)
		}
	default:
		logz.Warnln("ActivateItem", "item was activated, but no logic is assigned to its type. item ID:", itemState.DefID, "item type:", itemDef.Type)
	}
}

func CalculateOpinion(opinionHolder, subject *state.CharacterState, currentTime clock.GameTime, dataman *datamanager.DataManager) ([]defs.OpinionModifier, int) {
	mods := []defs.OpinionModifier{}
	opinion := 0

	// just to be safe, since some old character states from old load files might not have this
	if opinionHolder.OpinionMods == nil {
		opinionHolder.OpinionMods = make(map[id.CharacterStateID][]defs.OpinionModifier)
	}
	if subject.OpinionMods == nil {
		subject.OpinionMods = make(map[id.CharacterStateID][]defs.OpinionModifier)
	}

	// first, count up existing modifiers if they exist
	if opinionMods, exists := opinionHolder.OpinionMods[subject.ID]; exists {
		activeOpinionMods := []defs.OpinionModifier{}

		for _, opinionMod := range opinionMods {
			// first, make sure this opinion mod isn't expired
			if opinionMod.Until != nil {
				if currentTime.IsAfter(*opinionMod.Until) {
					// this one is already expired, so skip it and remove it from character state opinion mods
					continue
				}
			}
			activeOpinionMods = append(activeOpinionMods, opinionMod)

			mods = append(mods, opinionMod)
			opinion += opinionMod.Mod
		}

		opinionHolder.OpinionMods[subject.ID] = activeOpinionMods
	}

	// next, check traits for opinion mods
	// trait opinion mods are based on what the subject has; so we look at the subject's traits, not our own
	for _, traitID := range subject.Traits {
		traitDef := dataman.TraitDefs.Get(traitID)

		if traitDef.SameTraitOpinionModifier.Mod != 0 {
			if slices.Contains(opinionHolder.Traits, traitID) {
				// both characters share this trait; apply same trait mod
				mod := traitDef.SameTraitOpinionModifier
				mods = append(mods, mod)
				opinion += mod.Mod
			}
		}

		if traitDef.OtherTraitOpinionModifiers != nil {
			for _, myTraitID := range opinionHolder.Traits {
				mod := traitDef.OtherTraitOpinionModifiers[myTraitID]
				mods = append(mods, mod)
				opinion += mod.Mod
			}
		}
	}

	// check for culture opinion mods
	holderCharDef := dataman.CharacterDefs.Get(opinionHolder.DefID)
	cultureDef := dataman.CultureDefs.Get(holderCharDef.CultureID)
	subjectCharDef := dataman.CharacterDefs.Get(subject.DefID)
	subjectCultureDef := dataman.CultureDefs.Get(subjectCharDef.CultureID)

	if cultureDef.ID == subjectCultureDef.ID {
		// TODO: should this go somewhere in the culture def or config? probably shouldn't be hardcoded here
		mods = append(mods, defs.OpinionModifier{
			Mod:    20,
			Reason: "Same culture",
		})
		opinion += 20
	} else {
		// check culture group opinions first
		if cultureDef.GroupID != "" {
			cultureGroup := dataman.CultureGroupDefs.Get(cultureDef.GroupID)
			if subjectCultureDef.GroupID != "" {
				subjectGroup := dataman.CultureGroupDefs.Get(subjectCultureDef.GroupID)
				if mod, exists := cultureGroup.OtherGroupOpinions[subjectGroup.ID]; exists {
					mods = append(mods, mod)
					opinion += mod.Mod
				}
			}
		}
		// also check individual culture opinions (if any)
		if mod, exists := cultureDef.OtherCultureOpinions[subjectCultureDef.ID]; exists {
			mods = append(mods, mod)
			opinion += mod.Mod
		}
	}

	return mods, opinion
}

func AddOpinionModifier(holder, subject id.CharacterStateID, mod defs.OpinionModifier, dataman *datamanager.DataManager) {
	holderState := dataman.CharacterStates.Get(holder)
	if holderState.OpinionMods == nil {
		holderState.OpinionMods = make(map[id.CharacterStateID][]defs.OpinionModifier)
	}
	holderState.OpinionMods[subject] = append(holderState.OpinionMods[subject], mod)
}

// GetCultureMods returns the net skill and attribute modifiers from a culture group and its individual culture.
// The group carries the bulk of the mods; the culture def is an optional per-culture tweak.
func GetCultureMods(cultureDef defs.CultureDef, cultureGroup defs.CultureGroupDef) (skillMods map[id.SkillID]int, attrMods map[id.AttributeID]int) {
	skillMods = make(map[id.SkillID]int)
	attrMods = make(map[id.AttributeID]int)

	// apply culture group mods first
	for attrID, mod := range cultureGroup.AttrMods {
		attrMods[attrID] += mod
	}
	for skillID, mod := range cultureGroup.SkillMods {
		skillMods[skillID] += mod
	}

	// then apply individual culture mods
	for attrID, mod := range cultureDef.AttrMods {
		attrMods[attrID] += mod
	}
	for skillID, mod := range cultureDef.SkillMods {
		skillMods[skillID] += mod
	}

	return skillMods, attrMods
}

// GetSkillsAndAttributes returns the net skills and attributes of a character. Utilizes caching, so its safe to call on hot paths.
func GetSkillsAndAttributes(charStateID id.CharacterStateID, dataman *datamanager.DataManager) (skills map[id.SkillID]int, attrs map[id.AttributeID]int) {
	return dataman.ResolveCharacterLevels(charStateID, func() (map[id.SkillID]int, map[id.AttributeID]int) {
		return CalculateSkillsAndAttributes(charStateID, dataman)
	})
}

// CalculateSkillsAndAttributes calculates net skills and attributes for a character, factoring everything in.
// WARNING: This should not be called on a hot path; You should generally call GetSkillsAndAttributes instead, which incorporates caching.
func CalculateSkillsAndAttributes(charStateID id.CharacterStateID, dataman *datamanager.DataManager) (skills map[id.SkillID]int, attrs map[id.AttributeID]int) {
	// get base skill levels
	characterState := dataman.CharacterStates.Get(charStateID)

	skillLevels := maps.Clone(characterState.BaseSkills)
	attrLevels := maps.Clone(characterState.BaseAttributes)

	// factor in trait modifiers
	for _, traitID := range characterState.Traits {
		traitDef := dataman.TraitDefs.Get(traitID)
		for attrID, mod := range traitDef.AttributeChanges {
			attrLevels[attrID] += mod
		}
		for skillID, mod := range traitDef.SkillChanges {
			skillLevels[skillID] += mod
		}
	}

	// factor in culture modifiers
	charDef := dataman.CharacterDefs.Get(characterState.DefID)
	if charDef.CultureID != "" {
		cultureDef := dataman.CultureDefs.Get(charDef.CultureID)
		var cultureGroup defs.CultureGroupDef
		if cultureDef.GroupID != "" {
			cultureGroup = dataman.CultureGroupDefs.Get(cultureDef.GroupID)
		}
		skillMods, attrMods := GetCultureMods(cultureDef, cultureGroup)
		for attrID, mod := range attrMods {
			attrLevels[attrID] += mod
		}
		for skillID, mod := range skillMods {
			skillLevels[skillID] += mod
		}
	}

	// factor in active effects
	for _, effect := range characterState.ActiveEffects {
		for attrID, mod := range effect.ActiveEffectMods.TempAttrMods {
			attrLevels[attrID] += mod
		}
		for skillID, mod := range effect.ActiveEffectMods.TempSkillMods {
			skillLevels[skillID] += mod
		}
	}

	// factor in damage to attributes and skills
	for attrID, dmg := range characterState.AttributeDamage {
		attrLevels[attrID] -= int(dmg)
	}
	for skillID, dmg := range characterState.SkillDamage {
		skillLevels[skillID] -= int(dmg)
	}

	return skillLevels, attrLevels
}

func AddSkillXP(charStateID id.CharacterStateID, skillID id.SkillID, xp int, dataman *datamanager.DataManager, eventBus *pubsub.EventBus) {
	if xp <= 0 {
		logz.Panic("xp was <= 0")
	}
	if skillID == "" {
		logz.Panic("skillID was empty")
	}
	if charStateID == "" {
		logz.Panic("charStateID was empty")
	}
	if eventBus == nil {
		logz.Panic("event bus was nil")
	}
	if dataman == nil {
		logz.Panic("dataman was nil")
	}

	lvlSys := dataman.LevelSysParams
	if lvlSys == nil || lvlSys.XPToNextSkillLevel == nil {
		logz.Panic("level sys was nil or incorrectly configured")
	}

	charState := dataman.CharacterStates.Get(charStateID)
	if charState.PendingLevelUp {
		logz.Println("AddSkillXP", "Character is already pending level up; XP gain ignored.", charState.ID)
		return
	}

	logz.Printf("AddSkillXP", "%s: gained %v XP", skillID, xp)

	curLevel := charState.BaseSkills[skillID]
	if lvlSys.SkillLevelCap <= 0 {
		logz.Panic("invalid skill level cap! (must be a positive non-zero value)")
	}
	if curLevel >= lvlSys.SkillLevelCap {
		return
	}

	if charState.SkillXP == nil {
		// just for backwards compatibility technically... but we should probably just create this in the constructor function for CharacterState
		charState.SkillXP = make(map[id.SkillID]int)
	}
	charState.SkillXP[skillID] += xp
	logz.Println("AddSkillXP", "current XP:", charState.SkillXP[skillID])

	nextLevelXP := lvlSys.XPToNextSkillLevel(curLevel)
	if nextLevelXP <= 0 {
		logz.PanicCtx("AddSkillXP", "nextLevelXP was invalid; it must be a positive non-zero value:", nextLevelXP)
	}
	logz.Println("AddSkillXP", "next level up XP:", nextLevelXP)
	if charState.SkillXP[skillID] < nextLevelXP {
		return
	}

	// skill level up! leftover XP carries into next level
	charState.SkillXP[skillID] -= nextLevelXP
	charState.BaseSkills[skillID] += 1
	// The resolved levels cache derives from BaseSkills, so it now holds a value that no longer matches
	// the character. Without this the character's combat skills would be frozen at whatever they were
	// the first time anything read them. See dataman.ResolveCharacterLevels.
	dataman.MarkCharacterLevelsDirty(charStateID)

	// weighted progress towards a character level up
	weight := lvlSys.MiscWeight
	charDef := dataman.CharacterDefs.Get(charState.DefID)
	classDef := dataman.ClassDefs.Get(charDef.ClassDefID)
	switch classDef.SkillCategories[skillID] {
	case skills.SkillCategoryMajor:
		weight = lvlSys.MajorWeight
	case skills.SkillCategoryMinor:
		weight = lvlSys.MinorWeight
	}
	charState.LevelUpWeight += weight

	// record which skill have leveled up, so that we can determine which attributes are affected later on during character level up.
	if charState.SkillLevelUps == nil {
		charState.SkillLevelUps = make(map[id.SkillID]int)
	}
	charState.SkillLevelUps[skillID] += 1

	eventBus.Publish(defs.Event{
		Type: pubsub.EventSkillLevelUp,
		Data: map[string]any{
			pubsub.DataKey: pubsub.SkillLevelUpEventData{
				CharacterStateID: charStateID,
				SkillID:          skillID,
				NewLevel:         curLevel + 1,
			},
		},
	})

	// LevelUpWeight crossing the K constant marks character level up as pending
	k := skills.CalculateK(*lvlSys)
	if charState.LevelUpWeight >= k {
		charState.PendingLevelUp = true
		eventBus.Publish(defs.Event{
			Type: pubsub.EventLevelUpReady,
			Data: map[string]any{
				"charID": charStateID,
			},
		})
	}
}

// NeverFlees reports whether a character is authorially incapable of fleeing combat.
//
// This is a hard override: it's authored data (a character's in-fiction role, not a calculation),
// and it's checked before any willingness-to-flee calculation, so no amount of low confidence can
// talk a soldier out of holding the line. Both flags are OR'd, so a rule declared on a class applies
// to every character of that class, and a flag on an individual character def covers a specific
// exception to it.
//
// Note this is deliberately separate from traits. A trait that makes someone hard to scare is a
// softer, calculated route to the same outcome, and stacks additively with other traits. If you're
// reaching for this function, the question is whether the rule is true of "every soldier" (ClassDef)
// or of one specific person (CharacterDef) -- not of a kind of person described by traits.
func NeverFlees(charStateID id.CharacterStateID, dataman *datamanager.DataManager) bool {
	if dataman == nil {
		panic("dataman was nil")
	}

	charState := dataman.CharacterStates.Get(charStateID)
	charDef := dataman.CharacterDefs.Get(charState.DefID)
	classDef := dataman.ClassDefs.Get(charDef.ClassDefID)

	return charDef.NeverFlee || classDef.NeverFlee
}

// IsDeadOrDying reports whether a character is dead, or has taken a killing blow that has not been
// processed as a death yet.
//
// Both halves are load-bearing, and checking only one is a bug that hides for a tick. Dead is set by
// Kill(), which runs on the entity's own update; health goes to zero the moment damage lands. An
// entity can therefore sit at zero health with Dead still false, and anything that asks "is this
// character alive?" in that window gets the wrong answer from a Dead-only check.
//
// This is the same question Entity.IsDead() answers, from the character-state side rather than the
// entity side. The two are deliberately equivalent, so a caller can use whichever it can reach: this
// one works from a character ID alone (which is what combat deals in, and what survives an NPC being
// unloaded from the map), while Entity.IsDead() needs the entity.
//
// Note World.IsDead does NOT match these -- it checks Dead alone. See its doc comment.
func IsDeadOrDying(charStateID id.CharacterStateID, dataman *datamanager.DataManager) bool {
	if dataman == nil {
		panic("dataman was nil")
	}

	charState := dataman.CharacterStates.Get(charStateID)
	return charState.Dead || charState.GetHealth() <= 0
}

func ProcessEntityEffects(cs *state.CharacterState, dataman *datamanager.DataManager, eventBus *pubsub.EventBus, currentTime clock.GameTime) {
	// this is for detecting if cached values for skills and attributes for this character need recalculating.
	dirty := false

	tempHealthMod := 0
	tempStaminaMod := 0

	// apply accumulation for per-second effects
	for _, effect := range cs.ActiveEffects {
		elapsed := clock.GameDuration(currentTime - effect.StartTime)

		// clamp elapsed to effect's lifetime, to prevent over-applies in the following scenarios:
		// - slow machine catch-up ticks push currentTime past ExpiresAt by a (gametime) second or two
		// - timelapse (sleep/travel): the first tick after the lapse applies the effect's full remaining
		//   lifetime total (bounded at rate x duration), then the expiry sweep below removes it. This is
		//   deliberate Morrowind-style behavior: effects keep working while you rest - a poison you sleep
		//   through deals its remaining damage on wake, and can kill you.
		if effect.ExpiresAt != nil {
			elapsed = min(elapsed, clock.GameDuration(*effect.ExpiresAt-effect.StartTime))
		}

		progress := float64(elapsed) / float64(clock.SecondsPerMinute)

		// NOTE: currently, a GameTime "Minute" is roughly equivalent to a real world second.
		// So, for an effect's "per second" rate, we apply it "per minute" in terms of GameTime.
		for attrID, rate := range effect.Payload.PersistentMod.AttrMods {
			target := float64(rate) * progress
			if delta := target - effect.ActiveEffectMods.PersAttrApplied[attrID]; delta != 0 {
				cs.AttributeDamage[attrID] = math.Max(0, cs.AttributeDamage[attrID]+delta)
				effect.ActiveEffectMods.PersAttrApplied[attrID] = target
				dirty = true
			}
		}

		for skillID, rate := range effect.Payload.PersistentMod.SkillMods {
			target := float64(rate) * progress
			if delta := target - effect.ActiveEffectMods.PersSkillApplied[skillID]; delta != 0 {
				cs.SkillDamage[skillID] = math.Max(0, cs.SkillDamage[skillID]+delta)
				effect.ActiveEffectMods.PersSkillApplied[skillID] = target
				dirty = true
			}
		}

		if effect.Payload.PersistentMod.HealthMod != 0 {
			target := float64(effect.Payload.PersistentMod.HealthMod) * progress
			if delta := target - effect.ActiveEffectMods.PersHealthApplied; delta != 0 {
				// No zero floor: stored health may go negative while a fortify effect
				// holds the composed value (GetHealth) above zero - that negative is
				// exactly what kills the character when the fortify expires.
				// Cap restore effects at the composed max (base + temp mods), so healing
				// while drained fills to the drained max; the stored value can never
				// exceed the base max, so fortify headroom needs no clamping here.
				cs.Health = math.Min(cs.Health-delta, cs.MaxHealth+cs.TempHealthMod)
				effect.ActiveEffectMods.PersHealthApplied = target
			}
		}
		if effect.Payload.PersistentMod.StaminaMod != 0 {
			target := float64(effect.Payload.PersistentMod.StaminaMod) * progress
			if delta := target - effect.ActiveEffectMods.PersStaminaApplied; delta != 0 {
				// see the health branch above for the clamp rationale
				cs.Stamina = math.Min(cs.Stamina-delta, cs.MaxStamina+cs.TempStaminaMod)
				effect.ActiveEffectMods.PersStaminaApplied = target
			}
		}

		// also get sum of any temporary mods to health and stamina, while we are iterating through these effects
		// (note: we don't mark dirty for any change to health or stamina here)
		tempHealthMod += effect.Payload.TemporaryMod.HealthMod
		tempStaminaMod += effect.Payload.TemporaryMod.StaminaMod
	}

	cs.TempHealthMod = float64(tempHealthMod)
	cs.TempStaminaMod = float64(tempStaminaMod)

	// remove expired effects
	// this is done after applying effects, so an effect expiring this tick lands it's final total first.
	if len(cs.ActiveEffects) > 0 {
		cs.ActiveEffects = slices.DeleteFunc(cs.ActiveEffects, func(effect *state.EntityEffectState) bool {
			if effect.ExpiresAt == nil {
				return false
			}
			if !effect.ExpiresAt.IsAfter(currentTime) {
				dirty = true
				eventBus.Publish(defs.Event{
					Type: pubsub.EventEntityEffectExpired,
					Data: map[string]any{
						"charID":      cs.ID,
						"effectID":    effect.EffectID,
						"sourceID":    effect.SourceID,
						"sourceName":  effect.SourceName,
						"description": effect.Description,
					},
				})
				return true
			}
			return false
		})
	}

	if dirty {
		dataman.MarkCharacterLevelsDirty(cs.ID)
	}
}
