package httpd

import (
	"fmt"
	"strings"
)

// quietZone is the white margin around a code, in modules.
const quietZone = 4

// qrSVG draws the dark modules of matrix as one line of SVG, one unit each, on a
// white square with a quiet zone.
func qrSVG(matrix [][]bool) string {
	size := len(matrix) + 2*quietZone
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, size, size)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, size, size)
	for y, row := range matrix {
		for x, dark := range row {
			if dark {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quietZone, y+quietZone)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}
