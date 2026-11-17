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

type tracked struct {
	refinery  *bwgame.Unit
	builder   *bwgame.Unit
	start     int32
	completed int32
	path      map[int32]bwgame.Xy
	orders    map[int32]string
}

func main() {
	data := flag.String("data", cmp.Or(os.Getenv("OPENBW_DATA"), "testdata/bwdata"), "game data directory")
	to := flag.Int("to", 5000, "last frame")
	minX := flag.Int("minx", 3700, "only refineries with x >= minx")
	after := flag.Int("after", 200, "frames after completion to keep watching")
	trace := flag.Bool("trace", false, "print the builder every frame")
	flag.Parse()
	global, err := bwgame.GlobalInitFromDirectory(*data)
	if err != nil {
		panic(err)
	}
	for _, path := range flag.Args() {
		run(global, path, int32(*to), int32(*minX), int32(*after), *trace)
	}
}

func run(global *bwgame.GlobalState, path string, to, minX, after int32, trace bool) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(filepath.Base(path), "error", r)
		}
	}()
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
	if len(name) > 11 {
		name = name[:11]
	}
	var refs []*tracked
	active := func(t *tracked) bool {
		return t.completed == 0 || st.CurrentFrame <= t.completed+after
	}
	f.Hooks.OnUnitMorphed = func(u *bwgame.Unit, _ *bwgame.UnitTypeT) {
		if u.UnitType.ID == 110 && u.Position.X >= minX && len(refs) < 2 {
			refs = append(refs, &tracked{refinery: u, start: st.CurrentFrame, path: map[int32]bwgame.Xy{}, orders: map[int32]string{}})
			fmt.Printf("%s f=%d refinery idx=%d p%d at %v\n", name, st.CurrentFrame, u.Index+1, u.Owner, u.Position)
		}
	}
	f.Hooks.OnUnitCompleted = func(u *bwgame.Unit) {
		for _, t := range refs {
			if t.refinery == u && t.completed == 0 {
				t.completed = st.CurrentFrame
				bp := bwgame.Xy{}
				if t.builder != nil {
					bp = t.builder.Position
				}
				fmt.Printf("%s f=%d refinery idx=%d completed builder=%d at %v speckframes=%d\n", name, st.CurrentFrame, u.Index+1, idx(t.builder), bp, t.path[1].X)
			}
		}
	}
	f.BeforeAction = func(owner, actionID int32, payload []byte) {
		for _, t := range refs {
			if !active(t) || t.builder == nil {
				continue
			}
			if (actionID == 0x14 || actionID == 0x15) && len(payload) >= 6 {
				x := int32(payload[0]) | int32(payload[1])<<8
				y := int32(payload[2]) | int32(payload[3])<<8
				tag := uint16(payload[4]) | uint16(payload[5])<<8
				ti := int32(tag & 0x7ff)
				if ti == int32(t.builder.Index)+1 || ti == int32(t.refinery.Index)+1 || (abs(x-t.refinery.Position.X) < 80 && abs(y-t.refinery.Position.Y) < 60) {
					fmt.Printf("%s f=%d p%d click (%d,%d) target=%d builder=%d at %v order=%v hidden=%v\n", name, st.CurrentFrame, owner, x, y, ti, idx(t.builder), t.builder.Position, t.builder.OrderType.ID, t.builder.Sprite.Flags&0x20 != 0)
				}
			}
			if (actionID == 0x09 || actionID == 0x0a) && len(payload) > 0 {
				n := int(payload[0])
				for i := 0; i < n && 2+2*i < len(payload); i++ {
					tag := uint16(payload[1+2*i]) | uint16(payload[2+2*i])<<8
					if int32(tag&0x7ff) == int32(t.builder.Index)+1 {
						fmt.Printf("%s f=%d p%d select n=%d incl builder=%d at %v order=%v hidden=%v\n", name, st.CurrentFrame, owner, n, idx(t.builder), t.builder.Position, t.builder.OrderType.ID, t.builder.Sprite.Flags&0x20 != 0)
					}
				}
			}
		}
	}
	if err := f.LoadReplayData(loadable); err != nil {
		panic(err)
	}
	for !f.IsDone() && st.CurrentFrame <= to {
		for _, t := range refs {
			if t.builder == nil && t.completed == 0 {
				for u := range st.VisibleUnits.All() {
					if u.UnitType.ID == 7 && u.OrderTarget.Unit == t.refinery && u.OrderType.ID == 33 {
						t.builder = u
					}
				}
			}
			if t.builder != nil && t.completed == 0 {
				b := t.builder
				sx, sy := int32(3784), int32(3648)
				if t.refinery.Position.Y < 1000 {
					sy = 64
				}
				if b.Position.X+11 >= sx && b.Position.X-11 <= sx+15 && b.Position.Y+11 >= sy && b.Position.Y-11 <= sy+15 {
					if t.path[0] == (bwgame.Xy{}) {
						fmt.Printf("%s f=%d SPECK first contact builder=%d at %v order=%v st=%d\n", name, st.CurrentFrame, idx(b), b.Position, b.OrderType.ID, b.OrderState)
					}
					t.path[0] = b.Position
					t.path[1] = bwgame.Xy{X: t.path[1].X + 1}
				}
			}
			if t.builder != nil && active(t) && trace {
				b := t.builder
				fmt.Printf("%s f=%d   b%d pos=%v order=%v st=%d mt=%v sf=%#x\n", name, st.CurrentFrame, b.Index+1, b.Position, b.OrderType.ID, b.OrderState, b.MoveTarget.Pos, b.StatusFlags)
			}
		}
		if err := f.NextFrame(); err != nil {
			panic(err)
		}
	}
}

func idx(u *bwgame.Unit) int32 {
	if u == nil {
		return 0
	}
	return int32(u.Index) + 1
}

func abs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
