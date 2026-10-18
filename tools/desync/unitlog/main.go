package main

import (
	"cmp"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/downgrade"
	"github.com/marianogappa/openbw-go/scrrules"
)

func main() {
	data := flag.String("data", cmp.Or(os.Getenv("OPENBW_DATA"), "testdata/bwdata"), "game data directory")
	from := flag.Int("from", 0, "first frame to print")
	to := flag.Int("to", 0, "last frame to run")
	indexes := flag.String("idx", "", "comma-separated unit indexes (1-based, as in tags) to log")
	owner := flag.Int("owner", -1, "also log every unit of this owner")
	unitType := flag.Int("type", -1, "with -owner, only units of this type")
	verbose := flag.Bool("v", false, "print watched units every frame")
	resEvery := flag.Int("res", 0, "print minerals and gas every n frames")
	flag.Parse()

	watch := map[int]bool{}
	for s := range strings.SplitSeq(*indexes, ",") {
		if n, err := strconv.Atoi(s); err == nil {
			watch[n] = true
		}
	}
	global, err := bwgame.GlobalInitFromDirectory(*data)
	if err != nil {
		panic(err)
	}
	raw, err := os.ReadFile(flag.Arg(0))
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
	inWindow := func() bool { return int(st.CurrentFrame) >= *from && int(st.CurrentFrame) <= *to }
	watched := func(u *bwgame.Unit) bool {
		if watch[int(u.Index+1)] {
			return true
		}
		return *owner >= 0 && int(u.Owner) == *owner && (*unitType < 0 || int(u.UnitType.ID) == *unitType)
	}
	f.BeforeAction = func(owner, actionID int32, payload []byte) {
		if !inWindow() {
			return
		}
		line := fmt.Sprintf("f=%d CMD p%d act=%#x", st.CurrentFrame, owner, actionID)
		if (actionID == 0x09 || actionID == 0x0a || actionID == 0x0b) && len(payload) > 0 {
			for i := 0; i < int(payload[0]) && 2+2*i < len(payload); i++ {
				tag := uint16(payload[1+2*i]) | uint16(payload[2+2*i])<<8
				if u := f.UnitByID(bwgame.UnitID{RawValue: tag}); u == nil {
					line += fmt.Sprintf(" [%d:MISSING]", tag&0x7ff)
				} else {
					line += fmt.Sprintf(" [%d:p%d %v o=%v h=%v pos=%v]", tag&0x7ff, u.Owner, u.UnitType.ID, u.OrderType.ID, u.Sprite == nil || u.Sprite.Flags&0x20 != 0, u.Position)
				}
			}
		} else if (actionID == 0x14 || actionID == 0x15) && len(payload) >= 6 {
			x := int(payload[0]) | int(payload[1])<<8
			y := int(payload[2]) | int(payload[3])<<8
			tag := uint16(payload[4]) | uint16(payload[5])<<8
			line += fmt.Sprintf(" pos=(%d,%d) target=%d % x", x, y, tag&0x7ff, payload[6:])
		} else {
			line += fmt.Sprintf(" % x", payload[:min(len(payload), 12)])
		}
		fmt.Println(line)
	}
	f.OnActionFail = func(frame, owner, actionID int32) {
		if inWindow() {
			fmt.Printf("f=%d   FAIL p%d act=%#x err=%d\n", frame, owner, actionID, st.LastError)
		}
	}
	f.Hooks.OnUnitCreated = func(u *bwgame.Unit, _ bwgame.CreateSource, _ *bwgame.Unit) {
		if inWindow() {
			fmt.Printf("f=%d new idx=%d owner=%d type=%v pos=%v\n", st.CurrentFrame, u.Index+1, u.Owner, u.UnitType.ID, u.Position)
		}
	}
	f.Hooks.OnUnitDestroy = func(u *bwgame.Unit) {
		if inWindow() {
			fmt.Printf("f=%d del idx=%d owner=%d type=%v pos=%v\n", st.CurrentFrame, u.Index+1, u.Owner, u.UnitType.ID, u.Position)
		}
	}
	if err := f.LoadReplayData(loadable); err != nil {
		panic(err)
	}
	last := map[int]string{}
	log := func(u *bwgame.Unit, hidden bool) {
		if !watched(u) {
			return
		}
		target := 0
		if u.OrderTarget.Unit != nil {
			target = int(u.OrderTarget.Unit.Index + 1)
		}
		s := fmt.Sprintf("type=%v hidden=%v order=%v state=%d target=%d", u.UnitType.ID, hidden, u.OrderType.ID, u.OrderState, target)
		if *verbose && watch[int(u.Index+1)] && inWindow() {
			fmt.Printf("f=%d   v%d pos=%v ms=%v mf=%#x speed=%d heading=%d nextWp=%v nextMoveWp=%v order=%v sf=%#x\n", st.CurrentFrame, u.Index+1, u.Position, u.MovementState, u.MovementFlags, u.CurrentSpeed.RawValue, u.Heading.RawValue, u.NextTargetWaypoint, u.NextMovementWaypoint, u.OrderType.ID, u.StatusFlags)
		}
		if last[int(u.Index+1)] != s && inWindow() {
			fmt.Printf("f=%d   u%d %s pos=%v timer=%d mainTimer=%d moveTarget=%v\n", st.CurrentFrame, u.Index+1, s, u.Position, u.OrderProcessTimer, u.MainOrderTimer, u.MoveTarget.Pos)
		}
		last[int(u.Index+1)] = s
	}
	for !f.IsDone() && int(st.CurrentFrame) <= *to {
		if *resEvery > 0 && inWindow() && int(st.CurrentFrame)%*resEvery == 0 {
			fmt.Printf("f=%d RES min=%v gas=%v\n", st.CurrentFrame, st.CurrentMinerals[:4], st.CurrentGas[:4])
			rc := ""
			for i, c := range st.RandomCounts {
				if c != 0 {
					rc += fmt.Sprintf(" %d:%d", i, c)
				}
			}
			fmt.Printf("f=%d RNG total=%d%s\n", st.CurrentFrame, st.TotalRandomCounts, rc)
		}
		for u := range st.VisibleUnits.All() {
			log(u, false)
		}
		for u := range st.HiddenUnits.All() {
			log(u, true)
		}
		if err := f.NextFrame(); err != nil {
			panic(err)
		}
	}
}
