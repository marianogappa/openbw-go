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
	slack := flag.Int("slack", 8, "pixels allowed beyond the target's selection box")
	all := flag.Bool("all", false, "print every unit-targeted click")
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
		name := filepath.Base(path)
		f.BeforeAction = func(owner, actionID int32, payload []byte) {
			if (actionID != 0x14 && actionID != 0x15) || len(payload) < 6 {
				return
			}
			x := int32(payload[0]) | int32(payload[1])<<8
			y := int32(payload[2]) | int32(payload[3])<<8
			tag := uint16(payload[4]) | uint16(payload[5])<<8
			if tag == 0 {
				return
			}
			u := f.UnitByID(bwgame.UnitID{RawValue: tag})
			if u == nil {
				fmt.Printf("%s f=%d p%d click (%d,%d) target %d MISSING\n", name, st.CurrentFrame, owner, x, y, tag&0x7ff)
				return
			}
			d := u.UnitType.Dimensions
			dx := max(u.Position.X-d.From.X-x, x-(u.Position.X+d.To.X), 0)
			dy := max(u.Position.Y-d.From.Y-y, y-(u.Position.Y+d.To.Y), 0)
			if *all || dx > int32(*slack) || dy > int32(*slack) {
				extra := ""
				if u.OrderTarget.Unit != nil {
					extra = fmt.Sprintf(" building=t%v@%v", u.OrderTarget.Unit.UnitType.ID, u.OrderTarget.Unit.Position)
				}
				fmt.Printf("%s f=%d p%d click (%d,%d) target u%d p%d t%v at %v off=(%d,%d) order=%v%s\n", name, st.CurrentFrame, owner, x, y, u.Index+1, u.Owner, u.UnitType.ID, u.Position, dx, dy, u.OrderType.ID, extra)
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
