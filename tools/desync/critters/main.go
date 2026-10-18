package main

import (
	"cmp"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/downgrade"
	"github.com/marianogappa/openbw-go/scrrules"
)

func main() {
	data := flag.String("data", cmp.Or(os.Getenv("OPENBW_DATA"), "testdata/bwdata"), "game data directory")
	to := flag.Int("to", 12000, "last frame")
	radius := flag.Int("r", 40, "contact radius")
	flag.Parse()
	global, err := bwgame.GlobalInitFromDirectory(*data)
	if err != nil {
		panic(err)
	}
	for _, path := range flag.Args() {
		raw, err := os.ReadFile(path)
		if err != nil {
			panic(err)
		}
		loadable, settings, err := downgrade.PrepareForOpenBW(raw)
		if err != nil {
			panic(err)
		}
		st := bwgame.NewState(global, bwgame.NewGameState())
		st.Game.Rules = scrrules.FromSettings(settings)
		f := bwgame.NewReplayFunctions(st, &bwgame.ActionState{}, &bwgame.ReplayState{})
		if err := f.LoadReplayData(loadable); err != nil {
			panic(err)
		}
		seen := map[[2]int]bool{}
		for !f.IsDone() && int(st.CurrentFrame) <= *to {
			var critters []*bwgame.Unit
			for u := range st.VisibleUnits.All() {
				if u.UnitType.ID >= 89 && u.UnitType.ID <= 96 {
					critters = append(critters, u)
				}
			}
			for u := range st.VisibleUnits.All() {
				if u.Owner >= 8 {
					continue
				}
				for _, c := range critters {
					dx, dy := int(u.Position.X-c.Position.X), int(u.Position.Y-c.Position.Y)
					if dx*dx+dy*dy <= *radius**radius {
						k := [2]int{int(u.Index), int(c.Index)}
						if !seen[k] {
							seen[k] = true
							fmt.Printf("%s f=%d p%d race=%d u%d type=%v near critter u%d at %v\n", filepath.Base(path), st.CurrentFrame, u.Owner, st.Players[u.Owner].Race, u.Index+1, u.UnitType.ID, c.Index+1, c.Position)
						}
					}
				}
			}
			if err := f.NextFrame(); err != nil {
				panic(err)
			}
		}
	}
}
