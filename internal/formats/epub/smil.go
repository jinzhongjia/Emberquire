package epub

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

const maxSMILDepth = 64

// SMILDocument is a parsed EPUB media overlay SMIL document.
type SMILDocument struct {
	Version  string
	TextRef  string
	Pars     []SMILPar
	Duration time.Duration
}

// SMILPar is one par (text + audio pair) flattened in document order.
type SMILPar struct {
	TextSrc        string
	TextPath       string
	Fragment       string
	AudioSrc       string
	AudioPath      string
	AudioMediaType string
	ClipBegin      time.Duration
	ClipEnd        time.Duration
	HasClipBegin   bool
	HasClipEnd     bool
}

// ParseClockValue parses SMIL clock values: hh:mm:ss(.fff), mm:ss(.fff),
// pure seconds numbers, and timecounts with s, ms, min or h units.
func ParseClockValue(raw string) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("empty SMIL clock value")
	}
	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		if len(parts) != 2 && len(parts) != 3 {
			return 0, fmt.Errorf("invalid SMIL clock value %q", raw)
		}
		var hours, minutes int64
		var secondsPart string
		if len(parts) == 3 {
			h, ok := parseClockInt(parts[0])
			if !ok {
				return 0, fmt.Errorf("invalid SMIL clock value %q", raw)
			}
			m, ok := parseClockInt(parts[1])
			if !ok || m >= 60 {
				return 0, fmt.Errorf("invalid SMIL clock value %q", raw)
			}
			hours, minutes, secondsPart = h, m, parts[2]
		} else {
			m, ok := parseClockInt(parts[0])
			if !ok {
				return 0, fmt.Errorf("invalid SMIL clock value %q", raw)
			}
			minutes, secondsPart = m, parts[1]
		}
		sec, frac, ok := parseClockSeconds(secondsPart)
		if !ok || sec >= 60 {
			return 0, fmt.Errorf("invalid SMIL clock value %q", raw)
		}
		totalSec := float64(hours*3600+minutes*60+sec) + frac
		if totalSec < 0 || totalSec > float64(math.MaxInt64)/float64(time.Second) {
			return 0, fmt.Errorf("SMIL clock value out of range %q", raw)
		}
		return time.Duration(math.Round(totalSec * float64(time.Second))), nil
	}
	// Timecount: unsigned decimal with an optional metric suffix.
	i := 0
	seenDot := false
	for i < len(s) {
		c := s[i]
		if c >= '0' && c <= '9' {
			i++
			continue
		}
		if c == '.' && !seenDot {
			seenDot = true
			i++
			continue
		}
		break
	}
	if i == 0 || s[:i] == "." {
		return 0, fmt.Errorf("invalid SMIL clock value %q", raw)
	}
	number, err := strconv.ParseFloat(s[:i], 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 {
		return 0, fmt.Errorf("invalid SMIL clock value %q", raw)
	}
	unit := strings.ToLower(strings.TrimSpace(s[i:]))
	var scale float64
	switch unit {
	case "", "s":
		scale = float64(time.Second)
	case "ms":
		scale = float64(time.Millisecond)
	case "min":
		scale = float64(time.Minute)
	case "h":
		scale = float64(time.Hour)
	default:
		return 0, fmt.Errorf("invalid SMIL clock unit %q", raw)
	}
	nanos := number * scale
	if math.IsNaN(nanos) || math.IsInf(nanos, 0) || nanos > float64(math.MaxInt64) {
		return 0, fmt.Errorf("SMIL clock value out of range %q", raw)
	}
	return time.Duration(math.Round(nanos)), nil
}

func parseClockInt(part string) (int64, bool) {
	if part == "" {
		return 0, false
	}
	for i := 0; i < len(part); i++ {
		if part[i] < '0' || part[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(part, 10, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

func parseClockSeconds(part string) (int64, float64, bool) {
	if part == "" {
		return 0, 0, false
	}
	whole, fracPart := part, ""
	if dot := strings.IndexByte(part, '.'); dot >= 0 {
		if strings.IndexByte(part[dot+1:], '.') >= 0 {
			return 0, 0, false
		}
		whole, fracPart = part[:dot], part[dot+1:]
		if whole == "" {
			whole = "0"
		}
		if fracPart == "" {
			return 0, 0, false
		}
		for i := 0; i < len(fracPart); i++ {
			if fracPart[i] < '0' || fracPart[i] > '9' {
				return 0, 0, false
			}
		}
	}
	sec, ok := parseClockInt(whole)
	if !ok {
		return 0, 0, false
	}
	if fracPart == "" {
		return sec, 0, true
	}
	frac, err := strconv.ParseFloat("0."+fracPart, 64)
	if err != nil || math.IsNaN(frac) || math.IsInf(frac, 0) {
		return 0, 0, false
	}
	return sec, frac, true
}

// ParseSMIL parses a SMIL 3.0 media overlay document and resolves its text
// and audio references against the publication manifest. References outside
// the manifest, non-text text sources and non-audio/video audio sources are
// rejected. Nesting and token budgets are bounded.
func ParseSMIL(data []byte, smilPath string, pub *Publication) (*SMILDocument, error) {
	if pub == nil {
		return nil, errors.New("parse SMIL: nil publication")
	}
	if err := checkXML(data); err != nil {
		return nil, err
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	doc := &SMILDocument{}
	type frame struct {
		name     string
		textRef  string
		parIndex int
	}
	var stack []frame
	depth, tokens := 0, 0
	sawRoot := false
	param := func(start xml.StartElement, local string) (string, bool) {
		for _, a := range start.Attr {
			if strings.EqualFold(a.Name.Local, local) {
				return strings.TrimSpace(a.Value), true
			}
		}
		return "", false
	}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse SMIL: %w", err)
		}
		tokens++
		if tokens > maxXMLTokens {
			return nil, errors.New("SMIL document is too complex")
		}
		switch t := token.(type) {
		case xml.StartElement:
			depth++
			if depth > maxSMILDepth {
				return nil, errors.New("SMIL nesting is too deep")
			}
			name := strings.ToLower(t.Name.Local)
			parentTextRef := ""
			parentPar := -1
			if len(stack) > 0 {
				parentTextRef = stack[len(stack)-1].textRef
				parentPar = stack[len(stack)-1].parIndex
			}
			f := frame{name: name, textRef: parentTextRef, parIndex: parentPar}
			switch name {
			case "smil":
				rootAttr := ""
				if v, ok := param(t, "version"); ok {
					doc.Version = v
				}
				_ = rootAttr
				if len(stack) == 0 {
					sawRoot = true
				}
			case "body", "seq", "par":
				if raw, ok := param(t, "textref"); ok && raw != "" {
					resolved, _, ok := resolveSMILHref(smilPath, parentTextRef, raw)
					if !ok {
						return nil, fmt.Errorf("invalid SMIL textref %q", raw)
					}
					if _, zerr := pub.smilTextResource(resolved); zerr != nil {
						return nil, zerr
					}
					f.textRef = resolved
					if doc.TextRef == "" {
						doc.TextRef = resolved
					}
				}
				if name == "par" {
					doc.Pars = append(doc.Pars, SMILPar{})
					f.parIndex = len(doc.Pars) - 1
				}
			case "text":
				if parentPar >= 0 && parentPar < len(doc.Pars) {
					raw, ok := param(t, "src")
					if !ok || raw == "" {
						return nil, errors.New("SMIL text is missing src")
					}
					resolved, fragment, ok := resolveSMILHref(smilPath, parentTextRef, raw)
					if !ok {
						return nil, fmt.Errorf("invalid SMIL text src %q", raw)
					}
					if _, terr := pub.smilTextResource(resolved); terr != nil {
						return nil, terr
					}
					par := &doc.Pars[parentPar]
					if par.TextPath == "" {
						par.TextSrc = raw
						par.TextPath = resolved
						par.Fragment = fragment
					}
				}
			case "audio":
				if parentPar >= 0 && parentPar < len(doc.Pars) {
					raw, ok := param(t, "src")
					if !ok || raw == "" {
						return nil, errors.New("SMIL audio is missing src")
					}
					resolved, _, ok := resolveSMILHref(smilPath, parentTextRef, raw)
					if !ok {
						return nil, fmt.Errorf("invalid SMIL audio src %q", raw)
					}
					mediaType, err := pub.smilMediaResource(resolved)
					if err != nil {
						return nil, err
					}
					par := &doc.Pars[parentPar]
					if par.AudioPath == "" {
						par.AudioSrc = raw
						par.AudioPath = resolved
						par.AudioMediaType = mediaType
						if rawBegin, ok := param(t, "clipBegin"); ok {
							d, err := ParseClockValue(rawBegin)
							if err != nil {
								return nil, fmt.Errorf("SMIL clipBegin: %w", err)
							}
							par.ClipBegin, par.HasClipBegin = d, true
						}
						if rawEnd, ok := param(t, "clipEnd"); ok {
							d, err := ParseClockValue(rawEnd)
							if err != nil {
								return nil, fmt.Errorf("SMIL clipEnd: %w", err)
							}
							par.ClipEnd, par.HasClipEnd = d, true
						}
						if par.HasClipEnd && par.ClipEnd < par.ClipBegin {
							return nil, errors.New("SMIL clipEnd precedes clipBegin")
						}
						if par.HasClipEnd && par.ClipEnd > doc.Duration {
							doc.Duration = par.ClipEnd
						}
					}
				}
			}
			stack = append(stack, f)
		case xml.EndElement:
			depth--
			if depth < 0 {
				return nil, errors.New("malformed SMIL document")
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if !sawRoot {
		return nil, errors.New("SMIL document has no smil root")
	}
	if depth != 0 {
		return nil, errors.New("malformed SMIL document")
	}
	// Keep only pars that reference something usable; malformed pars that
	// carried only unknown children are harmless but shouldn't appear as
	// empty timeline entries.
	kept := doc.Pars[:0]
	for _, par := range doc.Pars {
		if par.TextPath == "" && par.AudioPath == "" {
			continue
		}
		kept = append(kept, par)
	}
	doc.Pars = kept
	return doc, nil
}

func resolveSMILHref(smilPath, textRef, raw string) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\\\x00") {
		return "", "", false
	}
	ref, err := url.Parse(raw)
	if err != nil || ref.Scheme != "" || ref.Host != "" || ref.RawQuery != "" {
		return "", "", false
	}
	if ref.Path == "" {
		if textRef == "" {
			return "", "", false
		}
		return textRef, ref.Fragment, true
	}
	p := ref.Path
	if unescaped, err := url.PathUnescape(p); err == nil {
		p = unescaped
	}
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
		return "", "", false
	}
	baseDir := path.Dir(smilPath)
	if baseDir == "." {
		baseDir = ""
	}
	name := path.Clean(path.Join(baseDir, p))
	if !fs.ValidPath(name) || name == "." || strings.HasPrefix(name, "..") {
		return "", "", false
	}
	return name, ref.Fragment, true
}

func (p *Publication) smilTextResource(name string) (string, error) {
	media, ok := p.media[name]
	if !ok {
		return "", fmt.Errorf("SMIL text resource is not in manifest: %s", name)
	}
	if media != "application/xhtml+xml" && media != "text/html" {
		return "", fmt.Errorf("SMIL text resource is not HTML: %s", name)
	}
	return media, nil
}

func (p *Publication) smilMediaResource(name string) (string, error) {
	media, ok := p.media[name]
	if !ok {
		return "", fmt.Errorf("SMIL audio resource is not in manifest: %s", name)
	}
	if !strings.HasPrefix(media, "audio/") {
		return "", fmt.Errorf("SMIL audio resource is not audio: %s", name)
	}
	return media, nil
}

// MediaOverlay is the parsed SMIL media overlay associated with one spine
// item, with the publication's media:active-class styling hint.
type MediaOverlay struct {
	SMILPath    string
	MediaType   string
	TextRef     string
	ActiveClass string
	Pars        []SMILPar
	Document    *SMILDocument
}

// MediaOverlayForSpine returns the parsed media overlay for spine item
// index, or (nil, nil) when the item has no media-overlay attribute.
func (p *Publication) MediaOverlayForSpine(index int) (*MediaOverlay, error) {
	if index < 0 || index >= len(p.Spine) {
		return nil, fmt.Errorf("spine index out of range: %d", index)
	}
	p.overlayMu.Lock()
	defer p.overlayMu.Unlock()
	if p.overlays == nil {
		p.overlays = make(map[int]*MediaOverlay)
		p.overlayErr = make(map[int]error)
	}
	if doc, ok := p.overlays[index]; ok {
		if doc == nil {
			return nil, nil
		}
		docCopy := *doc
		return &docCopy, nil
	}
	if err, ok := p.overlayErr[index]; ok {
		return nil, err
	}
	spinePath := p.Spine[index]
	var item *ManifestItem
	for i := range p.Manifest {
		if p.Manifest[i].Path == spinePath {
			item = &p.Manifest[i]
			break
		}
	}
	if item == nil || item.MediaOverlay == "" {
		p.overlays[index] = nil
		return nil, nil
	}
	var overlayItem *ManifestItem
	for i := range p.Manifest {
		if p.Manifest[i].ID == item.MediaOverlay {
			overlayItem = &p.Manifest[i]
			break
		}
	}
	if overlayItem == nil || overlayItem.MediaType != "application/smil+xml" {
		err := errors.New("invalid EPUB media-overlay")
		p.overlayErr[index] = err
		return nil, err
	}
	data, mediaType, err := p.Resource(overlayItem.Path)
	if err != nil {
		p.overlayErr[index] = err
		return nil, err
	}
	doc, err := ParseSMIL(data, overlayItem.Path, p)
	if err != nil {
		p.overlayErr[index] = err
		return nil, err
	}
	overlay := &MediaOverlay{
		SMILPath:    overlayItem.Path,
		MediaType:   mediaType,
		TextRef:     doc.TextRef,
		ActiveClass: p.Metadata.MediaActiveClass,
		Pars:        doc.Pars,
		Document:    doc,
	}
	p.overlays[index] = overlay
	copyOverlay := *overlay
	return &copyOverlay, nil
}
