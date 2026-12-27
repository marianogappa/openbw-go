package scrrules

import (
	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/downgrade"
)

// FromSettings gives the rules for settings: the object limits (the unit pool too), disabled THG2 units, the order
// allocation rule, the flying SCV fix, the Top vs Bottom team alliances, the strict construction-spot
// terrain check, the hidden control groups, the stacked map unit rule, the Ghost's nuke target, the nuke's
// detonation frame, a new unit's Halo Rockets spots and walkable beacons.
func FromSettings(settings downgrade.SCRSettings) bwgame.Rules {
	return bwgame.Rules{
		Limits: bwgame.ObjectLimits{
			Images:      uint(settings.Limits.Images),
			Sprites:     uint(settings.Limits.Sprites),
			LoneSprites: uint(settings.Limits.LoneSprites),
			Bullets:     uint(settings.Limits.Bullets),
			Orders:      uint(settings.Limits.Orders),
			Units:       uint(settings.Limits.Units),
		},
		DisabledThingyUnits:                true,
		OrderAllocationRule:                settings.OrderAllocationRule(),
		FlyingSCVFix:                       settings.FlyingSCVFix(),
		TopVsBottomAlliances:               true,
		StrictConstructionSpotTerrainCheck: true,
		HiddenControlGroups:                true,
		SkipStackedMapUnits:                true,
		NukePaintTargetsUnit:               true,
		NukeDetonatesOnArrival:             true,
		NewUnitHitNearTargetIndex:          true,
		WalkableBeacons:                    true,
	}
}

// Prepare downgrades replay for the engine with SC:R rules (FromSettings) when scr is true, else with
// OpenBW's rules. The rules decide the unit pool, and with it the layout of the commands' unit tags.
func Prepare(replay []byte, scr bool) (*downgrade.Prepared, bwgame.Rules, error) {
	rules := bwgame.DefaultRules()
	if scr {
		settings, err := downgrade.ReadSCRSettings(replay)
		if err != nil {
			return nil, rules, err
		}
		rules = FromSettings(settings)
	}
	prepared, err := downgrade.PrepareForUnitPool(replay, uint32(rules.ObjectLimits().Units))
	return prepared, rules, err
}
