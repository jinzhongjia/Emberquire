package epub

import "testing"

func FuzzSMIL(f *testing.F) {
	f.Add([]byte(`<smil version="3.0"><body><seq epub:textref="ch.xhtml"><par><text src="#p1"/><audio src="a.wav" clipBegin="0:00:00.000" clipEnd="1.5s"/></par></seq></body></smil>`))
	f.Add([]byte(`<smil><body><seq><par><text src="ch.xhtml#p1"/><audio src="a.wav" clipBegin="500ms"/></par><seq><par><text src="ch.xhtml#p2"/><audio src="a.wav"/></par></seq></seq></body></smil>`))
	f.Add([]byte(`<smil><body><par><text src="https://example.com/x"/><audio src="../../x.wav" clipBegin="bad"/></par></body></smil>`))
	f.Add([]byte(``))
	f.Add([]byte(`<<<>>>`))
	pub := &Publication{media: map[string]string{
		"ch.xhtml": "application/xhtml+xml",
		"a.wav":    "audio/wav",
		"pic.png":  "image/png",
	}}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 256<<10 {
			return
		}
		_, _ = ParseSMIL(data, "overlay.smil", pub)
	})
}
