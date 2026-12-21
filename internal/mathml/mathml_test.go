package mathml

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func parseMathFragment(t *testing.T, fragment string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader("<html><body>" + fragment + "</body></html>"))
	if err != nil {
		t.Fatal(err)
	}
	var found *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found != nil {
			return
		}
		if n.Type == html.ElementNode && n.Data == "math" {
			found = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if found == nil {
		t.Fatalf("no <math> in %q", fragment)
	}
	return found
}

func TestLinearizeMathElements(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"mi", `<mi>x</mi>`, "x"},
		{"mn", `<mn>42</mn>`, "42"},
		{"mo", `<mo>+</mo>`, "+"},
		{"mtext", `<mtext>hello   world</mtext>`, "hello world"},
		{"ms", `<ms>abc</ms>`, `"abc"`},
		{"mspace", `<mrow><mi>a</mi><mspace width="1em"/><mi>b</mi></mrow>`, "a b"},
		{"mfrac", `<mfrac><mi>a</mi><mi>b</mi></mfrac>`, "(a)/(b)"},
		{"msup", `<msup><mi>x</mi><mn>2</mn></msup>`, "x^2"},
		{"msub", `<msub><mi>x</mi><mi>i</mi></msub>`, "x_i"},
		{"msubsup", `<msubsup><mi>x</mi><mi>i</mi><mn>2</mn></msubsup>`, "x_i^2"},
		{"msqrt", `<msqrt><mi>x</mi></msqrt>`, "√(x)"},
		{"mroot", `<mroot><mi>x</mi><mi>n</mi></mroot>`, "√[n](x)"},
		{"mfenced default", `<mfenced><mi>a</mi><mi>b</mi></mfenced>`, "(a,b)"},
		{"mfenced attrs", `<mfenced open="[" close="]" separators=";"><mi>a</mi><mi>b</mi></mfenced>`, "[a;b]"},
		{"mfenced empty delimiters", `<mfenced open="" close=""><mi>a</mi></mfenced>`, "a"},
		{"munder", `<munder><mo>∑</mo><mrow><mi>n</mi><mo>=</mo><mn>1</mn></mrow></munder>`, "∑_(n=1)"},
		{"mover", `<mover><mi>x</mi><mn>2</mn></mover>`, "x^(2)"},
		{"munderover", `<munderover><mo>∑</mo><mrow><mi>n</mi><mo>=</mo><mn>1</mn></mrow><mi>∞</mi></munderover>`, "∑_(n=1)^(∞)"},
		{"mtable", `<mtable><mtr><mtd><mi>a</mi></mtd><mtd><mi>b</mi></mtd></mtr><mtr><mtd><mi>c</mi></mtd><mtd><mi>d</mi></mtd></mtr></mtable>`, "a | b\nc | d"},
		{"mrow", `<mrow><mi>a</mi><mo>+</mo><mi>b</mi></mrow>`, "a+b"},
		{"nested frac sqrt", `<mfrac><mrow><mi>a</mi><mo>+</mo><mi>b</mi></mrow><msqrt><mi>c</mi></msqrt></mfrac>`, "(a+b)/(√(c))"},
		{"nested scripts", `<msup><msub><mi>x</mi><mn>0</mn></msub><mn>2</mn></msup>`, "x_0^2"},
		{"semantics presentation", `<semantics><mfrac><mn>1</mn><mn>2</mn></mfrac><annotation encoding="application/mathml+xml">ignored</annotation></semantics>`, "(1)/(2)"},
		{"semantics annotation only", `<semantics><annotation encoding="application/x-tex">a^2+b^2</annotation></semantics>`, "a^2+b^2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := parseMathFragment(t, `<math>`+tc.body+`</math>`)
			if got := Linearize(n); got != tc.want {
				t.Fatalf("Linearize = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAltTextAndAnnotationPrecedence(t *testing.T) {
	// alttext wins over annotations and presentation markup.
	n := parseMathFragment(t, `<math alttext="E = mc^2"><semantics><mrow><mi>x</mi><mo>+</mo><mn>1</mn></mrow><annotation encoding="application/x-tex">x+1</annotation></semantics></math>`)
	if got := Linearize(n); got != "E = mc^2" {
		t.Fatalf("alttext result = %q", got)
	}
	if tree := Parse(n); tree == nil || LinearizeNode(tree) != "x+1" {
		t.Fatalf("Parse AST = %+v", tree)
	}
	// TeX annotation beats text/plain regardless of order.
	n = parseMathFragment(t, `<math><semantics><mrow><mi>a</mi></mrow><annotation encoding="text/plain">plain</annotation><annotation encoding="application/x-tex">tex</annotation></semantics></math>`)
	if got := Linearize(n); got != "tex" {
		t.Fatalf("TeX annotation result = %q", got)
	}
	// text/plain is used when no TeX annotation exists.
	n = parseMathFragment(t, `<math><semantics><mrow><mi>a</mi></mrow><annotation encoding="text/plain; charset=utf-8">plain text</annotation></semantics></math>`)
	if got := Linearize(n); got != "plain text" {
		t.Fatalf("plain annotation result = %q", got)
	}
	// Presentation markup is linearized when no usable annotation exists.
	n = parseMathFragment(t, `<math><semantics><mfrac><mn>3</mn><mn>4</mn></mfrac><annotation encoding="application/mathml+xml"><mfrac/></annotation></semantics></math>`)
	if got := Linearize(n); got != "(3)/(4)" {
		t.Fatalf("presentation result = %q", got)
	}
}

func TestParseTreeKindsAndDefensiveLimits(t *testing.T) {
	n := parseMathFragment(t, `<math><mfrac><mi>a</mi><msqrt><mn>4</mn></msqrt></mfrac></math>`)
	tree := Parse(n)
	if tree == nil || tree.Kind != "row" || len(tree.Children) != 1 {
		t.Fatalf("tree = %+v", tree)
	}
	frac := tree.Children[0]
	if frac.Kind != "frac" || len(frac.Children) != 2 || frac.Children[1].Kind != "sqrt" {
		t.Fatalf("frac tree = %+v", frac)
	}
	// Malformed arity still linearizes.
	n = parseMathFragment(t, `<math><mfrac><mi>a</mi></mfrac></math>`)
	if got := Linearize(n); got != "a" {
		t.Fatalf("arity fallback = %q", got)
	}
	// Excessive nesting must not panic and falls back to text.
	deep := strings.Repeat("<mrow>", 200) + "<mi>x</mi>" + strings.Repeat("</mrow>", 200)
	n = parseMathFragment(t, `<math alttext="safe">`+deep+`</math>`)
	if got := Linearize(n); got != "safe" {
		t.Fatalf("deep alttext = %q", got)
	}
	n = parseMathFragment(t, `<math>`+deep+`</math>`)
	if Parse(n) != nil {
		t.Fatal("over-deep MathML should not parse into a tree")
	}
	if got := Linearize(n); !strings.Contains(got, "x") {
		t.Fatalf("deep fallback = %q", got)
	}
}
