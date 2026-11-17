package main

import (
	"cmp"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/scrrules"
)

type life struct {
	gen          int
	owner        int32
	typ          bwgame.UnitTypes
	alloc, death int32
	free         int32
}

func main() {
	data := flag.String("data", cmp.Or(os.Getenv("OPENBW_DATA"), "testdata/bwdata"), "game data directory")
	from := flag.Int("from", 0, "first frame to print")
	limit := flag.Int("n", 20, "misses to print")
	grace := flag.Int("grace", 12, "skip tags of units that died at most this many frames before")
	to := flag.Int("to", 0, "with -idx, last frame")
	watchIdx := flag.String("idx", "", "comma-separated indexes: print every selection of them (consistent or not) from -from to -to")
	flag.Bool("foreign", false, "also report commands given to a single selected unit of another player")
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
	hist := map[uint][]*life{}
	cur := map[*bwgame.Unit]*life{}
	f.Hooks.OnUnitCreated = func(u *bwgame.Unit, _ bwgame.CreateSource, _ *bwgame.Unit) {
		l := &life{gen: int(u.UnitIDGeneration), owner: u.Owner, typ: u.UnitType.ID, alloc: st.CurrentFrame, death: -1, free: -1}
		hist[u.Index] = append(hist[u.Index], l)
		cur[u] = l
	}
	f.Hooks.OnUnitDestroy = func(u *bwgame.Unit) {
		if l := cur[u]; l != nil {
			l.death = st.CurrentFrame
			l.typ = u.UnitType.ID
			l.owner = u.Owner
		}
	}
	printed := 0
	foreign := flag.Lookup("foreign").Value.(flag.Getter).Get().(bool)
	lastSingle := map[int32]uint16{}
	f.BeforeAction = func(owner, actionID int32, payload []byte) {
		if foreign {
			if actionID == 0x09 && len(payload) >= 3 && payload[0] == 1 {
				lastSingle[owner] = uint16(payload[1]) | uint16(payload[2])<<8
			} else if actionID == 0x09 || actionID == 0x0a || actionID == 0x0b || actionID == 0x13 {
				delete(lastSingle, owner)
			}
			switch actionID {
			case 0x14, 0x15, 0x1f, 0x23, 0x35, 0x0c:
				tag, ok := lastSingle[owner]
				if !ok || int(st.CurrentFrame) < *from || printed >= *limit {
					break
				}
				if u := f.UnitByTag(tag); u != nil && u.Owner != owner {
					printed++
					index := f.UnitTagIndex(tag)
					var parts []string
					h := hist[index-1]
					for _, l := range h[max(0, len(h)-3):] {
						parts = append(parts, fmt.Sprintf("g%d p%d t%d a%d d%d f%d", l.gen, l.owner, l.typ, l.alloc, l.death, l.free))
					}
					fmt.Printf("FOREIGN f=%d p%d act=%#x idx=%d has p%d t%d | %s\n", st.CurrentFrame, owner, actionID, index, u.Owner, u.UnitType.ID, strings.Join(parts, " ; "))
				}
			}
		}
		if actionID != 0x09 && actionID != 0x0a || len(payload) == 0 || int(st.CurrentFrame) < *from || printed >= *limit {
			return
		}
		n := int(payload[0])
		for i := range n {
			if len(payload) < 3+2*i {
				return
			}
			tag := uint16(payload[1+2*i]) | uint16(payload[2+2*i])<<8
			index := f.UnitTagIndex(tag)
			if index == 0 {
				continue
			}
			u := f.UnitByTag(tag)
			watched := strings.Contains(","+*watchIdx+",", fmt.Sprintf(",%d,", index))
			if watched && int(st.CurrentFrame) <= *to {
				desc := "dead/stale"
				if u != nil {
					desc = fmt.Sprintf("ok p%d t%d", u.Owner, u.UnitType.ID)
				}
				fmt.Printf("WATCH f=%d p%d sel%d idx=%d tag=%#x %s\n", st.CurrentFrame, owner, n, index, tag, desc)
				continue
			}
			if *watchIdx != "" || u != nil && (n == 1 || u.Owner == owner) {
				continue
			}
			tgen := int(tag >> 11)
			mod := 32
			if rules.WideUnitTags() {
				tgen = int(tag >> bwgame.WideUnitTagIndexBits)
				mod = bwgame.WideUnitTagGenerations
			}
			h := hist[index-1]
			if u == nil && len(h) > 0 {
				last := h[len(h)-1]
				if last.gen%mod == tgen && last.death >= 0 && st.CurrentFrame-last.death <= int32(*grace) {
					continue
				}
			}
			printed++
			var parts []string
			for _, l := range h[max(0, len(h)-3):] {
				parts = append(parts, fmt.Sprintf("g%d p%d t%d a%d d%d f%d", l.gen%mod, l.owner, l.typ, l.alloc, l.death, l.free))
			}
			fmt.Printf("f=%d p%d sel%d idx=%d tgen=%d alive=%v | %s\n", st.CurrentFrame, owner, n, index, tgen, u != nil, strings.Join(parts, " ; "))
		}
	}
	if err := f.LoadReplayData(prepared.Loadable); err != nil {
		panic(err)
	}
	for !f.IsDone() && printed < *limit && (*to == 0 || int(st.CurrentFrame) <= *to) {
		if err := f.NextFrame(); err != nil {
			panic(err)
		}
		dead := map[*bwgame.Unit]bool{}
		for d := range st.DeadUnits.All() {
			dead[d] = true
		}
		for u, l := range cur {
			if l.death >= 0 && !dead[u] {
				l.free = st.CurrentFrame
				delete(cur, u)
			}
		}
	}
}
