package epub

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"
)

func archiveBytes(files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		writer, err := zw.Create(name)
		if err != nil {
			panic(err)
		}
		if _, err := io.WriteString(writer, content); err != nil {
			panic(err)
		}
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func openFiles(t *testing.T, files map[string]string) *Publication {
	t.Helper()
	data := archive(t, files)
	book, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return book
}

func openFilesErr(t *testing.T, files map[string]string) error {
	t.Helper()
	data := archive(t, files)
	_, err := Open(bytes.NewReader(data), int64(len(data)))
	if err == nil {
		t.Fatal("accepted invalid EPUB")
	}
	return err
}

func withOPF(files map[string]string, metadata, manifest, spine, guide string) {
	if metadata != "" {
		metadata = "<metadata>" + metadata + "</metadata>"
	}
	files["OPS/content.opf"] = `<package xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf" unique-identifier="bookid">` +
		metadata + `<manifest>` + manifest + `</manifest><spine>` + spine + `</spine>` + guide + `</package>`
}
