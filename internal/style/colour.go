package style

import (
	"fmt"
	"math"
)

// A colour is the red, green and blue of sRGB, 0 to 255. One that is laid over
// another is not whole until it is measured or written.
type colour [3]float64

var (
	white = colour{255, 255, 255}
	black = colour{}
)

// linear is every whole value of a channel, made linear.
var linear = func() (t [256]float64) {
	for i := range t {
		v := float64(i) / 255
		if v <= 0.04045 {
			t[i] = v / 12.92
		} else {
			t[i] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
	return t
}()

func encode(x float64) float64 {
	x = min(max(x, 0), 1)
	if x <= 0.0031308 {
		return 12.92 * x
	}
	return 1.055*math.Pow(x, 1/2.4) - 0.055
}

// fromOklab gives the linear sRGB of a colour of OKLCH, which may lie outside.
func fromOklab(L, C, h float64) [3]float64 {
	sin, cos := math.Sincos(h * math.Pi / 180)
	a, b := C*cos, C*sin
	cube := func(v float64) float64 { return v * v * v }
	l := cube(L + 0.3963377774*a + 0.2158037573*b)
	m := cube(L - 0.1055613458*a - 0.0638541728*b)
	s := cube(L - 0.0894841775*a - 1.2914855480*b)
	return [3]float64{
		4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.7076147010*s,
	}
}

// oklch gives the colour in whole values. A chroma that sRGB does not have is
// cut until it does: lightness and hue stay.
func oklch(L, C, h float64) colour {
	inside := func(C float64) bool {
		for _, v := range fromOklab(L, C, h) {
			if v < -1e-4 || v > 1+1e-4 {
				return false
			}
		}
		return true
	}
	if !inside(C) {
		lo, hi := 0.0, C
		for range 20 {
			if mid := (lo + hi) / 2; inside(mid) {
				lo = mid
			} else {
				hi = mid
			}
		}
		C = lo
	}
	var out colour
	for i, v := range fromOklab(L, C, h) {
		out[i] = math.RoundToEven(255 * encode(v))
	}
	return out
}

func (c colour) luminance() float64 {
	at := func(v float64) float64 { return linear[int(math.RoundToEven(v))] }
	return 0.2126*at(c[0]) + 0.7152*at(c[1]) + 0.0722*at(c[2])
}

// ratio is the contrast of two colours, 1 to 21.
func ratio(a, b colour) float64 {
	x, y := a.luminance(), b.luminance()
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

// least is the lowest contrast of c against any of backs.
func least(c colour, backs []colour) float64 {
	low := math.Inf(1)
	for _, b := range backs {
		low = min(low, ratio(c, b))
	}
	return low
}

// over lays c with the strength a on b.
func over(c colour, a float64, b colour) colour {
	var out colour
	for i := range out {
		out[i] = c[i]*a + b[i]*(1-a)
	}
	return out
}

func (c colour) channel(i int) int { return int(math.RoundToEven(c[i])) }

func (c colour) hex() string {
	return fmt.Sprintf("#%02x%02x%02x", c.channel(0), c.channel(1), c.channel(2))
}

// warm reports whether the hue is one that could be taken for orange.
func warm(h int) bool { return h >= 15 && h <= 115 }
