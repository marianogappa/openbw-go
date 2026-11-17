package scrrules

import (
	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/downgrade"
)

// FromSettings gives the rules for settings: the object limits, disabled THG2 units, the order
// allocation rule, the flying SCV fix, the Top vs Bottom team alliances, the strict construction-spot
// terrain check, the Ghost's nuke target, the nuke's detonation frame and a new unit's
// Halo Rockets spots.
func FromSettings(settings downgrade.SCRSettings) bwgame.Rules {
	return bwgame.Rules{
		Limits: bwgame.ObjectLimits{
			Images:      uint(settings.Limits.Images),
			Sprites:     uint(settings.Limits.Sprites),
			LoneSprites: uint(settings.Limits.LoneSprites),
			Bullets:     uint(settings.Limits.Bullets),
			Orders:      uint(settings.Limits.Orders),
		},
		DisabledThingyUnits:                true,
		OrderAllocationRule:                settings.OrderAllocationRule(),
		FlyingSCVFix:                       settings.FlyingSCVFix(),
		TopVsBottomAlliances:               true,
		StrictConstructionSpotTerrainCheck: true,
		NukePaintTargetsUnit:               true,
		NukeDetonatesOnArrival:             true,
		NewUnitHitNearTargetIndex:          true,
	}
}
