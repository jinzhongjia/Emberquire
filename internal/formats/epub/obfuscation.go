package epub

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"strings"
	"unicode"
)

// ErrDRM marks EPUBs protected by rights management that this reader will
// not decrypt (Adobe ADEPT, Readium LCP, Apple FairPlay and similar).
var ErrDRM = errors.New("EPUB is protected by DRM")

const (
	idpfAlgorithm   = "http://www.idpf.org/2008/embedding"
	adobeAlgorithm  = "http://ns.adobe.com/pdf/enc#RC"
	idpfXORBytes    = 1040
	adobeXORBytes   = 1024
	adobeKeyBytes   = 16
	encryptionXML   = "META-INF/encryption.xml"
	maxEncryptEntry = 1000
)

type obfuscation struct {
	algorithm string
	key       []byte
}

func (o obfuscation) apply(data []byte) {
	limit := len(data)
	switch o.algorithm {
	case idpfAlgorithm:
		if limit > idpfXORBytes {
			limit = idpfXORBytes
		}
	case adobeAlgorithm:
		if limit > adobeXORBytes {
			limit = adobeXORBytes
		}
	default:
		return
	}
	if len(o.key) == 0 {
		return
	}
	for i := 0; i < limit; i++ {
		data[i] ^= o.key[i%len(o.key)]
	}
}

func hasRightsFile(files map[string]*zip.File) bool {
	for _, name := range []string{"META-INF/rights.xml", "META-INF/license.lcpl", "license.lcpl"} {
		if _, exists := files[name]; exists {
			return true
		}
	}
	return false
}

func (p *Publication) loadEncryption() error {
	if _, exists := p.files[encryptionXML]; !exists {
		return nil
	}
	data, err := p.readRaw(encryptionXML)
	if err != nil {
		return err
	}
	entries, err := parseEncryption(data)
	if err != nil {
		return err
	}
	if p.obfuscated == nil {
		p.obfuscated = make(map[string]obfuscation)
	}
	for _, entry := range entries {
		name, err := resolveContainerPath(entry.uri)
		if err != nil {
			return err
		}
		if _, exists := p.files[name]; !exists {
			return fmt.Errorf("EPUB encrypted resource missing: %s", name)
		}
		var key []byte
		switch entry.algorithm {
		case idpfAlgorithm:
			key, err = idpfKey(p.Metadata.Identifier)
		case adobeAlgorithm:
			key, err = adobeKey(p.Metadata.Identifier)
		default:
			return fmt.Errorf("%w: unsupported encryption algorithm %q", ErrDRM, entry.algorithm)
		}
		if err != nil {
			return err
		}
		p.obfuscated[name] = obfuscation{algorithm: entry.algorithm, key: key}
	}
	return nil
}

type encryptionEntry struct {
	algorithm string
	uri       string
}

func parseEncryption(data []byte) ([]encryptionEntry, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var entries []encryptionEntry
	var current *encryptionEntry
	inData := false
	depth, tokens := 0, 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse EPUB encryption: %w", err)
		}
		tokens++
		if tokens > maxXMLTokens {
			return nil, errors.New("EPUB encryption.xml is too complex")
		}
		switch t := token.(type) {
		case xml.StartElement:
			depth++
			if depth > maxXMLDepth {
				return nil, errors.New("EPUB encryption.xml nesting is too deep")
			}
			switch t.Name.Local {
			case "EncryptedData":
				if inData {
					return nil, errors.New("malformed EPUB encryption.xml")
				}
				if len(entries) >= maxEncryptEntry {
					return nil, errors.New("EPUB encryption.xml has too many entries")
				}
				inData = true
				current = &encryptionEntry{}
			case "EncryptionMethod":
				algorithm := strings.TrimSpace(attrValue(t, "Algorithm"))
				if algorithm != idpfAlgorithm && algorithm != adobeAlgorithm {
					return nil, fmt.Errorf("%w: unsupported encryption algorithm %q", ErrDRM, algorithm)
				}
				if inData && current != nil {
					current.algorithm = algorithm
				}
			case "CipherReference":
				if inData && current != nil {
					current.uri = attrValue(t, "URI")
				}
			}
		case xml.EndElement:
			depth--
			if t.Name.Local == "EncryptedData" && inData {
				entries = append(entries, *current)
				current = nil
				inData = false
			}
		}
	}
	for _, entry := range entries {
		if entry.algorithm == "" {
			return nil, fmt.Errorf("%w: encrypted resource has no encryption method", ErrDRM)
		}
		if entry.uri == "" {
			return nil, errors.New("EPUB encryption entry is missing a resource")
		}
	}
	return entries, nil
}

func resolveContainerPath(raw string) (string, error) {
	ref, err := url.Parse(raw)
	if err != nil || ref.IsAbs() || ref.Host != "" || ref.RawQuery != "" || ref.Fragment != "" ||
		strings.HasPrefix(ref.Path, "/") || strings.ContainsAny(ref.Path, "\\\x00") {
		return "", errors.New("invalid EPUB encryption resource path")
	}
	unescaped, err := url.PathUnescape(ref.Path)
	if err != nil || strings.HasPrefix(unescaped, "/") || strings.ContainsAny(unescaped, "\\\x00") {
		return "", errors.New("invalid EPUB encryption resource path")
	}
	name := path.Clean(unescaped)
	if !fs.ValidPath(name) {
		return "", errors.New("invalid EPUB encryption resource path")
	}
	return name, nil
}

func idpfKey(identifier string) ([]byte, error) {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, identifier)
	if cleaned == "" {
		return nil, errors.New("EPUB font obfuscation requires a unique identifier")
	}
	sum := sha1.Sum([]byte(cleaned))
	return sum[:], nil
}

func adobeKey(identifier string) ([]byte, error) {
	value := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, identifier)
	if len(value) >= 9 && strings.EqualFold(value[:9], "urn:uuid:") {
		value = value[9:]
	}
	value = strings.ReplaceAll(value, "-", "")
	if len(value) != adobeKeyBytes*2 {
		return nil, errors.New("invalid EPUB unique identifier for Adobe font obfuscation")
	}
	key, err := hex.DecodeString(value)
	if err != nil || len(key) != adobeKeyBytes {
		return nil, errors.New("invalid EPUB unique identifier for Adobe font obfuscation")
	}
	return key, nil
}
