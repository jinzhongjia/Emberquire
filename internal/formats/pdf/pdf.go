package pdf

import (
	"bytes"
	"errors"
	"io"
)

func Validate(reader io.ReaderAt, size int64) error {
	if size < 12 {
		return errors.New("invalid PDF header")
	}
	header := make([]byte, 8)
	if _, err := reader.ReadAt(header, 0); err != nil {
		return err
	}
	if !bytes.HasPrefix(header, []byte("%PDF-")) || header[5] < '1' || header[5] > '2' || header[6] != '.' || header[7] < '0' || header[7] > '9' {
		return errors.New("invalid PDF header")
	}
	tailSize := min(size, 1024)
	tail := make([]byte, tailSize)
	if _, err := reader.ReadAt(tail, size-tailSize); err != nil {
		return err
	}
	if !bytes.Contains(tail, []byte("%%EOF")) {
		return errors.New("PDF appears truncated")
	}
	return nil
}
