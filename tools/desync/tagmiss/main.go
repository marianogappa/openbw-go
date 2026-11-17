// Command tagmiss prints each selected tag that fails the tag test, with the unit the engine has in that slot.
package main

import (
	"cmp"
	"flag"
	"fmt"
	"os"

	openbw "github.com/marianogappa/openbw-go"
	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/scrrules"
)

func main() {
	data := flag.String("data", cmp.Or(os.Getenv("OPENBW_DATA"), "testdata/bwdata"), "game data directory")
	from := flag.Int("from", 0, "first frame to print")
	limit := flag.Int("n", 40, "misses to print")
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
	printed := 0
	f.BeforeAction = func(owner, actionID int32, payload []byte) {
		if actionID != 0x09 && actionID != 0x0a || len(payload) == 0 || int(st.CurrentFrame) < *from || printed >= *limit {
			return
		}
		n := int(payload[0])
		for i := range n {
			if len(payload) < 3+2*i {
				return
			}
			tag := uint16(payload[1+2*i]) | uint16(payload[2+2*i])<<8
			if f.UnitTagIndex(tag) == 0 {
				continue
			}
			u := f.UnitByTag(tag)
			if u != nil && (n == 1 || u.Owner == owner) {
				continue
			}
			printed++
			index := f.UnitTagIndex(tag)
			slot := st.UnitsContainer.TryGet(index - 1)
			desc := "empty slot"
			if slot != nil && slot.UnitType != nil && slot.OrderType != nil {
				desc = fmt.Sprintf("slot has p%d %s gen=%d pos=%v order=%d", slot.Owner, openbw.UnitType(slot.UnitType.ID).Name(), slot.UnitIDGeneration%32, slot.Position, slot.OrderType.ID)
			}
			if slot != nil && (slot.UnitType == nil || slot.OrderType == nil) {
				desc = fmt.Sprintf("slot has dead unit gen=%d", slot.UnitIDGeneration%32)
			}
			fmt.Printf("f=%d p%d sel%d idx=%d gen=%d: %s\n", st.CurrentFrame, owner, n, index, tagGeneration(rules, tag), desc)
		}
	}
	if err := f.LoadReplayData(prepared.Loadable); err != nil {
		panic(err)
	}
	for !f.IsDone() && printed < *limit {
		if err := f.NextFrame(); err != nil {
			panic(err)
		}
	}
}

func tagGeneration(rules bwgame.Rules, tag uint16) uint16 {
	if rules.WideUnitTags() {
		return tag >> bwgame.WideUnitTagIndexBits
	}
	return tag >> 11
}
