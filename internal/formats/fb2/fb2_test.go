package fb2

import (
	"strings"
	"testing"
)

const sample = `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
 <description><title-info>
  <author><first-name>张三</first-name><last-name>四</last-name></author>
  <book-title>样书</book-title>
 </title-info></description>
 <body>
  <section><title><p>第一章</p></title><p>开篇第一段。</p><p>第二段。</p></section>
  <section><title><p>第二章</p></title><p>后续内容。</p></section>
 </body>
</FictionBook>`

func TestOpen(t *testing.T) {
	doc, err := Open(strings.NewReader(sample), int64(len(sample)))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "样书" || doc.Author != "张三 四" {
		t.Fatalf("meta: %q %q", doc.Title, doc.Author)
	}
	if len(doc.Sections) != 2 || doc.Sections[0].Title != "第一章" {
		t.Fatalf("sections: %+v", doc.Sections)
	}
	if !strings.Contains(doc.Sections[0].Text, "第二段") {
		t.Fatalf("text: %q", doc.Sections[0].Text)
	}
}

func TestRejectsNonFB2(t *testing.T) {
	if _, err := Open(strings.NewReader("<html>no</html>"), 13); err == nil {
		t.Fatal("accepted non-FictionBook")
	}
	if _, err := Open(strings.NewReader("<FictionBook><body/></FictionBook>"), 34); err == nil {
		t.Fatal("accepted empty book")
	}
}

func FuzzOpen(f *testing.F) {
	f.Add([]byte(sample))
	f.Add([]byte("<FictionBook/>"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = Open(strings.NewReader(string(data)), int64(len(data)))
	})
}
