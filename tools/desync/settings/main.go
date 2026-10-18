package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/marianogappa/openbw-go/downgrade"
)

func main() {
	for _, path := range os.Args[1:] {
		raw, err := os.ReadFile(path)
		if err != nil {
			panic(err)
		}
		s, err := downgrade.ReadSCRSettings(raw)
		if err != nil {
			fmt.Println(filepath.Base(path), "error", err)
			continue
		}
		gc := "none"
		if s.GameConfig != nil {
			gc = fmt.Sprintf("%+v", *s.GameConfig)
		}
		fmt.Printf("%s limits=%+v bfix=% x gcfg=%s\n", filepath.Base(path), s.Limits, s.BugFixes, gc)
	}
}
