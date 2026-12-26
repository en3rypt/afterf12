// Command brandinfo prints the product names as shell assignments.
package main

import (
	"fmt"

	"deck/internal/brand"
)

func main() {
	fmt.Printf("NAME='%s'\n", brand.Name)
	fmt.Printf("ID='%s'\n", brand.ID)
	fmt.Printf("BUNDLE_ID='%s'\n", brand.BundleID)
	fmt.Printf("LAUNCH_AGENT='%s'\n", brand.LaunchAgent)
	fmt.Printf("VERSION='%s'\n", brand.Version)
}
