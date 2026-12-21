package epubcfi

import "testing"

func FuzzParseCFI(f *testing.F) {
	seeds := []string{
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/3:10)",
		"epubcfi(/6/4!/4/10,/2/1:1,/3:4)",
		"epubcfi(/6/4!/4/2/1:3[Ф-aa^[bb^]^^;s=b])",
		"epubcfi(/6/4!/4/2/1:0~23.5@10:97.6)",
		"epubcfi(/6/4!~1.5@50:50)",
		"epubcfi(/)",
		"epubcfi(/6/2[])",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 4096 {
			return
		}
		cfi, err := Parse(input)
		if err != nil {
			return
		}
		out := cfi.String()
		again, err := Parse(out)
		if err != nil {
			t.Fatalf("serialized CFI did not reparse: %q -> %q: %v", input, out, err)
		}
		if again.String() != out {
			t.Fatalf("unstable serialization: %q -> %q -> %q", input, out, again.String())
		}
		if Compare(cfi, again) != 0 {
			t.Fatalf("roundtrip compare != 0 for %q", input)
		}
	})
}
