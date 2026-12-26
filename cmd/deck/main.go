// Command deck is the program that serves the phone page and the editor.
package main

import (
	"fmt"
	"os"

	"deck/internal/brand"
)

func main() {
	fmt.Fprintf(os.Stderr, "%s %s: not assembled yet\n", brand.Name, brand.Version)
	os.Exit(1)
}
