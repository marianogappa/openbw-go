package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/marianogappa/openbw-go/internal/pkware"
)

var cryptTable [0x500]uint32

func init() {
	seed := uint32(0x00100001)
	for i := range 0x100 {
		for j := 0; j < 5; j++ {
			idx := i + j*0x100
			seed = (seed*125 + 3) % 0x2AAAAB
			t1 := (seed & 0xFFFF) << 16
			seed = (seed*125 + 3) % 0x2AAAAB
			t2 := seed & 0xFFFF
			cryptTable[idx] = t1 | t2
		}
	}
}

func hash(s string, t uint32) uint32 {
	s1, s2 := uint32(0x7FED7FED), uint32(0xEEEEEEEE)
	for _, c := range strings.ToUpper(s) {
		v := cryptTable[t*0x100+uint32(c)]
		s1 = v ^ (s1 + s2)
		s2 = uint32(c) + s1 + s2 + (s2 << 5) + 3
	}
	return s1
}

func decrypt(data []byte, key uint32) {
	seed := uint32(0xEEEEEEEE)
	for i := 0; i+4 <= len(data); i += 4 {
		seed += cryptTable[0x400+(key&0xFF)]
		v := binary.LittleEndian.Uint32(data[i:]) ^ (key + seed)
		key = ((^key << 0x15) + 0x11111111) | (key >> 0x0B)
		seed = v + seed + (seed << 5) + 3
		binary.LittleEndian.PutUint32(data[i:], v)
	}
}

func main() {
	archive, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	sectorSize := 512 << binary.LittleEndian.Uint16(archive[14:])
	hashOff := binary.LittleEndian.Uint32(archive[16:])
	blockOff := binary.LittleEndian.Uint32(archive[20:])
	hashN := binary.LittleEndian.Uint32(archive[24:])
	blockN := binary.LittleEndian.Uint32(archive[28:])
	ht := append([]byte(nil), archive[hashOff:hashOff+hashN*16]...)
	decrypt(ht, hash("(hash table)", 3))
	bt := append([]byte(nil), archive[blockOff:blockOff+blockN*16]...)
	decrypt(bt, hash("(block table)", 3))
	for _, name := range os.Args[2:] {
		ha, hb := hash(name, 1), hash(name, 2)
		found := false
		for i := uint32(0); i < hashN; i++ {
			e := ht[i*16:]
			if binary.LittleEndian.Uint32(e) != ha || binary.LittleEndian.Uint32(e[4:]) != hb {
				continue
			}
			bi := binary.LittleEndian.Uint32(e[12:])
			b := bt[bi*16:]
			off := binary.LittleEndian.Uint32(b)
			csize := binary.LittleEndian.Uint32(b[4:])
			size := binary.LittleEndian.Uint32(b[8:])
			flags := binary.LittleEndian.Uint32(b[12:])
			data := append([]byte(nil), archive[off:off+csize]...)
			key := hash(path.Base(strings.ReplaceAll(name, "\\", "/")), 3)
			if flags&0x20000 != 0 {
				key = (key + off) ^ size
			}
			nsec := (int(size) + sectorSize - 1) / sectorSize
			table := data[:4*(nsec+1)]
			if flags&0x10000 != 0 {
				decrypt(table, key-1)
			}
			var full []byte
			for si := 0; si < nsec; si++ {
				a, z := binary.LittleEndian.Uint32(table[4*si:]), binary.LittleEndian.Uint32(table[4*si+4:])
				sec := append([]byte(nil), data[a:z]...)
				if flags&0x10000 != 0 {
					decrypt(sec, key+uint32(si))
				}
				want := min(sectorSize, int(size)-si*sectorSize)
				out := make([]byte, want)
				if len(sec) < want {
					if flags&0x100 != 0 {
						err = pkware.Decompress(sec, out)
					} else if sec[0] == 8 {
						err = pkware.Decompress(sec[1:], out)
					} else {
						err = fmt.Errorf("compression %#x flags %#x", sec[0], flags)
					}
					if err != nil {
						panic(err)
					}
				} else {
					copy(out, sec)
				}
				full = append(full, out...)
			}
			dst := os.Getenv("MPQ_OUT") + "/" + strings.ReplaceAll(name, "\\", "_")
			if err := os.WriteFile(dst, full, 0o644); err != nil {
				panic(err)
			}
			fmt.Println(name, len(full), "->", dst)
			found = true
			break
		}
		if !found {
			fmt.Println(name, "not found")
		}
	}
}
