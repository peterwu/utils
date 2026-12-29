package main

import (
	"os"

	"github.com/peterwu/utils/internal/dotsync"
)

func main() {
	os.Exit(dotsync.Main(os.Args[1:]))
}
