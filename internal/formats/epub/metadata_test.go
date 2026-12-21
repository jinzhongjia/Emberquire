package epub

import (
	"strings"
	"testing"
)

func TestOPFMetadataRefines(t *testing.T) {
	files := fixture()
	withOPF(files,
		`<dc:title id="t1">副标题</dc:title>`+
			`<dc:title id="t2">主标题</dc:title>`+
			`<meta refines="#t1" property="title-type">subtitle</meta>`+
			`<meta refines="#t1" property="display-seq">2</meta>`+
			`<meta refines="#t2" property="title-type">main</meta>`+
			`<meta refines="#t2" property="display-seq">1</meta>`+
			`<meta refines="#t2" property="file-as">标题, 主</meta>`+
			`<dc:creator id="c1">作者乙</dc:creator>`+
			`<meta refines="#c1" property="role" scheme="marc:relators">aut</meta>`+
			`<meta refines="#c1" property="display-seq">2</meta>`+
			`<dc:creator id="c2">作者甲</dc:creator>`+
			`<meta refines="#c2" property="role" scheme="marc:relators">aut</meta>`+
			`<meta refines="#c2" property="display-seq">1</meta>`+
			`<meta refines="#c2" property="file-as">甲, 作者</meta>`+
			`<dc:creator id="c3">编辑者</dc:creator>`+
			`<meta refines="#c3" property="role">edt</meta>`+
			`<dc:language>zh-CN</dc:language><dc:language>en</dc:language>`+
			`<dc:identifier id="isbn">urn:isbn:other</dc:identifier>`+
			`<dc:identifier id="bookid">urn:uuid:123e4567-e89b-12d3-a456-426614174000</dc:identifier>`+
			`<dc:publisher>出版社</dc:publisher>`+
			`<dc:description>一本书的简介</dc:description>`+
			`<dc:subject>小说</dc:subject><dc:subject>科幻</dc:subject>`+
			`<dc:date>2020-01-02</dc:date>`+
			`<meta property="dcterms:modified">2021-02-03T04:05:06Z</meta>`+
			`<meta property="belongs-to-collection" id="s1">系列甲</meta>`+
			`<meta refines="#s1" property="collection-type">series</meta>`+
			`<meta refines="#s1" property="group-position">3</meta>`,
		`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`+
			`<item id="two" href="second.xhtml" media-type="application/xhtml+xml"/>`,
		`<itemref idref="one"/><itemref idref="two"/>`, "")
	book := openFiles(t, files)
	md := book.Metadata
	if book.Title != "主标题" || md.Title != "主标题" {
		t.Fatalf("main title: %q / %q", book.Title, md.Title)
	}
	if len(md.Titles) != 2 || md.Titles[1].Type != "main" || md.Titles[1].FileAs != "标题, 主" || md.Titles[1].DisplaySeq != 1 || md.Titles[0].Type != "subtitle" || md.Titles[0].DisplaySeq != 2 {
		t.Fatalf("titles: %+v", md.Titles)
	}
	if len(md.Creators) != 3 || md.Creators[0].Role != "aut" || md.Creators[0].DisplaySeq != 2 || md.Creators[1].FileAs != "甲, 作者" || md.Creators[2].Role != "edt" {
		t.Fatalf("creators: %+v", md.Creators)
	}
	if md.Author != "作者甲, 作者乙" || book.Author != "作者甲, 作者乙" || len(md.Authors) != 2 || md.Authors[0] != "作者甲" {
		t.Fatalf("authors: %q %+v", md.Author, md.Authors)
	}
	if md.Language != "zh-CN" || len(md.Languages) != 2 || book.Language != "zh-CN" {
		t.Fatalf("languages: %q %+v", md.Language, md.Languages)
	}
	if md.Identifier != "urn:uuid:123e4567-e89b-12d3-a456-426614174000" || len(md.Identifiers) != 2 || md.Identifiers[0].ID != "isbn" || md.Identifiers[1].Value != md.Identifier {
		t.Fatalf("identifiers: %q %+v", md.Identifier, md.Identifiers)
	}
	if md.Publisher != "出版社" || md.Description != "一本书的简介" || len(md.Subjects) != 2 || md.Subjects[1] != "科幻" {
		t.Fatalf("publishing metadata: %+v", md)
	}
	if md.Date != "2020-01-02" || md.Modified != "2021-02-03T04:05:06Z" || md.Series != "系列甲" || md.SeriesIndex != "3" {
		t.Fatalf("dates/series: %+v", md)
	}
}

func TestOPFMetadataFallbacks(t *testing.T) {
	t.Run("display seq chooses main title", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title id="a">第三</dc:title><meta refines="#a" property="display-seq">3</meta>`+
				`<dc:title id="b">第一</dc:title><meta refines="#b" property="display-seq">1</meta>`+
				`<dc:language>zh</dc:language>`,
			`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`,
			`<itemref idref="one"/>`, "")
		book := openFiles(t, files)
		if book.Metadata.Title != "第一" {
			t.Fatalf("title: %q", book.Metadata.Title)
		}
	})
	t.Run("first title without refinements", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title>甲</dc:title><dc:title>乙</dc:title><dc:language>zh</dc:language>`,
			`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`,
			`<itemref idref="one"/>`, "")
		book := openFiles(t, files)
		if book.Metadata.Title != "甲" || book.Metadata.Author != "" {
			t.Fatalf("metadata: %+v", book.Metadata)
		}
	})
	t.Run("calibre series and all creators", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title>书</dc:title><dc:creator>甲</dc:creator><dc:creator>乙</dc:creator><dc:language>zh</dc:language>`+
				`<meta name="calibre:series" content="Calibre 系列"/><meta name="calibre:series_index" content="2.5"/>`,
			`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`,
			`<itemref idref="one"/>`, "")
		book := openFiles(t, files)
		if book.Metadata.Author != "甲, 乙" || book.Metadata.Series != "Calibre 系列" || book.Metadata.SeriesIndex != "2.5" {
			t.Fatalf("metadata: %+v", book.Metadata)
		}
	})
	t.Run("invalid display-seq ignored", func(t *testing.T) {
		files := fixture()
		withOPF(files,
			`<dc:title id="a">第一</dc:title><meta refines="#a" property="display-seq">oops</meta><dc:language>zh</dc:language>`,
			`<item id="one" href="chapters/第一章.xhtml" media-type="application/xhtml+xml"/>`,
			`<itemref idref="one"/>`, "")
		book := openFiles(t, files)
		if book.Metadata.Title != "第一" || book.Metadata.Titles[0].DisplaySeq != 0 {
			t.Fatalf("metadata: %+v", book.Metadata)
		}
	})
}

func TestOPFMetadataRejectsMalformed(t *testing.T) {
	t.Run("invalid xml", func(t *testing.T) {
		files := fixture()
		files["OPS/content.opf"] = `<package><metadata>`
		if err := openFilesErr(t, files); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("deep nesting", func(t *testing.T) {
		files := fixture()
		files["OPS/content.opf"] = `<package>` + strings.Repeat("<x>", 300) + strings.Repeat("</x>", 300) + `</package>`
		if err := openFilesErr(t, files); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("oversized xml", func(t *testing.T) {
		files := fixture()
		files["OPS/content.opf"] = strings.Repeat(" ", MaxResourceBytes+1)
		err := openFilesErr(t, files)
		if !strings.Contains(err.Error(), "size limit") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
