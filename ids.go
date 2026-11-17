package openbw

import (
	"strconv"

	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/downgrade"
)

// UnitID is unique within a game: bits 0-12 are the unit index + 1 (1..1700, or up to 3400 with SC:R's
// LMTS unit pool, where it is the SC:R index), bits 13-31 are the slot's generation modulo 2^19. 0 means no unit.
type UnitID uint32

const (
	unitIndexBits       = 13
	unitGenerationLimit = 1 << (32 - unitIndexBits)
	legacyIndexBits     = 11
	legacyGenerations   = 32
	wideTagIndexBits    = 12
	wideTagGenerations  = 16
)

func unitIDOf(u *bwgame.Unit) UnitID {
	if u == nil {
		return 0
	}
	return UnitID(uint32(u.Index+1) | (u.UnitIDGeneration%unitGenerationLimit)<<unitIndexBits)
}

// Index is the unit index + 1.
func (id UnitID) Index() uint16 { return uint16(id & (1<<unitIndexBits - 1)) }

// Generation is how many times the index was reused, modulo 2^19.
func (id UnitID) Generation() uint32 { return uint32(id) >> unitIndexBits }

// LegacyTag is the 1.16 unit tag and OpenBW unit_id_t: index | (generation%32)<<11.
// Only an index up to 2,047 fits it.
func (id UnitID) LegacyTag() uint16 {
	return id.Index() | uint16(id.Generation()%legacyGenerations)<<legacyIndexBits
}

// MatchesSCRTag tells if a 1.21 unit tag of this game's replay refers to the unit, with the downgrade's own mapping.
func (g *Game) MatchesSCRTag(id UnitID, tag uint32) bool {
	return id != 0 && downgrade.EngineUnitTag(g.prepared.Settings, g.unitPool(), tag) == g.engineTag(id)
}

func (g *Game) unitPool() uint32 {
	if g.st == nil {
		return bwgame.UnitLimit
	}
	return uint32(g.st.Game.Rules.ObjectLimits().Units)
}

func (g *Game) engineTag(id UnitID) uint16 {
	if g.unitPool() <= 1<<legacyIndexBits-1 {
		return id.LegacyTag()
	}
	return id.Index() | uint16(id.Generation()%wideTagGenerations)<<wideTagIndexBits
}

// UnitType is a units.dat ID.
type UnitType uint16

// UnitTypeNone is the type of no unit, for example KillerType when there is no killer.
const UnitTypeNone = UnitType(bwgame.UnitTypesNone)

func unitTypeOf(t *bwgame.UnitTypeT) UnitType {
	if t == nil {
		return UnitTypeNone
	}
	return UnitType(t.ID)
}

// Name is OpenBW's name of the type, for example "Terran Marine", or "None" for UnitTypeNone.
func (t UnitType) Name() string {
	if t == UnitTypeNone {
		return "None"
	}
	return tableName(int(t), unitTypeNames[:])
}

func tableName(i int, names []string) string {
	if i < len(names) && names[i] != "" {
		return names[i]
	}
	return strconv.Itoa(i)
}

// String is Name.
func (t UnitType) String() string { return t.Name() }

// Order is an orders.dat ID: what a unit is doing.
type Order uint8

// OrderNone is the order of a unit that has none, for example a removed unit.
const OrderNone = Order(bwgame.OrdersNone)

// Name is OpenBW's name of the order, for example "PlayerGuard", or "None" for OrderNone.
func (o Order) Name() string {
	if o == OrderNone {
		return "None"
	}
	return tableName(int(o), orderNames[:])
}

// String is Name.
func (o Order) String() string { return o.Name() }

// Research is a tech (techdata.dat ID) or an upgrade (upgrades.dat ID).
type Research struct {
	Upgrade bool
	ID      uint8
}

const noResearchID = 0xff

// NoResearch is the Research of no tech or upgrade, for example in a ProductionCancelled of a unit.
var NoResearch = Research{ID: noResearchID}

// Valid tells if r is a tech or an upgrade, not NoResearch.
func (r Research) Valid() bool { return r.ID != noResearchID }

func researchOf(r bwgame.Research) Research { return Research{Upgrade: r.Upgrade, ID: r.ID} }

// String is OpenBW's name of the tech or upgrade, for example "Stim Packs", or "None" for NoResearch.
func (r Research) String() string {
	if !r.Valid() {
		return "None"
	}
	if r.Upgrade {
		return tableName(int(r.ID), upgradeNames[:])
	}
	return tableName(int(r.ID), techNames[:])
}
