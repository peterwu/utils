package main

import (
	"os"

	"github.com/peterwu/utils/internal/llamactl"
)

func main() {
	os.Exit(llamactl.Main(os.Args[1:]))
}
