package render

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// formatListMarker returns the final marker text for a list item using the
// CSS list-style-type. For ordered lists the marker includes the trailing
// delimiter that the native list block displays.
func formatListMarker(style string, n int, ordered bool) string {
	style = strings.ToLower(strings.TrimSpace(style))
	if style == "" {
		if ordered {
			style = "decimal"
		} else {
			style = "disc"
		}
	}
	switch style {
	case "none":
		return ""
	case "disc":
		return "•"
	case "circle":
		return "◦"
	case "square":
		return "▪"
	case "decimal":
		return strconv.Itoa(n) + "."
	case "decimal-leading-zero":
		if n >= 0 && n < 10 {
			return "0" + strconv.Itoa(n) + "."
		}
		return strconv.Itoa(n) + "."
	case "lower-alpha", "lower-latin":
		if s, ok := alphaNumber(n); ok {
			return s + "."
		}
		return strconv.Itoa(n) + "."
	case "upper-alpha", "upper-latin":
		if s, ok := alphaNumber(n); ok {
			return strings.ToUpper(s) + "."
		}
		return strconv.Itoa(n) + "."
	case "lower-roman":
		if s, ok := romanNumber(n); ok {
			return s + "."
		}
		return strconv.Itoa(n) + "."
	case "upper-roman":
		if s, ok := romanNumber(n); ok {
			return strings.ToUpper(s) + "."
		}
		return strconv.Itoa(n) + "."
	case "cjk-ideographic":
		if s, ok := cjkNumber(n); ok {
			return s + "."
		}
		return strconv.Itoa(n) + "."
	case "lower-greek":
		if s, ok := greekNumber(n); ok {
			return s + "."
		}
		return strconv.Itoa(n) + "."
	}
	if ordered {
		return strconv.Itoa(n) + "."
	}
	return "•"
}

func alphaNumber(n int) (string, bool) {
	if n <= 0 {
		return "", false
	}
	var buf []byte
	for n > 0 {
		n--
		buf = append(buf, byte('a'+n%26))
		n /= 26
	}
	for i, j := 0, len(buf)-1; i < j; i, j = i+1, j-1 {
		buf[i], buf[j] = buf[j], buf[i]
	}
	return string(buf), true
}

func romanNumber(n int) (string, bool) {
	if n <= 0 || n > 3999 {
		return "", false
	}
	values := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	symbols := []string{"m", "cm", "d", "cd", "c", "xc", "l", "xl", "x", "ix", "v", "iv", "i"}
	var b strings.Builder
	for i, v := range values {
		for n >= v {
			b.WriteString(symbols[i])
			n -= v
		}
	}
	return b.String(), true
}

func greekNumber(n int) (string, bool) {
	if n <= 0 || n > 24 {
		return "", false
	}
	r := rune(0x03B1 + rune(n-1))
	return string(r), true
}

func cjkNumber(n int) (string, bool) {
	if n <= 0 || n > 9999 {
		return "", false
	}
	digits := []rune{'零', '一', '二', '三', '四', '五', '六', '七', '八', '九'}
	units := []rune{0, '十', '百', '千'}
	if n < 10 {
		return string(digits[n]), true
	}
	var out []rune
	started := false
	for place := 3; place >= 0; place-- {
		div := 1
		for i := 0; i < place; i++ {
			div *= 10
		}
		d := (n / div) % 10
		if d == 0 {
			if started && len(out) > 0 && out[len(out)-1] != '零' {
				// append zero only when a nonzero digit follows
				for lower := place - 1; lower >= 0; lower-- {
					ldiv := 1
					for i := 0; i < lower; i++ {
						ldiv *= 10
					}
					if (n/ldiv)%10 != 0 {
						out = append(out, '零')
						break
					}
				}
			}
			continue
		}
		started = true
		if place == 0 {
			out = append(out, digits[d])
		} else {
			if !(d == 1 && place == 1 && len(out) == 0) {
				out = append(out, digits[d])
			}
			out = append(out, units[place])
		}
	}
	return string(out), true
}

type listContext struct {
	ordered  bool
	reversed bool
	style    string
	start    int
	next     int
}

func countDirectLI(n *html.Node) int {
	count := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && strings.EqualFold(c.Data, "li") {
			count++
		}
	}
	return count
}

func parseHTMLIntAttr(n *html.Node, key string) (int, bool) {
	val := strings.TrimSpace(nodeAttr(n, key))
	if val == "" {
		return 0, false
	}
	v, err := strconv.Atoi(val)
	if err != nil {
		return 0, false
	}
	return v, true
}

func listStyleFromTypeAttr(n *html.Node, ordered bool) string {
	t := strings.TrimSpace(nodeAttr(n, "type"))
	if ordered {
		switch t {
		case "1":
			return "decimal"
		case "a":
			return "lower-alpha"
		case "A":
			return "upper-alpha"
		case "i":
			return "lower-roman"
		case "I":
			return "upper-roman"
		}
		return ""
	}
	switch strings.ToLower(t) {
	case "disc":
		return "disc"
	case "circle":
		return "circle"
	case "square":
		return "square"
	}
	return ""
}
