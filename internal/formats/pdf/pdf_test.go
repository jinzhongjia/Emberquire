package pdf

import (
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	for _, test := range []struct {
		data  string
		valid bool
	}{
		{"%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n", true},
		{"this is not a PDF", false},
		{"%PDF-1.7\ntruncated", false},
	} {
		err := Validate(strings.NewReader(test.data), int64(len(test.data)))
		if (err == nil) != test.valid {
			t.Errorf("valid=%v, error=%v", test.valid, err)
		}
	}
}
