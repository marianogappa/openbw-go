package bwgame

import "testing"

func TestWalkableBeaconsLetGroundUnitsThrough(t *testing.T) {
	global := testGlobalState(t)
	for _, walkable := range []bool{false, true} {
		game := NewGameState()
		game.Rules.WalkableBeacons = walkable
		game.MapTileWidth, game.MapTileHeight = 64, 64
		game.MapWidth, game.MapHeight = 64*32, 64*32
		f := NewGameLoadFunctions(NewState(global, game))
		f.reset()
		scv := f.createUnitByID(UnitTypesTerranSCV, Xy{X: 256, Y: 256}, 0)
		beacon := f.createUnitByID(UnitTypesSpecialTerranBeacon, Xy{X: 512, Y: 512}, 11)
		geyser := f.createUnitByID(UnitTypesResourceVespeneGeyser, Xy{X: 1024, Y: 1024}, 11)
		if got := f.unitCanCollideWith(scv, beacon); got == walkable {
			t.Errorf("walkable=%v: SCV collides with the beacon: %v", walkable, got)
		}
		if !f.unitCanCollideWith(scv, geyser) {
			t.Errorf("walkable=%v: SCV passes through a geyser", walkable)
		}
	}
}
