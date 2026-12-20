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
)

const MaxResourceBytes = 16 << 20
const maxExpandedBytes = 512 << 20
const maxEntries = 10000

type Publication struct {
	Title    string
	Author   string
	Language string
	Spine    []string
	TOC      []TOCEntry
	cover    string
	files    map[string]*zip.File
	media    map[string]string
}

type TOCEntry struct {
	Label string
	Index int
	Depth int
}

type packageDocument struct {
	XMLName  xml.Name `xml:"package"`
	Metadata struct {
		Title    string   `xml:"title"`
		Creators []string `xml:"creator"`
		Language string   `xml:"language"`
		Metas    []struct {
			Name    string `xml:"name,attr"`
			Content string `xml:"content,attr"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest []struct {
		ID         string `xml:"id,attr"`
		Href       string `xml:"href,attr"`
		MediaType  string `xml:"media-type,attr"`
		Properties string `xml:"properties,attr"`
	} `xml:"manifest>item"`
	Spine struct {
		TOC  string `xml:"toc,attr"`
		Refs []struct {
			ID string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func Open(reader io.ReaderAt, size int64) (*Publication, error) {
	archive, err := zip.NewReader(reader, size)
	if err != nil {
		return nil, fmt.Errorf("open EPUB: %w", err)
	}
	if len(archive.File) > maxEntries {
		return nil, errors.New("EPUB contains too many entries")
	}
	book := &Publication{files: make(map[string]*zip.File), media: make(map[string]string)}
	var expanded uint64
	for _, file := range archive.File {
		name := strings.TrimSuffix(file.Name, "/")
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
			return nil, errors.New("invalid EPUB resource path")
		}
		if _, exists := book.files[file.Name]; exists {
			return nil, errors.New("duplicate EPUB resource")
		}
		if file.UncompressedSize64 > MaxResourceBytes {
			return nil, errors.New("EPUB resource exceeds size limit")
		}
		expanded += file.UncompressedSize64
		if expanded > maxExpandedBytes {
			return nil, errors.New("expanded EPUB exceeds size limit")
		}
		book.files[file.Name] = file
	}
	mime, err := book.read("mimetype")
	if err != nil || string(mime) != "application/epub+zip" {
		return nil, errors.New("invalid EPUB mimetype")
	}
	if _, encrypted := book.files["META-INF/encryption.xml"]; encrypted {
		return nil, errors.New("encrypted or obfuscated EPUB resources are not supported")
	}
	data, err := book.read("META-INF/container.xml")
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
	if err := xml.Unmarshal(data, &container); err != nil {
		return nil, fmt.Errorf("parse EPUB container: %w", err)
	}
	var root string
	for _, entry := range container.Roots {
		if entry.Type == "application/oebps-package+xml" {
			root = entry.Path
			break
		}
	}
	if !fs.ValidPath(root) {
		return nil, errors.New("missing or invalid EPUB package path")
	}
	data, err = book.read(root)
	if err != nil {
		return nil, err
	}
	var doc packageDocument
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse EPUB package: %w", err)
	}
	book.Title = strings.TrimSpace(doc.Metadata.Title)
	book.Author = strings.Join(doc.Metadata.Creators, ", ")
	book.Language = strings.TrimSpace(doc.Metadata.Language)
	ids := make(map[string]string)
	var coverID string
	for _, item := range doc.Manifest {
		for _, property := range strings.Fields(item.Properties) {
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
	}
	if coverID == "" {
		for _, meta := range doc.Metadata.Metas {
			if meta.Name == "cover" {
				coverID = meta.Content
				break
			}
		}
	}
	if name, exists := ids[coverID]; exists && coverMedia(book.media[name]) {
		book.cover = name
	}
	for _, ref := range doc.Spine.Refs {
		name, exists := ids[ref.ID]
		if !exists || book.media[name] != "application/xhtml+xml" {
			return nil, errors.New("invalid EPUB spine item")
		}
		book.Spine = append(book.Spine, name)
	}
	if len(book.Spine) == 0 {
		return nil, errors.New("EPUB has no readable chapters")
	}
	book.buildTOC(&doc, ids)
	return book, nil
}

func (p *Publication) MediaType(name string) string { return p.media[name] }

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
	data, err := p.read(name)
	return data, media, err
}

func (p *Publication) read(name string) ([]byte, error) {
	file, exists := p.files[name]
	if !exists {
		return nil, fs.ErrNotExist
	}
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, MaxResourceBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxResourceBytes {
		return nil, errors.New("EPUB resource exceeds size limit")
	}
	return data, nil
}
