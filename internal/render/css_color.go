package render

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// cssColor is an sRGB color with straight alpha. current marks the CSS
// currentColor keyword, which is resolved against the computed color of the
// element before it is used for backgrounds and borders.
type cssColor struct {
	R, G, B, A uint8
	current    bool
}

func (c cssColor) opaque() bool { return !c.current && c.A == 255 }

func (c cssColor) hex() string {
	if c.current {
		return "currentcolor"
	}
	if c.A == 255 {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02x%02x%02x%02x", c.R, c.G, c.B, c.A)
}

func (c cssColor) over(bg cssColor) cssColor {
	if c.current {
		return c
	}
	if c.A == 255 {
		return c
	}
	a := float32(c.A) / 255
	mix := func(fg, bg uint8) uint8 {
		return uint8(float32(fg)*a + float32(bg)*(1-a) + 0.5)
	}
	return cssColor{R: mix(c.R, bg.R), G: mix(c.G, bg.G), B: mix(c.B, bg.B), A: 255}
}

// wcagLuminance returns the relative luminance of an opaque sRGB color.
func wcagLuminance(c cssColor) float64 {
	lin := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

// wcagContrastRatio returns the WCAG 2.x contrast ratio between fg and bg.
// Semi-transparent colors are composited over bg first.
func wcagContrastRatio(fg, bg cssColor) float64 {
	if bg.A < 255 {
		bg = bg.over(cssColor{0, 0, 0, 255, false})
	}
	fg = fg.over(bg)
	l1, l2 := wcagLuminance(fg), wcagLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

// readerThemeBackground returns the default page background for a reader
// theme, matching ui.readerPageColors. Unknown/auto themes use light paper.
func readerThemeBackground(theme string) cssColor {
	switch theme {
	case "dark":
		return cssColor{0x14, 0x14, 0x16, 255, false}
	case "light":
		return cssColor{0xfc, 0xfc, 0xfb, 255, false}
	case "sepia":
		return cssColor{0xf7, 0xf1, 0xe3, 255, false}
	case "eink":
		return cssColor{0xff, 0xff, 0xff, 255, false}
	default:
		return cssColor{0xfc, 0xfc, 0xfb, 255, false}
	}
}

// readerThemeForeground returns the default page ink for a reader theme,
// matching ui.readerPageColors. Unknown/auto themes use light paper ink.
func readerThemeForeground(theme string) cssColor {
	switch theme {
	case "dark":
		return cssColor{0xdc, 0xdc, 0xe0, 255, false}
	case "light":
		return cssColor{0x1d, 0x1d, 0x1f, 255, false}
	case "sepia":
		return cssColor{0x3d, 0x32, 0x26, 255, false}
	case "eink":
		return cssColor{0x00, 0x00, 0x00, 255, false}
	default:
		return cssColor{0x1d, 0x1d, 0x1f, 255, false}
	}
}

func parseCSSColor(s string) (cssColor, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return cssColor{}, false
	}
	if s == "currentcolor" {
		return cssColor{current: true}, true
	}
	if s == "transparent" {
		return cssColor{0, 0, 0, 0, false}, true
	}
	if strings.HasPrefix(s, "#") {
		return parseHexColor(s[1:])
	}
	if i := strings.IndexByte(s, '('); i > 0 && strings.HasSuffix(s, ")") {
		fn := strings.TrimSpace(s[:i])
		inner := s[i+1 : len(s)-1]
		switch fn {
		case "rgb", "rgba":
			return parseRGBFunction(inner)
		case "hsl", "hsla":
			return parseHSLFunction(inner)
		}
		return cssColor{}, false
	}
	if v, ok := namedColors[s]; ok {
		return cssColor{uint8(v >> 16), uint8(v >> 8), uint8(v), 255, false}, true
	}
	return cssColor{}, false
}

func parseHexColor(h string) (cssColor, bool) {
	h = strings.TrimSpace(h)
	for i := 0; i < len(h); i++ {
		if !isHexDigit(h[i]) {
			return cssColor{}, false
		}
	}
	val := func(i, n int) (uint8, bool) {
		v, err := strconv.ParseUint(h[i:i+n], 16, 8)
		return uint8(v), err == nil
	}
	switch len(h) {
	case 3, 4:
		r, ok1 := val(0, 1)
		g, ok2 := val(1, 1)
		b, ok3 := val(2, 1)
		if !ok1 || !ok2 || !ok3 {
			return cssColor{}, false
		}
		a := uint8(15)
		if len(h) == 4 {
			a, _ = val(3, 1)
		}
		return cssColor{r * 17, g * 17, b * 17, a * 17, false}, true
	case 6, 8:
		r, ok1 := val(0, 2)
		g, ok2 := val(2, 2)
		b, ok3 := val(4, 2)
		if !ok1 || !ok2 || !ok3 {
			return cssColor{}, false
		}
		a := uint8(255)
		if len(h) == 8 {
			a, _ = val(6, 2)
		}
		return cssColor{r, g, b, a, false}, true
	}
	return cssColor{}, false
}

func isHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func parseRGBFunction(inner string) (cssColor, bool) {
	parts, alpha, ok := splitColorFunctionArgs(inner)
	if !ok || len(parts) != 3 {
		return cssColor{}, false
	}
	var comps [3]uint8
	for i, p := range parts {
		v, ok := parseRGBComponent(p)
		if !ok {
			return cssColor{}, false
		}
		comps[i] = v
	}
	a := uint8(255)
	if alpha != "" {
		af, ok := parseAlphaComponent(alpha)
		if !ok {
			return cssColor{}, false
		}
		a = af
	}
	return cssColor{comps[0], comps[1], comps[2], a, false}, true
}

func splitColorFunctionArgs(inner string) (parts []string, alpha string, ok bool) {
	inner = strings.TrimSpace(inner)
	if inner == "" {
		return nil, "", false
	}
	if strings.Contains(inner, ",") {
		raw := strings.Split(inner, ",")
		for i := range raw {
			raw[i] = strings.TrimSpace(raw[i])
			if raw[i] == "" {
				return nil, "", false
			}
		}
		switch len(raw) {
		case 3:
			return raw, "", true
		case 4:
			return raw[:3], raw[3], true
		}
		return nil, "", false
	}
	// Space-separated syntax with optional "/" alpha.
	inner = strings.ReplaceAll(inner, "/", " / ")
	fields := strings.Fields(inner)
	var vals []string
	alpha = ""
	for i := 0; i < len(fields); i++ {
		if fields[i] == "/" {
			if i+1 >= len(fields) || i+2 != len(fields) {
				return nil, "", false
			}
			vals = fields[:i]
			alpha = fields[i+1]
			break
		}
		vals = fields
	}
	if len(vals) != 3 {
		return nil, "", false
	}
	return vals, alpha, true
}

func parseRGBComponent(s string) (uint8, bool) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "%") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, "%")), 64)
		if err != nil || math.IsNaN(f) {
			return 0, false
		}
		f = math.Max(0, math.Min(100, f)) * 255 / 100
		return uint8(math.Round(f)), true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) {
		return 0, false
	}
	f = math.Max(0, math.Min(255, f))
	return uint8(math.Round(f)), true
}

func parseAlphaComponent(s string) (uint8, bool) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "%") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, "%")), 64)
		if err != nil || math.IsNaN(f) {
			return 0, false
		}
		f = math.Max(0, math.Min(100, f)) / 100
		return uint8(math.Round(f * 255)), true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) {
		return 0, false
	}
	f = math.Max(0, math.Min(1, f))
	return uint8(math.Round(f * 255)), true
}

func parseHSLFunction(inner string) (cssColor, bool) {
	parts, alpha, ok := splitColorFunctionArgs(inner)
	if !ok || len(parts) != 3 {
		return cssColor{}, false
	}
	h, ok := parseHue(parts[0])
	if !ok {
		return cssColor{}, false
	}
	s, ok := parsePercentComponent(parts[1])
	if !ok {
		return cssColor{}, false
	}
	l, ok := parsePercentComponent(parts[2])
	if !ok {
		return cssColor{}, false
	}
	a := uint8(255)
	if alpha != "" {
		af, ok := parseAlphaComponent(alpha)
		if !ok {
			return cssColor{}, false
		}
		a = af
	}
	r, g, b := hslToRGB(h, s, l)
	return cssColor{r, g, b, a, false}, true
}

func parseHue(s string) (float64, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "deg"):
		s = strings.TrimSuffix(s, "deg")
	case strings.HasSuffix(s, "grad"):
		s = strings.TrimSuffix(s, "grad")
		mult = 0.9
	case strings.HasSuffix(s, "rad"):
		s = strings.TrimSuffix(s, "rad")
		mult = 180 / math.Pi
	case strings.HasSuffix(s, "turn"):
		s = strings.TrimSuffix(s, "turn")
		mult = 360
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	h := math.Mod(f*mult, 360)
	if h < 0 {
		h += 360
	}
	return h / 360, true
}

func parsePercentComponent(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "%")
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) {
		return 0, false
	}
	f = math.Max(0, math.Min(100, f)) / 100
	return f, true
}

func hslToRGB(h, s, l float64) (uint8, uint8, uint8) {
	if s == 0 {
		v := uint8(math.Round(l * 255))
		return v, v, v
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	hue := func(t float64) float64 {
		if t < 0 {
			t++
		}
		if t > 1 {
			t--
		}
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		}
		return p
	}
	toByte := func(v float64) uint8 {
		return uint8(math.Round(math.Max(0, math.Min(1, v)) * 255))
	}
	return toByte(hue(h + 1.0/3)), toByte(hue(h)), toByte(hue(h - 1.0/3))
}

var namedColors = map[string]uint32{
	"aliceblue": 0xf0f8ff, "antiquewhite": 0xfaebd7, "aqua": 0x00ffff, "aquamarine": 0x7fffd4,
	"azure": 0xf0ffff, "beige": 0xf5f5dc, "bisque": 0xffe4c4, "black": 0x000000,
	"blanchedalmond": 0xffebcd, "blue": 0x0000ff, "blueviolet": 0x8a2be2, "brown": 0xa52a2a,
	"burlywood": 0xdeb887, "cadetblue": 0x5f9ea0, "chartreuse": 0x7fff00, "chocolate": 0xd2691e,
	"coral": 0xff7f50, "cornflowerblue": 0x6495ed, "cornsilk": 0xfff8dc, "crimson": 0xdc143c,
	"cyan": 0x00ffff, "darkblue": 0x00008b, "darkcyan": 0x008b8b, "darkgoldenrod": 0xb8860b,
	"darkgray": 0xa9a9a9, "darkgreen": 0x006400, "darkgrey": 0xa9a9a9, "darkkhaki": 0xbdb76b,
	"darkmagenta": 0x8b008b, "darkolivegreen": 0x556b2f, "darkorange": 0xff8c00, "darkorchid": 0x9932cc,
	"darkred": 0x8b0000, "darksalmon": 0xe9967a, "darkseagreen": 0x8fbc8f, "darkslateblue": 0x483d8b,
	"darkslategray": 0x2f4f4f, "darkslategrey": 0x2f4f4f, "darkturquoise": 0x00ced1, "darkviolet": 0x9400d3,
	"deeppink": 0xff1493, "deepskyblue": 0x00bfff, "dimgray": 0x696969, "dimgrey": 0x696969,
	"dodgerblue": 0x1e90ff, "firebrick": 0xb22222, "floralwhite": 0xfffaf0, "forestgreen": 0x228b22,
	"fuchsia": 0xff00ff, "gainsboro": 0xdcdcdc, "ghostwhite": 0xf8f8ff, "gold": 0xffd700,
	"goldenrod": 0xdaa520, "gray": 0x808080, "green": 0x008000, "greenyellow": 0xadff2f,
	"grey": 0x808080, "honeydew": 0xf0fff0, "hotpink": 0xff69b4, "indianred": 0xcd5c5c,
	"indigo": 0x4b0082, "ivory": 0xfffff0, "khaki": 0xf0e68c, "lavender": 0xe6e6fa,
	"lavenderblush": 0xfff0f5, "lawngreen": 0x7cfc00, "lemonchiffon": 0xfffacd, "lightblue": 0xadd8e6,
	"lightcoral": 0xf08080, "lightcyan": 0xe0ffff, "lightgoldenrodyellow": 0xfafad2, "lightgray": 0xd3d3d3,
	"lightgreen": 0x90ee90, "lightgrey": 0xd3d3d3, "lightpink": 0xffb6c1, "lightsalmon": 0xffa07a,
	"lightseagreen": 0x20b2aa, "lightskyblue": 0x87cefa, "lightslategray": 0x778899, "lightslategrey": 0x778899,
	"lightsteelblue": 0xb0c4de, "lightyellow": 0xffffe0, "lime": 0x00ff00, "limegreen": 0x32cd32,
	"linen": 0xfaf0e6, "magenta": 0xff00ff, "maroon": 0x800000, "mediumaquamarine": 0x66cdaa,
	"mediumblue": 0x0000cd, "mediumorchid": 0xba55d3, "mediumpurple": 0x9370db, "mediumseagreen": 0x3cb371,
	"mediumslateblue": 0x7b68ee, "mediumspringgreen": 0x00fa9a, "mediumturquoise": 0x48d1cc, "mediumvioletred": 0xc71585,
	"midnightblue": 0x191970, "mintcream": 0xf5fffa, "mistyrose": 0xffe4e1, "moccasin": 0xffe4b5,
	"navajowhite": 0xffdead, "navy": 0x000080, "oldlace": 0xfdf5e6, "olive": 0x808000,
	"olivedrab": 0x6b8e23, "orange": 0xffa500, "orangered": 0xff4500, "orchid": 0xda70d6,
	"palegoldenrod": 0xeee8aa, "palegreen": 0x98fb98, "paleturquoise": 0xafeeee, "palevioletred": 0xdb7093,
	"papayawhip": 0xffefd5, "peachpuff": 0xffdab9, "peru": 0xcd853f, "pink": 0xffc0cb,
	"plum": 0xdda0dd, "powderblue": 0xb0e0e6, "purple": 0x800080, "rebeccapurple": 0x663399,
	"red": 0xff0000, "rosybrown": 0xbc8f8f, "royalblue": 0x4169e1, "saddlebrown": 0x8b4513,
	"salmon": 0xfa8072, "sandybrown": 0xf4a460, "seagreen": 0x2e8b57, "seashell": 0xfff5ee,
	"sienna": 0xa0522d, "silver": 0xc0c0c0, "skyblue": 0x87ceeb, "slateblue": 0x6a5acd,
	"slategray": 0x708090, "slategrey": 0x708090, "snow": 0xfffafa, "springgreen": 0x00ff7f,
	"steelblue": 0x4682b4, "tan": 0xd2b48c, "teal": 0x008080, "thistle": 0xd8bfd8,
	"tomato": 0xff6347, "turquoise": 0x40e0d0, "violet": 0xee82ee, "wheat": 0xf5deb3,
	"white": 0xffffff, "whitesmoke": 0xf5f5f5, "yellow": 0xffff00, "yellowgreen": 0x9acd32,
}
