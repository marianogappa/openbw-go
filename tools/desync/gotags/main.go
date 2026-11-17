package main

import (
	"cmp"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/scrrules"
)

const (
	actionSelect      = 0x09
	actionShiftSelect = 0x0a
)

type result struct {
	firstInconsistentFrame int32
	inconsistentCount      int
	endFrame               int32
	err                    error
}

type checker struct {
	funcs  *bwgame.ReplayFunctions
	result result
	// grace forgives a tag whose unit died at most this many frames before the command: the player
	// selected it before it died, and the command ran after the command latency.
	grace  int32
	deaths map[uint16]int32
}

func (c *checker) beforeAction(owner, actionID int32, payload []byte) {
	if actionID != actionSelect && actionID != actionShiftSelect || len(payload) == 0 {
		return
	}
	n := int(payload[0])
	if len(payload) < 1+2*n {
		return
	}
	bad := 0
	for i := range n {
		tag := uint16(payload[1+2*i]) | uint16(payload[2+2*i])<<8
		if c.tagIsInconsistent(tag, owner, n > 1) {
			bad++
		}
	}
	if bad == 0 {
		return
	}
	c.result.inconsistentCount++
	if c.result.firstInconsistentFrame == 0 {
		c.result.firstInconsistentFrame = c.funcs.State().CurrentFrame
	}
}

func (c *checker) tagIsInconsistent(tag uint16, owner int32, multi bool) bool {
	if c.funcs.UnitTagIndex(tag) == 0 {
		return false
	}
	u := c.funcs.UnitByTag(tag)
	if u == nil {
		return !c.diedWithinGrace(tag)
	}
	return multi && u.Owner != owner
}

func (c *checker) diedWithinGrace(tag uint16) bool {
	died, ok := c.deaths[tag]
	return ok && c.funcs.State().CurrentFrame-died <= c.grace
}

func (c *checker) unitDestroyed(u *bwgame.Unit) {
	tag := uint16(u.Index+1) | uint16(u.UnitIDGeneration%32)<<11
	if c.funcs.State().Game.Rules.WideUnitTags() {
		tag = uint16(u.Index+1) | uint16(u.UnitIDGeneration%bwgame.WideUnitTagGenerations)<<bwgame.WideUnitTagIndexBits
	}
	c.deaths[tag] = c.funcs.State().CurrentFrame
}

func check(global *bwgame.GlobalState, path string, useSCRRules bool, grace int) (res result) {
	defer func() {
		if r := recover(); r != nil {
			res.err = fmt.Errorf("%v", r)
		}
	}()
	data, err := os.ReadFile(path)
	if err != nil {
		return result{err: err}
	}
	prepared, rules, err := scrrules.Prepare(data, useSCRRules)
	if err != nil {
		return result{err: err}
	}
	st := bwgame.NewState(global, bwgame.NewGameState())
	if useSCRRules {
		st.Game.Rules = rules
	}
	c := &checker{funcs: bwgame.NewReplayFunctions(st, &bwgame.ActionState{}, &bwgame.ReplayState{})}
	c.funcs.BeforeAction = c.beforeAction
	if grace > 0 {
		c.grace = int32(grace)
		c.deaths = map[uint16]int32{}
		c.funcs.Hooks.OnUnitDestroy = c.unitDestroyed
	}
	if err := c.funcs.LoadReplayData(prepared.Loadable); err != nil {
		c.result.err = err
		return c.result
	}
	for !c.funcs.IsDone() {
		if err := c.funcs.NextFrame(); err != nil {
			c.result.err = err
			break
		}
	}
	c.result.endFrame = st.CurrentFrame
	return c.result
}

func main() {
	data := flag.String("data", cmp.Or(os.Getenv("OPENBW_DATA"), "testdata/bwdata"), "game data directory")
	useSCRRules := flag.Bool("scr-rules", false, "run the engine with the replay's SC:R rules")
	grace := flag.Int("grace", 0, "forgive tags of units that died at most this many frames before the command (command latency)")
	workers := flag.Int("workers", runtime.NumCPU(), "replays checked in parallel")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: gotags [-data dir] [-scr-rules] [-grace frames] [-workers n] replay.rep...")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	paths := flag.Args()
	lines := make([]string, len(paths))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range *workers {
		wg.Add(1)
		global, err := bwgame.GlobalInitFromDirectory(*data)
		if err != nil {
			fmt.Fprintln(os.Stderr, "gotags:", err)
			os.Exit(1)
		}
		go func() {
			defer wg.Done()
			for i := range jobs {
				lines[i] = formatResult(paths[i], check(global, paths[i], *useSCRRules, *grace))
			}
		}()
	}
	for i := range paths {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	for _, line := range lines {
		fmt.Println(line)
	}
}

func formatResult(path string, r result) string {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if r.err != nil {
		return fmt.Sprintf("%s error %d %v", name, r.endFrame, r.err)
	}
	return fmt.Sprintf("%s %d count=%d %d", name, r.firstInconsistentFrame, r.inconsistentCount, r.endFrame)
}
