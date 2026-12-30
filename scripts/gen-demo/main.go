package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/lvnnew/alerthush/internal/snapshot"
)

func main() {
	snap := snapshot.GenerateDemo(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	out := filepath.Join("examples", "demo.json")
	if err := snap.Save(out); err != nil {
		panic(err)
	}
	fmt.Println("wrote", out)
}
