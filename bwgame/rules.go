package bwgame

const UnitLimit = 1700

type ObjectLimits struct {
	Images      uint
	Sprites     uint
	LoneSprites uint
	Bullets     uint
	Orders      uint
}

var Legacy116ObjectLimits = ObjectLimits{
	Images:      5000,
	Sprites:     2500,
	LoneSprites: 500,
	Bullets:     100,
	Orders:      2000,
}

type Rules struct {
	Limits              ObjectLimits
	DisabledThingyUnits bool
	OrderAllocationRule bool
	FlyingSCVFix        bool
	// TopVsBottomAlliances allies each Top vs Bottom team at game start (allied victory and shared vision),
	// as BW does. OpenBW leaves teammates as enemies, and replays do not record the alliance. An alliance
	// command can still ally another team, but only without allied victory.
	TopVsBottomAlliances bool
	// StrictConstructionSpotTerrainCheck makes a building SCV reject a construction spot when the straight
	// move to it crosses any unwalkable terrain, including a small island that BW's movement check skips.
	// SC:R does this: on Attitude SE 2.1 the speck under the right-hand geysers makes it pick the second spot.
	StrictConstructionSpotTerrainCheck bool
	// NukePaintTargetsUnit makes a Ghost told to nuke a unit aim at that unit. OpenBW gives the NukeUnit
	// order the Ghost itself as target, so the Ghost launches at once, without turning, at its own position.
	NukePaintTargetsUnit bool
	// NukeDetonatesOnArrival detonates a Nuclear Missile in the order step where it reaches its target. The
	// missile's iscript signals at once, but OpenBW checks the signal only at the next order step, up to 8
	// frames later, so the missile and its explosion stay that much longer.
	NukeDetonatesOnArrival bool
	// NewUnitHitNearTargetIndex starts a new unit's Halo Rockets at the first of the 14 spots around the
	// target. OpenBW keeps the count of the unit that had the slot before, so a Valkyrie built in a dead
	// Valkyrie's slot aims its rockets at other spots than in SC:R.
	NewUnitHitNearTargetIndex bool
}

func DefaultRules() Rules {
	return Rules{Limits: Legacy116ObjectLimits}
}

func (r Rules) ObjectLimits() ObjectLimits {
	limits := r.Limits
	orDefault(&limits.Images, Legacy116ObjectLimits.Images)
	orDefault(&limits.Sprites, Legacy116ObjectLimits.Sprites)
	orDefault(&limits.LoneSprites, Legacy116ObjectLimits.LoneSprites)
	orDefault(&limits.Bullets, Legacy116ObjectLimits.Bullets)
	orDefault(&limits.Orders, Legacy116ObjectLimits.Orders)
	return limits
}

func (r Rules) OrderSupplyLowThreshold() uint {
	return r.ObjectLimits().Orders * 9 / 10
}

// HaloRocketsBulletCap is the number of active bullets at which Halo Rockets fail to fire: 80 of BW's 100.
// SC:R keeps the ratio when LMTS raises the bullet limit; a fixed 80 drops Valkyrie rockets in big fights.
func (r Rules) HaloRocketsBulletCap() uint {
	return r.ObjectLimits().Bullets * 4 / 5
}

func orDefault(value *uint, fallback uint) {
	if *value == 0 {
		*value = fallback
	}
}

func (f *StateFunctions) canAllocateOrder(u *Unit, orderType *OrderTypeT) bool {
	rules := &f.gameSt.Rules
	if !rules.OrderAllocationRule {
		return true
	}
	if f.st.ActiveOrdersSize < rules.OrderSupplyLowThreshold() && u.OrderQueueCount < 8 {
		return true
	}
	if u.OrderType.ID == OrdersDie || u.OrderType.ID == OrdersResetHarvestCollision {
		return true
	}
	return rules.FlyingSCVFix && u.OrderQueueCount >= 8 && u.OrderType.ID == OrdersConstructingBuilding && orderType.ID == OrdersResetCollision
}
