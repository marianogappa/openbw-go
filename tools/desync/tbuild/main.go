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
	to := flag.Int("to", 8000, "last frame")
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
		f.Hooks.OnUnitCreated = func(u *bwgame.Unit, _ bwgame.CreateSource, _ *bwgame.Unit) {
			if st.CurrentFrame > 0 && u.Owner < 8 && st.Players[u.Owner].Race == 1 && u.UnitType.Flags&1 != 0 {
				ps := u.UnitType.PlacementSize
				fmt.Printf("%s f=%d p%d type=%v pos=%v from=(%d,%d) to=(%d,%d)\n", filepath.Base(path), st.CurrentFrame, u.Owner, u.UnitType.ID, u.Position, u.Position.X-ps.X/2, u.Position.Y-ps.Y/2, u.Position.X+ps.X/2, u.Position.Y+ps.Y/2)
			}
		}
		if err := f.LoadReplayData(loadable); err != nil {
			panic(err)
		}
		for !f.IsDone() && int(st.CurrentFrame) <= *to {
			if err := f.NextFrame(); err != nil {
				panic(err)
			}
		}
	}
}
