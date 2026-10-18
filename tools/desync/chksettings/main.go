package main

import (
	"encoding/binary"
	"fmt"
	"os"

	"github.com/marianogappa/openbw-go/downgrade"
)

func main() {
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	raw, _, err := downgrade.PrepareForOpenBW(data)
	if err != nil {
		panic(err)
	}
	rep, err := downgrade.ReadUncompressedLegacy(raw)
	if err != nil {
		panic(err)
	}
	chk := rep.MapData
	for pos := 0; pos+8 <= len(chk); {
		name := string(chk[pos : pos+4])
		size := int(int32(binary.LittleEndian.Uint32(chk[pos+4:])))
		body := chk[pos+8 : pos+8+size]
		switch name {
		case "UNIx", "UNIS":
			weapons := 130
			if name == "UNIS" {
				weapons = 100
			}
			_ = weapons
			off := 0
			def := body[off : off+228]
			off += 228
			hp := body[off:]
			sh := body[off+912:]
			ar := body[off+912+456:]
			bt := body[off+912+456+228:]
			mc := body[off+912+456+228+456:]
			gc := body[off+912+456+228+456*2:]
			for i := range 228 {
				if def[i] == 0 {
					fmt.Printf("%s unit %d hp=%d shields=%d armor=%d build=%d min=%d gas=%d\n", name, i,
						binary.LittleEndian.Uint32(hp[4*i:]), binary.LittleEndian.Uint16(sh[2*i:]), ar[i],
						binary.LittleEndian.Uint16(bt[2*i:]), binary.LittleEndian.Uint16(mc[2*i:]), binary.LittleEndian.Uint16(gc[2*i:]))
				}
			}
		case "UPGx", "TECx", "UPGS", "TECS":
			n := map[string]int{"UPGx": 61, "UPGS": 46, "TECx": 44, "TECS": 24}[name]
			for i := range n {
				if body[i] == 0 {
					fmt.Printf("%s %d non-default\n", name, i)
				}
			}
		}
		pos += 8 + size
	}
}
