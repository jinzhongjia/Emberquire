package epub

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"strings"
	"sync"

	"emberquire/internal/epubcfi"
)

const MaxResourceBytes = 16 << 20
const MaxMediaResourceBytes = 512 << 20
const maxExpandedBytes = 512 << 20
const maxEntries = 10000
const maxFallbackDepth = 16

func isMediaType(media string) bool {
	return strings.HasPrefix(media, "audio/") || strings.HasPrefix(media, "video/")
}

type Publication struct {
	Title      string
	Author     string
	Language   string
	Spine      []string
	SpineItems []SpineItem
	TOC        []TOCEntry
	Landmarks  []TOCEntry
	PageList   []TOCEntry
	Metadata   Metadata
	Rendition  Rendition
	Manifest   []ManifestItem
	cover      string
	root       string
	files      map[string]*zip.File
	media      map[string]string
	obfuscated map[string]obfuscation
	overlayMu  sync.Mutex
	overlays   map[int]*MediaOverlay
	overlayErr map[int]error
}

type TOCEntry struct {
	Label    string
	Index    int
	Depth    int
	Fragment string
	Type     string
}

type rawTitle struct {
	ID    string `xml:"id,attr"`
	Value string `xml:",chardata"`
}

type rawCreator struct {
	ID    string `xml:"id,attr"`
	Value string `xml:",chardata"`
}

type rawIdentifier struct {
	ID     string `xml:"id,attr"`
	Scheme string `xml:"scheme,attr"`
	Value  string `xml:",chardata"`
}

type rawDate struct {
	Value string `xml:",chardata"`
}

type rawMeta struct {
	ID       string `xml:"id,attr"`
	Refines  string `xml:"refines,attr"`
	Property string `xml:"property,attr"`
	Scheme   string `xml:"scheme,attr"`
	Name     string `xml:"name,attr"`
	Content  string `xml:"content,attr"`
	Value    string `xml:",chardata"`
}

type rawMetadata struct {
	Titles       []rawTitle      `xml:"title"`
	Creators     []rawCreator    `xml:"creator"`
	Languages    []string        `xml:"language"`
	Identifiers  []rawIdentifier `xml:"identifier"`
	Publishers   []string        `xml:"publisher"`
	Descriptions []string        `xml:"description"`
	Subjects     []string        `xml:"subject"`
	Dates        []rawDate       `xml:"date"`
	Metas        []rawMeta       `xml:"meta"`
}

type rawManifestItem struct {
	ID           string `xml:"id,attr"`
	Href         string `xml:"href,attr"`
	MediaType    string `xml:"media-type,attr"`
	Properties   string `xml:"properties,attr"`
	Fallback     string `xml:"fallback,attr"`
	MediaOverlay string `xml:"media-overlay,attr"`
}

type rawSpineRef struct {
	ID         string `xml:"id,attr"`
	IDRef      string `xml:"idref,attr"`
	Linear     string `xml:"linear,attr"`
	Properties string `xml:"properties,attr"`
}

type rawGuideRef struct {
	Type  string `xml:"type,attr"`
	Title string `xml:"title,attr"`
	Href  string `xml:"href,attr"`
}

type packageDocument struct {
	XMLName          xml.Name          `xml:"package"`
	UniqueIdentifier string            `xml:"unique-identifier,attr"`
	Metadata         rawMetadata       `xml:"metadata"`
	Manifest         []rawManifestItem `xml:"manifest>item"`
	Spine            struct {
		TOC                      string        `xml:"toc,attr"`
		PageProgressionDirection string        `xml:"page-progression-direction,attr"`
		Refs                     []rawSpineRef `xml:"itemref"`
	} `xml:"spine"`
	Guide []rawGuideRef `xml:"guide>reference"`
}

func Open(reader io.ReaderAt, size int64) (*Publication, error) {
	archive, err := zip.NewReader(reader, size)
	if err != nil {
		return nil, fmt.Errorf("open EPUB: %w", err)
	}
	if len(archive.File) > maxEntries {
		return nil, errors.New("EPUB contains too many entries")
	}
	book := &Publication{
		files:      make(map[string]*zip.File),
		media:      make(map[string]string),
		obfuscated: make(map[string]obfuscation),
	}
	var expanded uint64
	for _, file := range archive.File {
		name := strings.TrimSuffix(file.Name, "/")
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
			return nil, errors.New("invalid EPUB resource path")
		}
		if _, exists := book.files[file.Name]; exists {
			return nil, errors.New("duplicate EPUB resource")
		}
		// Media resources (audio/video declared in the manifest) may be
		// up to MaxMediaResourceBytes; every other entry stays bounded by
		// MaxResourceBytes. Classification happens once the manifest is
		// read below, so only the absolute per-entry ceiling is checked
		// here.
		if file.UncompressedSize64 > MaxMediaResourceBytes {
			return nil, errors.New("EPUB resource exceeds size limit")
		}
		expanded += file.UncompressedSize64
		if expanded > MaxMediaResourceBytes+maxExpandedBytes {
			return nil, errors.New("expanded EPUB exceeds size limit")
		}
		book.files[file.Name] = file
	}
	mime, err := book.readRaw("mimetype")
	if err != nil || string(mime) != "application/epub+zip" {
		return nil, errors.New("invalid EPUB mimetype")
	}
	if hasRightsFile(book.files) {
		return nil, fmt.Errorf("%w: rights management file present", ErrDRM)
	}
	data, err := book.readRaw("META-INF/container.xml")
	if err != nil {
		return nil, err
	}
	var container struct {
		XMLName xml.Name `xml:"container"`
		Roots   []struct {
			Path string `xml:"full-path,attr"`
			Type string `xml:"media-type,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := decodeXML(data, &container); err != nil {
		return nil, fmt.Errorf("parse EPUB container: %w", err)
	}
	var root string
	for _, entry := range container.Roots {
		if entry.Type == "application/oebps-package+xml" {
			root = entry.Path
			break
		}
	}
	if !fs.ValidPath(root) || strings.ContainsAny(root, "\\\x00") {
		return nil, errors.New("missing or invalid EPUB package path")
	}
	data, err = book.readRaw(root)
	if err != nil {
		return nil, err
	}
	var doc packageDocument
	if err := decodeXML(data, &doc); err != nil {
		return nil, fmt.Errorf("parse EPUB package: %w", err)
	}
	pkgSpine, pkgSpineErr := epubcfi.ParsePackageXML(data)
	book.root = root
	book.Metadata = buildMetadata(&doc)
	book.Title = book.Metadata.Title
	book.Author = book.Metadata.Author
	book.Language = book.Metadata.Language
	ids := make(map[string]string)
	itemsByID := make(map[string]ManifestItem)
	var coverID string
	for _, item := range doc.Manifest {
		properties := strings.Fields(item.Properties)
		for _, property := range properties {
			if property == "cover-image" {
				coverID = item.ID
			}
		}
		if item.ID == "" || ids[item.ID] != "" {
			return nil, errors.New("missing or duplicate EPUB manifest ID")
		}
		ref, err := url.Parse(item.Href)
		if err != nil || ref.IsAbs() || ref.Host != "" || ref.RawQuery != "" || strings.HasPrefix(ref.Path, "/") || strings.ContainsAny(ref.Path, "\\\x00") {
			return nil, errors.New("invalid EPUB manifest URL")
		}
		name := path.Join(path.Dir(root), ref.Path)
		if !fs.ValidPath(name) {
			return nil, errors.New("EPUB manifest escapes publication")
		}
		if _, exists := book.files[name]; !exists {
			return nil, fmt.Errorf("EPUB resource missing: %s", name)
		}
		ids[item.ID] = name
		book.media[name] = item.MediaType
		manifestItem := ManifestItem{
			ID:           item.ID,
			Href:         item.Href,
			Path:         name,
			MediaType:    item.MediaType,
			Properties:   properties,
			Fallback:     item.Fallback,
			MediaOverlay: item.MediaOverlay,
		}
		book.Manifest = append(book.Manifest, manifestItem)
		itemsByID[item.ID] = manifestItem
	}
	for _, item := range book.Manifest {
		if item.Fallback != "" {
			if _, exists := itemsByID[item.Fallback]; !exists {
				return nil, errors.New("invalid EPUB manifest fallback")
			}
		}
		if item.MediaOverlay != "" {
			overlay, exists := itemsByID[item.MediaOverlay]
			if !exists || overlay.MediaType != "application/smil+xml" {
				return nil, errors.New("invalid EPUB media-overlay")
			}
		}
	}
	if err := book.checkResourceBudgets(archive); err != nil {
		return nil, err
	}
	if err := book.loadEncryption(); err != nil {
		return nil, err
	}
	if coverID == "" {
		for _, meta := range doc.Metadata.Metas {
			if strings.TrimSpace(meta.Name) == "cover" {
				coverID = strings.TrimSpace(meta.Content)
				break
			}
		}
	}
	if name, exists := ids[coverID]; exists && coverMedia(book.media[name]) {
		book.cover = name
	}
	book.Rendition = parseRendition(&doc)
	for refIndex, ref := range doc.Spine.Refs {
		item, exists := itemsByID[ref.IDRef]
		if !exists {
			return nil, errors.New("invalid EPUB spine item")
		}
		resolved, err := resolveSpineFallback(item, itemsByID)
		if err != nil {
			return nil, err
		}
		book.Spine = append(book.Spine, resolved.Path)
		linear := !strings.EqualFold(strings.TrimSpace(ref.Linear), "no")
		properties := strings.Fields(ref.Properties)
		spineItem := SpineItem{
			Path:        resolved.Path,
			MediaType:   resolved.MediaType,
			Linear:      linear,
			Properties:  properties,
			Layout:      book.Rendition.Layout,
			Orientation: book.Rendition.Orientation,
			Spread:      book.Rendition.Spread,
			Flow:        book.Rendition.Flow,
			Viewport:    book.Rendition.Viewport,
			SpineStep:   6,
			ItemRefStep: 2 * (refIndex + 1),
			ItemRefID:   ref.ID,
		}
		if pkgSpineErr == nil && pkgSpine != nil && refIndex < len(pkgSpine.Refs) {
			spineItem.SpineStep = pkgSpine.SpineStep
			spineItem.ItemRefStep = pkgSpine.Refs[refIndex].Step
			if pkgSpine.Refs[refIndex].ID != "" {
				spineItem.ItemRefID = pkgSpine.Refs[refIndex].ID
			}
		}
		applySpineProperties(&spineItem, properties)
		book.SpineItems = append(book.SpineItems, spineItem)
	}
	if len(book.Spine) == 0 {
		return nil, errors.New("EPUB has no readable chapters")
	}
	book.buildTOC(&doc, ids)
	return book, nil
}

func resolveSpineFallback(item ManifestItem, items map[string]ManifestItem) (ManifestItem, error) {
	visited := make(map[string]bool)
	for depth := 0; depth <= maxFallbackDepth; depth++ {
		if visited[item.ID] {
			return ManifestItem{}, errors.New("EPUB spine fallback cycle")
		}
		visited[item.ID] = true
		if item.MediaType == "application/xhtml+xml" || item.MediaType == "image/svg+xml" {
			return item, nil
		}
		if item.Fallback == "" {
			return ManifestItem{}, errors.New("invalid EPUB spine item")
		}
		next, exists := items[item.Fallback]
		if !exists {
			return ManifestItem{}, errors.New("invalid EPUB spine fallback")
		}
		item = next
	}
	return ManifestItem{}, errors.New("EPUB spine fallback chain is too deep")
}

func (p *Publication) MediaType(name string) string { return p.media[name] }

// checkResourceBudgets applies the per-class resource limits once the
// manifest is known: ordinary resources stay at 16 MiB each and 512 MiB
// total, while manifest audio/video items may be 512 MiB each (512 MiB
// total media).
func (p *Publication) checkResourceBudgets(archive *zip.Reader) error {
	var ordinary, media uint64
	for _, file := range archive.File {
		name := strings.TrimSuffix(file.Name, "/")
		size := file.UncompressedSize64
		if mediaType, manifest := p.media[name]; manifest && isMediaType(mediaType) {
			if size > MaxMediaResourceBytes {
				return errors.New("EPUB media resource exceeds size limit")
			}
			media += size
			if media > MaxMediaResourceBytes {
				return errors.New("EPUB media resources exceed total size limit")
			}
			continue
		}
		if size > MaxResourceBytes {
			return errors.New("EPUB resource exceeds size limit")
		}
		ordinary += size
		if ordinary > maxExpandedBytes {
			return errors.New("expanded EPUB exceeds size limit")
		}
	}
	return nil
}

func (p *Publication) Cover() ([]byte, string, error) {
	if p.cover == "" {
		return nil, "", fs.ErrNotExist
	}
	return p.Resource(p.cover)
}

func coverMedia(media string) bool {
	switch media {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

func (p *Publication) Resource(name string) ([]byte, string, error) {
	media, exists := p.media[name]
	if !exists {
		return nil, "", fs.ErrNotExist
	}
	data, err := p.readWithLimit(name, MaxResourceBytes, "EPUB resource exceeds size limit")
	return data, media, err
}

// MediaResource returns a manifest audio/video resource up to
// MaxMediaResourceBytes (512 MiB).
func (p *Publication) MediaResource(name string) ([]byte, string, error) {
	media, exists := p.media[name]
	if !exists || !isMediaType(media) {
		return nil, "", fs.ErrNotExist
	}
	data, err := p.readWithLimit(name, MaxMediaResourceBytes, "EPUB media resource exceeds size limit")
	return data, media, err
}

// CopyMedia streams a manifest audio/video resource to w, enforcing the
// 512 MiB media ceiling without buffering the whole resource. Obfuscated
// prefixes are de-obfuscated as they pass.
func (p *Publication) CopyMedia(name string, w io.Writer) (string, error) {
	media, exists := p.media[name]
	if !exists || !isMediaType(media) {
		return "", fs.ErrNotExist
	}
	file, exists := p.files[name]
	if !exists {
		return "", fs.ErrNotExist
	}
	reader, err := file.Open()
	if err != nil {
		return "", err
	}
	defer reader.Close()
	obf, hasObf := p.obfuscated[name]
	obfLimit := obf.length()
	var total int64
	buf := make([]byte, 32*1024)
	for {
		n, rerr := reader.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > MaxMediaResourceBytes {
				return "", errors.New("EPUB media resource exceeds size limit")
			}
			chunk := buf[:n]
			if hasObf {
				start := total - int64(n)
				for i := range chunk {
					off := start + int64(i)
					if off >= int64(obfLimit) {
						break
					}
					if len(obf.key) > 0 {
						chunk[i] ^= obf.key[off%int64(len(obf.key))]
					}
				}
			}
			if _, werr := w.Write(chunk); werr != nil {
				return "", werr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return "", rerr
		}
	}
	return media, nil
}

func (o obfuscation) length() int {
	switch o.algorithm {
	case idpfAlgorithm:
		return idpfXORBytes
	case adobeAlgorithm:
		return adobeXORBytes
	}
	return 0
}

func (p *Publication) read(name string) ([]byte, error) {
	return p.readWithLimit(name, MaxResourceBytes, "EPUB resource exceeds size limit")
}

func (p *Publication) readWithLimit(name string, limit int, limitErr string) ([]byte, error) {
	data, err := p.readRawLimit(name, limit, limitErr)
	if err != nil {
		return nil, err
	}
	if obfuscation, exists := p.obfuscated[name]; exists {
		obfuscation.apply(data)
	}
	return data, nil
}

func (p *Publication) readRaw(name string) ([]byte, error) {
	return p.readRawLimit(name, MaxResourceBytes, "EPUB resource exceeds size limit")
}

func (p *Publication) readRawLimit(name string, limit int, limitErr string) ([]byte, error) {
	file, exists := p.files[name]
	if !exists {
		return nil, fs.ErrNotExist
	}
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New(limitErr)
	}
	return data, nil
}
