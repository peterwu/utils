package main

import (
	"os"

	"github.com/peterwu/utils/internal/vimcat"
)

func main() {
	os.Exit(vimcat.Main(os.Args[1:]))
}
