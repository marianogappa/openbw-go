package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"strconv"

	"github.com/marianogappa/openbw-go/downgrade"
)

func main() {
	data, _ := os.ReadFile(os.Args[1])
	raw, _, err := downgrade.PrepareForOpenBW(data)
	if err != nil {
		panic(err)
	}
	rep, err := downgrade.ReadUncompressedLegacy(raw)
	if err != nil {
		panic(err)
	}
	tx0, _ := strconv.Atoi(os.Args[2])
	ty0, _ := strconv.Atoi(os.Args[3])
	tx1, _ := strconv.Atoi(os.Args[4])
	ty1, _ := strconv.Atoi(os.Args[5])
	chk := rep.MapData
	var mtxm []byte
	width := 0
	for pos := 0; pos+8 <= len(chk); {
		name := string(chk[pos : pos+4])
		size := int(int32(binary.LittleEndian.Uint32(chk[pos+4:])))
		if name == "MTXM" {
			mtxm = chk[pos+8 : pos+8+size]
		}
		if name == "DIM " {
			width = int(binary.LittleEndian.Uint16(chk[pos+8:]))
		}
		pos += 8 + size
	}
	for ty := ty0; ty <= ty1; ty++ {
		for tx := tx0; tx <= tx1; tx++ {
			v := binary.LittleEndian.Uint16(mtxm[2*(ty*width+tx):])
			fmt.Printf("%4d/%-2d ", v>>4, v&15)
		}
		fmt.Println()
	}
}
