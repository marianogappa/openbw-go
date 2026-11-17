package main

import (
	"cmp"
	"flag"
	"fmt"
	"os"

	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/scrrules"
)

type dead struct {
	frame int32
	typ   bwgame.UnitTypes
	owner int32
}

func main() {
	data := flag.String("data", cmp.Or(os.Getenv("OPENBW_DATA"), "testdata/bwdata"), "game data directory")
	from := flag.Int("from", 0, "first frame to print")
	to := flag.Int("to", 0, "last frame to run")
	summary := flag.Bool("summary", false, "print per-type dead durations instead of events")
	watch := flag.Int("watch", 0, "print the sprite images of this dead unit index (1-based) every frame")
	tile := flag.String("tile", "", "x0,y0,x1,y1 tile rect: print creep flags of these tiles every 25 frames from -from")
	near := flag.String("near", "", "frame,x,y: list buildings within 700 px of x,y at that frame")
	pools := flag.Int("pools", 0, "print object pool usage every n frames")
	hex := flag.Bool("hex", false, "with -tile, print raw tile flags every frame")
	flag.Parse()
	var tr [4]int
	if *tile != "" {
		fmt.Sscanf(*tile, "%d,%d,%d,%d", &tr[0], &tr[1], &tr[2], &tr[3])
	}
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
	f.Hooks.OnUnitDamaged = func(u, source *bwgame.Unit, sourceOwner int32, damage bwgame.Fp8) {
		if int(u.Index+1) == *watch && int(st.CurrentFrame) >= *from {
			st2 := "nil"
			if source != nil {
				st2 = fmt.Sprintf("t%d", source.UnitType.ID)
			}
			fmt.Printf("f=%d dmg idx=%d hp=%v dmg=%v src=%s p%d\n", st.CurrentFrame, *watch, u.Hp, damage, st2, sourceOwner)
		}
	}
	f.Hooks.OnKillUnit = func(u *bwgame.Unit, kill bwgame.KillContext) {
		if int(u.Index+1) == *watch && int(st.CurrentFrame) >= *from {
			fmt.Printf("f=%d kill idx=%d %+v\n", st.CurrentFrame, *watch, kill)
		}
	}
	if err := f.LoadReplayData(prepared.Loadable); err != nil {
		panic(err)
	}
	inDead := map[*bwgame.Unit]dead{}
	durations := map[bwgame.UnitTypes]map[int32]int{}
	for !f.IsDone() && (*to == 0 || int(st.CurrentFrame) <= *to) {
		if err := f.NextFrame(); err != nil {
			panic(err)
		}
		if *tile != "" && int(st.CurrentFrame) >= *from && (st.CurrentFrame%25 == 0 || *hex) {
			line := fmt.Sprintf("f=%d creep recedeFree=%d:", st.CurrentFrame, st.CreepLife.FreeListSize)
			for y := tr[1]; y <= tr[3]; y++ {
				for x := tr[0]; x <= tr[2]; x++ {
					fl := st.Tiles[y*int(st.Game.MapTileWidth)+x].Flags
					c := "."
					if fl&0x40 != 0 {
						c = "C"
						if fl&0x1000 != 0 {
							c = "r"
						}
					}
					if *hex {
						c = fmt.Sprintf("%04x,", fl)
					}
					line += c
				}
				line += " "
			}
			fmt.Println(line)
		}
		if *near != "" {
			var nf, nx, ny int32
			fmt.Sscanf(*near, "%d,%d,%d", &nf, &nx, &ny)
			if st.CurrentFrame == nf {
				for p := 0; p < 8; p++ {
					fmt.Printf("alliances p%d %v race=%d ctl=%d\n", p, st.Alliances[p][:8], st.Players[p].Race, st.Players[p].Controller)
				}
				for p := range st.PlayerUnits {
					for u := range st.PlayerUnits[p].All() {
						if u.Sprite == nil {
							continue
						}
						dx, dy := u.Sprite.Position.X-nx, u.Sprite.Position.Y-ny
						if dx*dx+dy*dy < 700*700 && u.UnitType.ID >= 106 {
							fmt.Printf("near f=%d idx=%d p%d t%d pos=%v sf=%#x\n", nf, u.Index+1, u.Owner, u.UnitType.ID, u.Sprite.Position, u.StatusFlags)
						}
					}
				}
			}
		}
		if *pools > 0 && int(st.CurrentFrame)%*pools == 0 {
			sf := 0
			for range st.SpritesContainer.FreeList.All() {
				sf++
			}
			imf := 0
			for range st.ImagesContainer.FreeList.All() {
				imf++
			}
			uf := 0
			for range st.UnitsContainer.FreeList.All() {
				uf++
			}
			lim := st.Game.Rules.ObjectLimits()
			fmt.Printf("pools f=%d sprites=%d/%d images=%d/%d units=%d/%d orders=%d/%d bullets=%d/%d thingies=%d/%d\n", st.CurrentFrame,
				int(st.SpritesContainer.Size)-sf, lim.Sprites, int(st.ImagesContainer.Size)-imf, lim.Images, int(st.UnitsContainer.Size)-uf, lim.Units,
				st.ActiveOrdersSize, lim.Orders, st.ActiveBulletsSize, lim.Bullets, st.ActiveThingiesSize, lim.LoneSprites)
		}
		now := map[*bwgame.Unit]bool{}
		for u := range st.DeadUnits.All() {
			now[u] = true
			if int(u.Index+1) == *watch && u.Sprite != nil {
				line := fmt.Sprintf("f=%d idx=%d images:", st.CurrentFrame, *watch)
				for img := range u.Sprite.Images.All() {
					line += fmt.Sprintf(" [type=%d main=%v pc=%d wait=%d frame=%d]", img.ImageType.ID, img == u.Sprite.MainImage, img.IscriptState.ProgramCounter, img.IscriptState.Wait, img.FrameIndex)
				}
				fmt.Println(line)
			}
			if _, ok := inDead[u]; !ok {
				inDead[u] = dead{st.CurrentFrame, u.UnitType.ID, u.Owner}
			}
		}
		for u, d := range inDead {
			if now[u] {
				continue
			}
			delete(inDead, u)
			life := st.CurrentFrame - d.frame
			if durations[d.typ] == nil {
				durations[d.typ] = map[int32]int{}
			}
			durations[d.typ][life]++
			if !*summary && int(st.CurrentFrame) >= *from {
				fmt.Printf("f=%d free idx=%d owner=%d type=%d deadAt=%d life=%d\n", st.CurrentFrame, u.Index+1, d.owner, d.typ, d.frame, life)
			}
		}
	}
	if *summary {
		for t, m := range durations {
			fmt.Printf("type=%d %v\n", t, m)
		}
	}
}
