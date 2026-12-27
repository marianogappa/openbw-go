package openbw

import (
	"runtime/debug"
	"sync"

	"github.com/marianogappa/openbw-go/bwgame"
)

// OpenBWCommit is the OpenBW commit that the engine port matches.
const OpenBWCommit = "4b046d5"

const modulePath = "github.com/marianogappa/openbw-go"

// EngineInfo identifies the engine, the data and the rules of a game.
type EngineInfo struct {
	Version      string
	OpenBWCommit string
	DataHash     string
	// SourceFormat is the replay format that the downgrade read, for example "legacy".
	SourceFormat string
	// UnitLimit is the replay's unit array size: the LMTS units of a 1.21 replay, or 1700 without LMTS.
	UnitLimit uint32
	Rules     RulesInfo
}

// RulesInfo is the engine rules a game runs with.
type RulesInfo struct {
	// SCR is true when the rules come from the replay's SC:R settings.
	SCR bool
	// Custom is true when Options.Engine gave the rules.
	Custom                             bool
	Limits                             ObjectLimits
	DisabledThingyUnits                bool
	OrderAllocationRule                bool
	FlyingSCVFix                       bool
	TopVsBottomAlliances               bool
	StrictConstructionSpotTerrainCheck bool
	SkipStackedMapUnits                bool
	NukePaintTargetsUnit               bool
	NukeDetonatesOnArrival             bool
	NewUnitHitNearTargetIndex          bool
	WalkableBeacons                    bool
}

// ObjectLimits are the engine's object pool sizes.
type ObjectLimits struct {
	Images, Sprites, LoneSprites, Bullets, Orders, Units uint
}

func rulesInfo(source rulesSource, rules bwgame.Rules) RulesInfo {
	limits := rules.ObjectLimits()
	return RulesInfo{
		SCR:                                source == rulesFromSCR,
		Custom:                             source == rulesFromCustom,
		Limits:                             ObjectLimits{Images: limits.Images, Sprites: limits.Sprites, LoneSprites: limits.LoneSprites, Bullets: limits.Bullets, Orders: limits.Orders, Units: limits.Units},
		DisabledThingyUnits:                rules.DisabledThingyUnits,
		OrderAllocationRule:                rules.OrderAllocationRule,
		FlyingSCVFix:                       rules.FlyingSCVFix,
		TopVsBottomAlliances:               rules.TopVsBottomAlliances,
		StrictConstructionSpotTerrainCheck: rules.StrictConstructionSpotTerrainCheck,
		SkipStackedMapUnits:                rules.SkipStackedMapUnits,
		NukePaintTargetsUnit:               rules.NukePaintTargetsUnit,
		NukeDetonatesOnArrival:             rules.NukeDetonatesOnArrival,
		NewUnitHitNearTargetIndex:          rules.NewUnitHitNearTargetIndex,
		WalkableBeacons:                    rules.WalkableBeacons,
	}
}

var moduleVersion = sync.OnceValue(func() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "devel"
	}
	if info.Main.Path == modulePath && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	for _, dep := range info.Deps {
		if dep.Path == modulePath && dep.Version != "" {
			return dep.Version
		}
	}
	return "devel"
})

// Version is this module's version from the build info, or "devel".
func Version() string { return moduleVersion() }

// Info identifies the engine, the data and the rules of this game.
func (g *Game) Info() EngineInfo {
	return EngineInfo{
		Version:      Version(),
		OpenBWCommit: OpenBWCommit,
		DataHash:     g.data.FilesHash(),
		SourceFormat: g.prepared.Report.SourceFormat,
		UnitLimit:    g.prepared.Settings.Limits.Units,
		Rules:        g.rules,
	}
}
