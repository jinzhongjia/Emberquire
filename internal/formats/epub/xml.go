package epub

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
)

const maxXMLDepth = 128
const maxXMLTokens = 200000

// checkXML scans an XML document with a non-recursive token decoder before
// handing it to encoding/xml's recursive unmarshaler. It rejects documents
// that nest deeper or contain more tokens than the parser budget allows.
func checkXML(data []byte) error {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	depth, tokens := 0, 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		tokens++
		if tokens > maxXMLTokens {
			return errors.New("XML document is too complex")
		}
		switch token.(type) {
		case xml.StartElement:
			depth++
			if depth > maxXMLDepth {
				return errors.New("XML nesting is too deep")
			}
		case xml.EndElement:
			depth--
		}
	}
}

func decodeXML(data []byte, dst any) error {
	if err := checkXML(data); err != nil {
		return err
	}
	return xml.Unmarshal(data, dst)
}

func attrValue(start xml.StartElement, local string) string {
	for _, attr := range start.Attr {
		if attr.Name.Local == local {
			return attr.Value
		}
	}
	return ""
}
