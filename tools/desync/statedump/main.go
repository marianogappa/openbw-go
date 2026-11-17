package main

import (
	"cmp"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/scrrules"
)

func main() {
	data := flag.String("data", cmp.Or(os.Getenv("OPENBW_DATA"), "testdata/bwdata"), "game data directory")
	from := flag.Int("from", 0, "first frame")
	to := flag.Int("to", 6000, "last frame")
	step := flag.Int("step", 4, "frames between dumps")
	flag.Parse()
	global, err := bwgame.GlobalInitFromDirectory(*data)
	if err != nil {
		panic(err)
	}
	raw, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		panic(err)
	}
	prepared, rules, err := scrrules.Prepare(raw, true)
	if err != nil {
		panic(err)
	}
	st := bwgame.NewState(global, bwgame.NewGameState())
	st.Game.Rules = rules
	f := bwgame.NewReplayFunctions(st, &bwgame.ActionState{}, &bwgame.ReplayState{})
	if err := f.LoadReplayData(prepared.Loadable); err != nil {
		panic(err)
	}
	for !f.IsDone() && int(st.CurrentFrame) <= *to {
		fr := int(st.CurrentFrame)
		if fr >= *from && (fr-*from)%*step == 0 {
			var rows []string
			add := func(u *bwgame.Unit, hidden bool) {
				fl := 0
				if u.StatusFlags&bwgame.UnitStatusFlagCompleted != 0 {
					fl |= 1
				}
				if hidden {
					fl |= 2
				}
				rows = append(rows, fmt.Sprintf("%d,%d,%d,%d,%d", scrIndex(rules, u.Index), u.UnitType.ID, u.Position.X, u.Position.Y, fl))
			}
			for u := range st.VisibleUnits.All() {
				add(u, false)
			}
			for u := range st.HiddenUnits.All() {
				add(u, true)
			}
			sort.Strings(rows)
			fmt.Println(fr, strings.Join(rows, ";"))
		}
		if err := f.NextFrame(); err != nil {
			panic(err)
		}
	}
}

func scrIndex(rules bwgame.Rules, index uint) uint {
	if rules.ObjectLimits().Units < 3400 {
		return index + 1700
	}
	return index
}
