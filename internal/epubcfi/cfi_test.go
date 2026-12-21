package epubcfi

import (
	"strings"
	"testing"
)

func TestParseAndSerializeSpecExamples(t *testing.T) {
	cases := []string{
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/3:10)",
		"epubcfi(/6/14[chap05ref]!/4[body01]/10/2/1:3[2^[1^]])",
		"epubcfi(/6/4!/4/10/2/1:3[Ф-\"spa ce\"-99%-aa^[bb^]^^])",
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/1:0)",
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/16[svgimg])",
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2/1:3[xx,y])",
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2/1:3[,y])",
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2/1:3[yyy;s=b])",
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2[;s=b])",
		"epubcfi(/6/4!/4/2/1~23.5@10:97.6)",
		"epubcfi(/6/4!/4/2/1~0.5)",
		"epubcfi(/6/4!/4/2/1@0:100)",
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05],/2/1:1,/3:4)",
		"epubcfi(/6/4!/4/10,/2/1:1,/3:4)",
		"epubcfi(/6/4!/4/10,,/3:4)",
		"epubcfi(/6/2!/4/2/1:0[pre,post;s=b;vnd.magic=a,b])",
	}
	for _, input := range cases {
		cfi, err := Parse(input)
		if err != nil {
			t.Fatalf("Parse(%q): %v", input, err)
		}
		if got := cfi.String(); got != input {
			t.Errorf("roundtrip %q -> %q", input, got)
		}
		again, err := Parse(cfi.String())
		if err != nil {
			t.Fatalf("reparse %q: %v", cfi.String(), err)
		}
		if Compare(cfi, again) != 0 {
			t.Errorf("Compare not reflexive for %q", input)
		}
	}
}

func TestParseInvalid(t *testing.T) {
	cases := []string{
		"",
		"epubcfi()",
		"epubcfi(/6/2",
		"epubcfi(6/2)",
		"epubcfi(/06/2)",
		"epubcfi(/6/2:01)",
		"epubcfi(/6/2:1.0)",
		"epubcfi(/6/2~1.50)",
		"epubcfi(/6/2@101:0)",
		"epubcfi(/6/2@0:101)",
		"epubcfi(/6/2@5)",
		"epubcfi(/6/2[unclosed)",
		"epubcfi(/6/2[bad^q])",
		"epubcfi(/6/2[un^])",
		"epubcfi(/6/2[un,escaped,too,many])",
		"epubcfi(/6/2!)",
		"epubcfi(/6/2!x)",
		"epubcfi(/6/2,)",
		"epubcfi(/6/2,/1,)",
		"epubcfi(/6/2,,)",
		"epubcfi(/6/2 extra)",
		"epubcfi(/6/2[](x))",
		"epubcfi(/6/2[;=x])",
	}
	for _, input := range cases {
		if _, err := Parse(input); err == nil {
			t.Errorf("Parse(%q) succeeded, want error", input)
		}
	}
}

func TestParseStructure(t *testing.T) {
	cfi := MustParse("epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2/1:3[xx,y;s=b;vnd.x=1,2])")
	if cfi.Range {
		t.Fatal("unexpected range")
	}
	if len(cfi.Path.Steps) != 2 || cfi.Path.Steps[1].Index != 4 || cfi.Path.Steps[1].ID() != "chap01ref" {
		t.Fatalf("package steps: %+v", cfi.Path.Steps)
	}
	content := cfi.Path.Indirection.Path
	if content == nil || len(content.Steps) != 4 {
		t.Fatalf("content path: %+v", content)
	}
	if content.Offset == nil || content.Offset.Char == nil || *content.Offset.Char != 3 {
		t.Fatalf("offset: %+v", content.Offset)
	}
	if len(content.Offset.Assertion.Text) != 2 || content.Offset.Assertion.Text[0] != "xx" || content.Offset.Assertion.Text[1] != "y" {
		t.Fatalf("text assertion: %+v", content.Offset.Assertion)
	}
	if content.Offset.Assertion.SideBias() != "b" {
		t.Fatalf("side bias: %q", content.Offset.Assertion.SideBias())
	}
	if len(content.Offset.Assertion.Params) != 2 || content.Offset.Assertion.Params[1].Name != "vnd.x" ||
		strings.Join(content.Offset.Assertion.Params[1].Values, ",") != "1,2" {
		t.Fatalf("params: %+v", content.Offset.Assertion.Params)
	}
}

func TestRangeResolution(t *testing.T) {
	cfi := MustParse("epubcfi(/6/4!/4/10,/2/1:1,/3:4)")
	if !cfi.Range {
		t.Fatal("expected range")
	}
	start := cfi.StartLocation()
	end := cfi.EndLocation()
	if got := start.String(); got != "/6/4!/4/10/2/1:1" {
		t.Fatalf("start = %q", got)
	}
	if got := end.String(); got != "/6/4!/4/10/3:4" {
		t.Fatalf("end = %q", got)
	}
	emptyStart := MustParse("epubcfi(/6/4!/4/10,,/3:4)")
	if got := emptyStart.StartLocation().String(); got != "/6/4!/4/10" {
		t.Fatalf("empty start = %q", got)
	}
	// Range with temporal offsets still concatenates.
	temporal := MustParse("epubcfi(/6/4!/4/2,/1~1.5,/1~2.5)")
	if got := temporal.StartLocation().String(); got != "/6/4!/4/2/1~1.5" {
		t.Fatalf("temporal start = %q", got)
	}
}

func TestTemporalSpatialParsing(t *testing.T) {
	cfi := MustParse("epubcfi(/6/4!/4/2/1~23.5@10:97.6)")
	off := cfi.Path.Indirection.Path.Offset
	if off == nil || off.Temporal == nil || *off.Temporal != 23.5 {
		t.Fatalf("temporal: %+v", off)
	}
	if off.Spatial == nil || off.Spatial.X != 10 || off.Spatial.Y != 97.6 {
		t.Fatalf("spatial: %+v", off.Spatial)
	}
	if got := off.String(); got != "~23.5@10:97.6" {
		t.Fatalf("offset string = %q", got)
	}
}

func TestCompareOrdering(t *testing.T) {
	ordered := []string{
		"epubcfi(/6/2!/4/2/1:0)",
		"epubcfi(/6/2!/4/2/1:3)",
		"epubcfi(/6/2!/4/2/1:10)",
		"epubcfi(/6/2!/4/2/2)",
		"epubcfi(/6/2!/4/2/2:0)",
		"epubcfi(/6/2!/4/2/2~1.5)",
		"epubcfi(/6/2!/4/2/2@20:10)",
		"epubcfi(/6/2!/4/2/2@10:20)",
		"epubcfi(/6/2!/4/2/2@20:20)",
		"epubcfi(/6/2!/4/4/1:0)",
		"epubcfi(/6/4!/4/2/1:0)",
		"epubcfi(/6/4!/4/10/1:0)",
		"epubcfi(/6/4!/6/1:0)",
	}
	for i := 0; i < len(ordered)-1; i++ {
		a := MustParse(ordered[i])
		b := MustParse(ordered[i+1])
		if Compare(a, b) >= 0 {
			t.Errorf("expected %q < %q", ordered[i], ordered[i+1])
		}
		if Compare(b, a) <= 0 {
			t.Errorf("expected %q > %q", ordered[i+1], ordered[i])
		}
	}
	// Assertions and side bias do not affect comparison.
	a := MustParse("epubcfi(/6/4[one]!/4[body01]/10[para05]/1:2[pre,post;s=b])")
	b := MustParse("epubcfi(/6/4[other]!/4[body01]/10[para05]/1:2[;s=a])")
	if Compare(a, b) != 0 {
		t.Fatalf("assertions affected comparison: %d", Compare(a, b))
	}
	// Range start is used when comparing a range with a point.
	r := MustParse("epubcfi(/6/4!/4/10,/2/1:1,/3:4)")
	p := MustParse("epubcfi(/6/4!/4/10/2/1:1)")
	if Compare(r, p) <= 0 {
		t.Fatalf("range should sort after a point at its start")
	}
	r2 := MustParse("epubcfi(/6/4!/4/10,/2/1:1,/3:5)")
	if Compare(r, r2) >= 0 {
		t.Fatalf("range end ordering failed")
	}
}

func TestUTF16Helpers(t *testing.T) {
	s := "a😀中"
	if UTF16Len(s) != 4 {
		t.Fatalf("UTF16Len = %d", UTF16Len(s))
	}
	for u16, want := range map[int]int{0: 0, 1: 1, 2: 1, 3: 2, 4: 3} {
		got, ok := RuneIndexAtUTF16(s, u16)
		if !ok || got != want {
			t.Errorf("RuneIndexAtUTF16(%d) = %d,%v want %d", u16, got, ok, want)
		}
	}
	if got := UTF16OffsetAtRune(s, 2); got != 3 {
		t.Fatalf("UTF16OffsetAtRune = %d", got)
	}
	if _, ok := RuneIndexAtUTF16(s, 5); ok {
		t.Fatal("out-of-range offset accepted")
	}
}

func TestEscapeRoundtrip(t *testing.T) {
	value := `a^b[c]d(e)f,g;h=i`
	a := &Assertion{Text: []string{value, "post^"}, Params: []Param{{Name: "vnd.x", Values: []string{"1,2", "3;4"}}}}
	raw := a.String()
	if strings.Contains(raw, "[") && !strings.Contains(raw, "^[") {
		t.Fatalf("special characters not escaped: %q", raw)
	}
	got, err := Parse("epubcfi(/2/1:0[" + raw + "])")
	if err != nil {
		t.Fatalf("Parse escaped: %v (%q)", err, raw)
	}
	off := got.Path.Offset
	if off == nil || off.Assertion == nil {
		t.Fatalf("missing assertion: %+v", got)
	}
	if off.Assertion.Text[0] != value || off.Assertion.Text[1] != "post^" {
		t.Fatalf("assertion text = %#v", off.Assertion.Text)
	}
	if off.Assertion.Params[0].Values[0] != "1,2" || off.Assertion.Params[0].Values[1] != "3;4" {
		t.Fatalf("assertion params = %#v", off.Assertion.Params)
	}
}
