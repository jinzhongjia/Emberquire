package ui

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"emberquire/internal/render"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// vertical punctuation mapping: CJK punctuation that changes shape or
// position when set upright in vertical writing maps to its vertical
// presentation form. Fonts that support the OpenType vert feature also get
// "vert" requested on upright runs.
var verticalPunct = map[rune]rune{
	'，': 0xFE10, // ︐
	'、': 0xFE11, // ︑
	'。': 0xFE12, // ︒
	'：': 0xFE13, // ︓
	'；': 0xFE14, // ︔
	'！': 0xFE15, // ︕
	'？': 0xFE16, // ︖
	'…': 0xFE19, // ︙
	'—': 0xFE31, // ︱
	'（': 0xFE35, // ︵
	'）': 0xFE36, // ︶
	'〔': 0xFE39, // ︹
	'〕': 0xFE3A, // ︺
	'【': 0xFE3B, // ︻
	'】': 0xFE3C, // ︼
	'《': 0xFE3D, // ︽
	'》': 0xFE3E, // ︾
	'〈': 0xFE3F, // ︿
	'〉': 0xFE40, // ﹀
	'「': 0xFE41, // ﹁
	'」': 0xFE42, // ﹂
	'『': 0xFE43, // ﹃
	'』': 0xFE44, // ﹄
}

func verticalPunctuation(r rune) rune {
	if mapped, ok := verticalPunct[r]; ok {
		return mapped
	}
	return r
}

// splitGraphemes splits s into grapheme clusters: combining marks and
// variation selectors stay with their base, ZWJ joins the next rune, and
// CRLF is one newline cluster.
func splitGraphemes(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	var b strings.Builder
	runes := []rune(s)
	joinNext := false
	prevZWJ := false
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\r' {
			if i+1 < len(runes) && runes[i+1] == '\n' {
				flush()
				out = append(out, "\n")
				i++
				prevZWJ = false
				joinNext = false
				continue
			}
			r = '\n'
		}
		if r == '\n' {
			flush()
			out = append(out, "\n")
			prevZWJ = false
			joinNext = false
			continue
		}
		if b.Len() > 0 {
			base := b.String()
			if joinNext || prevZWJ || isGraphemeExtend(r) || isRegionalIndicatorContinuation(base, r) {
				b.WriteRune(r)
				joinNext = false
				prevZWJ = r == 0x200D
				continue
			}
		}
		if b.Len() > 0 {
			flush()
		}
		b.WriteRune(r)
		prevZWJ = r == 0x200D
		joinNext = false
	}
	flush()
	return out
}

func isGraphemeExtend(r rune) bool {
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
		return true
	}
	if r >= 0xFE00 && r <= 0xFE0F || r >= 0xE0100 && r <= 0xE01EF || r >= 0x1F3FB && r <= 0x1F3FF {
		return true
	}
	return false
}

func isRegionalIndicatorContinuation(base string, r rune) bool {
	if r < 0x1F1E6 || r > 0x1F1FF {
		return false
	}
	rs := []rune(base)
	n := 0
	for i := len(rs) - 1; i >= 0; i-- {
		if rs[i] >= 0x1F1E6 && rs[i] <= 0x1F1FF {
			n++
		} else {
			break
		}
	}
	return n%2 == 1
}

type verticalCellKind uint8

const (
	vCellChar verticalCellKind = iota
	vCellRotated
	vCellCombined
	vCellSpace
)

type verticalTextStyle struct {
	Family   string
	Size     float32
	Weight   int
	Italic   bool
	Lang     string
	Color    mygostyle.Color
	Features string
	Code     bool
	Link     bool
	Note     bool
	Href     *render.NativeLink
}

type verticalCell struct {
	Kind             verticalCellKind
	Text             string
	Advance          float32
	Cross            float32
	Style            verticalTextStyle
	Ruby             []string
	RubyWidth        float32
	RubyGroupAdvance float32
	glyphs           []ui.Glyph
	glyphKey         string
	RuneStart        int // -1 for generated cells (list markers/indent)
	RuneEnd          int
}

type verticalLine struct {
	Cells     []verticalCell
	Width     float32
	Image     *render.NativeBlock
	ImageAt   int
	BlockAt   int
	RuneStart int
	RuneEnd   int
	HasRunes  bool
}

type verticalPage struct {
	Lines []verticalLine
}

type verticalConfig struct {
	Family       string
	BaseSize     float32
	Leading      float32
	ColumnHeight float32
	PageWidth    float32
	Fg           mygostyle.Color
	Muted        mygostyle.Color
	Accent       mygostyle.Color
}

type verticalLayout struct {
	Pages        []verticalPage
	Lines        []verticalLine
	LinePitch    float32
	LinesPerPage int
	PageOfBlock  map[int]int
}

type vBuilder struct {
	cfg      verticalConfig
	lines    []verticalLine
	cur      verticalLine
	used     float32
	blockAt  int
	curBlock int
	pending  bool
}

func (b *vBuilder) linePitch() float32 {
	lead := b.cfg.Leading
	if lead < 1.15 || math.IsNaN(float64(lead)) {
		lead = 1.55
	}
	if lead > 2.6 {
		lead = 2.6
	}
	return b.cfg.BaseSize * lead
}

func (b *vBuilder) flushLine() {
	if len(b.cur.Cells) == 0 && b.cur.Image == nil {
		return
	}
	width := float32(0)
	hasRunes := false
	runeStart, runeEnd := 0, 0
	for _, c := range b.cur.Cells {
		if w := c.Cross + c.RubyWidth; w > width {
			width = w
		}
		if c.RuneStart >= 0 {
			if !hasRunes {
				runeStart = c.RuneStart
				hasRunes = true
			}
			if c.RuneEnd > runeEnd {
				runeEnd = c.RuneEnd
			}
		}
	}
	b.cur.Width = width
	b.cur.HasRunes = hasRunes
	if hasRunes {
		b.cur.RuneStart = runeStart
		b.cur.RuneEnd = runeEnd
	}
	if b.cur.BlockAt == 0 {
		b.cur.BlockAt = b.curBlock
	}
	b.lines = append(b.lines, b.cur)
	b.cur = verticalLine{}
	b.used = 0
}

func (b *vBuilder) place(cell verticalCell) {
	maxH := b.cfg.ColumnHeight
	if maxH <= 0 {
		maxH = 100000
	}
	// Basic line breaking: a cell taller than the remaining column starts a
	// new vertical line. Closing punctuation may hang slightly at the column
	// end; opening punctuation moves with the next cell to the new line.
	if len(b.cur.Cells) > 0 && b.used+cell.Advance > maxH+0.01 {
		if isClosingVerticalPunct(cell.Text) && b.used+cell.Advance <= maxH+cell.Style.Size*0.6 {
			b.cur.Cells = append(b.cur.Cells, cell)
			b.used += cell.Advance
			return
		}
		var moved *verticalCell
		if last := &b.cur.Cells[len(b.cur.Cells)-1]; isOpeningVerticalPunct(last.Text) {
			copyCell := *last
			moved = &copyCell
			b.cur.Cells = b.cur.Cells[:len(b.cur.Cells)-1]
			b.used -= last.Advance
		}
		b.flushLine()
		if moved != nil {
			b.cur.Cells = append(b.cur.Cells, *moved)
			b.used += moved.Advance
		}
	}
	b.cur.Cells = append(b.cur.Cells, cell)
	b.used += cell.Advance
}

func isOpeningVerticalPunct(s string) bool {
	for _, r := range s {
		switch r {
		case '（', '「', '『', '《', '〈', '【', '〔', '︵', '﹁', '﹃', '︽', '︿', '︻', '︹':
			return true
		}
		break
	}
	return false
}

func isClosingVerticalPunct(s string) bool {
	for _, r := range s {
		switch r {
		case '）', '」', '』', '》', '〉', '】', '〕', '、', '。', '，', '．', '：', '；', '！', '？',
			'︶', '﹂', '﹄', '︾', '﹀', '︼', '︺', '︑', '︒', '︐', '︓', '︔', '︕', '︖':
			return true
		}
		break
	}
	return false
}

func isVerticalSpaceCluster(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\u3000' {
			return false
		}
	}
	return true
}

func isVerticalNewline(s string) bool { return s == "\n" || s == "\r\n" }

func isRotatedRune(r rune) bool {
	if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
		return true
	}
	if r >= 0x00C0 && r <= 0x024F || r >= 0x0370 && r <= 0x052F {
		return true
	}
	switch r {
	case ' ', '.', ',', ':', ';', '!', '?', '\'', '"', '(', ')', '[', ']', '{', '}', '<', '>', '-', '_', '/', '\\', '&', '@', '#', '%', '*', '+', '=', '~', '`', '^', '$', '|':
		return true
	}
	return false
}

func isRotatedCluster(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError || r == 0 {
		return false
	}
	if r == 0x3000 { // ideographic space stays upright
		return false
	}
	if r >= 0xFF01 && r <= 0xFF5E { // fullwidth ASCII upright
		return false
	}
	return isRotatedRune(r)
}

func combiningDigitsLimit(mode string) int {
	fields := strings.Fields(strings.TrimSpace(mode))
	if len(fields) == 2 && fields[0] == "digits" {
		var n int
		for _, r := range fields[1] {
			if r < '0' || r > '9' {
				return 2
			}
			n = n*10 + int(r-'0')
		}
		if n >= 1 && n <= 4 {
			return n
		}
	}
	return 2
}

func parseVerticalColor(raw string, fallback mygostyle.Color) mygostyle.Color {
	if c, ok := parseNativeColor(raw); ok {
		return c
	}
	return fallback
}

func vStyleFor(block render.NativeBlock, sp *render.NativeSpan, cfg verticalConfig, size float32, base mygostyle.Color) verticalTextStyle {
	fam := cfg.Family
	if block.FontFamily != "" {
		fam = block.FontFamily
	}
	st := verticalTextStyle{Family: fam, Size: size, Color: base, Lang: block.Lang}
	if block.Bold {
		st.Weight = 700
	}
	st.Italic = block.Italic
	if sp == nil {
		if block.TextColor != "" {
			st.Color = parseVerticalColor(block.TextColor, base)
		}
		return st
	}
	if sp.FontFamily != "" {
		st.Family = sp.FontFamily
	}
	if sp.Bold {
		st.Weight = 700
	}
	if sp.Italic {
		st.Italic = true
	}
	if sp.Lang != "" {
		st.Lang = sp.Lang
	}
	if sp.Color != "" {
		st.Color = parseVerticalColor(sp.Color, base)
	}
	if sp.Code {
		st.Code = true
		st.Size = size * 0.86
		if sp.FontFamily == "" {
			st.Family = nativeFontFamily("mono")
		}
	}
	if sp.Link {
		st.Link = true
		st.Note = sp.Note
		if sp.Href != nil {
			link := *sp.Href
			st.Href = &link
		}
		if sp.Color == "" {
			st.Color = cfg.Accent
		}
	}
	if sp.Sup || sp.Sub {
		st.Size = size * 0.74
	}
	return st
}

func vTextFor(block render.NativeBlock, sp *render.NativeSpan) string {
	mode := block.TextTransform
	if sp != nil && sp.TextTransform != "" {
		mode = sp.TextTransform
	}
	text := block.Text
	if sp != nil {
		text = sp.Text
	}
	if mode != "" {
		text = transformNativeText(text, mode)
	}
	return text
}

// blockSizeForVertical reuses the horizontal typographic hierarchy so vertical
// chapters keep the same heading / caption / quote proportions.
func blockSizeForVertical(block render.NativeBlock, base float32) float32 {
	switch block.Kind {
	case "heading":
		return base * headingFactor(block)
	case "caption":
		if block.FontScale > 0 {
			return base * block.FontScale
		}
		return base * 0.84
	case "quote":
		return base * 0.95
	case "code":
		return base * 0.82
	default:
		if block.FontScale > 0 {
			return base * block.FontScale
		}
		return base
	}
}

func blockColorForVertical(block render.NativeBlock, cfg verticalConfig) mygostyle.Color {
	fallback := cfg.Fg
	switch block.Kind {
	case "caption":
		fallback = cfg.Muted
	case "quote":
		fallback = cfg.Muted
	}
	if block.TextColor != "" {
		return parseVerticalColor(block.TextColor, fallback)
	}
	return fallback
}

// layoutVertical lays out blocks into vertical lines (top to bottom, lines
// right to left for vertical-rl) and paginates them by page width.
func layoutVertical(blocks []render.NativeBlock, cfg verticalConfig) verticalLayout {
	if cfg.BaseSize <= 0 {
		cfg.BaseSize = 18
	}
	b := &vBuilder{cfg: cfg}
	blockPages := map[int]int{}
	for bi, block := range blocks {
		b.blockAt = bi
		b.curBlock = bi
		switch block.Kind {
		case "divider":
			b.flushLine()
			continue
		case "image":
			b.flushLine()
			cp := block
			b.lines = append(b.lines, verticalLine{Image: &cp, ImageAt: bi, BlockAt: bi})
			continue
		}
		size := blockSizeForVertical(block, cfg.BaseSize)
		baseColor := blockColorForVertical(block, cfg)
		if len(block.Spans) == 0 {
			sp := render.NativeSpan{Text: block.Text}
			b.laySpan(block, &sp, cfg, size, baseColor, 0)
		} else {
			if block.Kind == "list" && block.ListMarker != "" {
				markerSpan := render.NativeSpan{Text: block.ListMarker, Bold: block.Bold}
				b.laySpan(block, &markerSpan, cfg, size, baseColor, -1)
				b.laySpan(block, &render.NativeSpan{Text: " "}, cfg, size, baseColor, -1)
			}
			if block.Kind == "paragraph" && block.Indent >= 0.8 && block.Align != "center" && block.Align != "right" && !strings.HasPrefix(block.Text, "\u3000") {
				indent := size * min(block.Indent, 2)
				if len(b.cur.Cells) == 0 && b.used == 0 {
					b.place(verticalCell{Kind: vCellSpace, Advance: indent, Cross: size, Style: vStyleFor(block, nil, cfg, size, baseColor), RuneStart: -1, RuneEnd: -1})
				}
			}
			spanRuneBase := 0
			for i := range block.Spans {
				b.laySpan(block, &block.Spans[i], cfg, size, baseColor, spanRuneBase)
				spanRuneBase += utf8.RuneCountInString(block.Spans[i].Text)
			}
		}
		b.flushLine()
	}
	b.flushLine()

	pitch := b.linePitch()
	if pitch < cfg.BaseSize*1.12 {
		pitch = cfg.BaseSize * 1.12
	}
	maxLineWidth := float32(0)
	for _, line := range b.lines {
		if line.Width > maxLineWidth {
			maxLineWidth = line.Width
		}
	}
	if minPitch := maxLineWidth + cfg.BaseSize*0.12; minPitch > pitch {
		pitch = minPitch
	}
	linesPerPage := 1
	if cfg.PageWidth > 0 {
		linesPerPage = int(math.Floor(float64(cfg.PageWidth / pitch)))
		if linesPerPage < 1 {
			linesPerPage = 1
		}
	}
	layout := verticalLayout{
		Lines:        b.lines,
		LinePitch:    pitch,
		LinesPerPage: linesPerPage,
		PageOfBlock:  blockPages,
	}
	curLines := make([]verticalLine, 0, linesPerPage)
	flushPage := func() {
		if len(curLines) == 0 {
			return
		}
		layout.Pages = append(layout.Pages, verticalPage{Lines: append([]verticalLine(nil), curLines...)})
		curLines = curLines[:0]
	}
	for _, line := range b.lines {
		if line.Image != nil {
			flushPage()
			layout.Pages = append(layout.Pages, verticalPage{Lines: []verticalLine{line}})
			continue
		}
		pageIdx := len(layout.Pages)
		if line.BlockAt >= 0 {
			for _, c := range line.Cells {
				_ = c
			}
			if _, exists := blockPages[line.BlockAt]; !exists {
				blockPages[line.BlockAt] = pageIdx
			}
		}
		curLines = append(curLines, line)
		if len(curLines) >= linesPerPage {
			flushPage()
		}
	}
	flushPage()
	if len(layout.Pages) == 0 {
		layout.Pages = []verticalPage{{}}
	}
	if layout.PageOfBlock != nil {
		blockPages = layout.PageOfBlock
	}
	for pi, page := range layout.Pages {
		for _, line := range page.Lines {
			if line.BlockAt < 0 {
				continue
			}
			if _, exists := blockPages[line.BlockAt]; !exists {
				blockPages[line.BlockAt] = pi
			}
		}
	}
	layout.PageOfBlock = blockPages
	return layout
}

// PageOfBlockOffset returns the vertical page containing the given rune
// offset of block, falling back to the block's first page.
func (l verticalLayout) PageOfBlockOffset(block, offset int) (int, bool) {
	last := -1
	for pi, page := range l.Pages {
		for _, line := range page.Lines {
			if line.BlockAt != block {
				continue
			}
			last = pi
			if line.HasRunes && offset >= line.RuneStart && offset < line.RuneEnd {
				return pi, true
			}
			if !line.HasRunes && offset <= 0 {
				return pi, true
			}
		}
	}
	if last >= 0 {
		return last, true
	}
	if p, ok := l.PageOfBlock[block]; ok {
		return p, true
	}
	return 0, false
}

func (b *vBuilder) laySpan(block render.NativeBlock, sp *render.NativeSpan, cfg verticalConfig, size float32, baseColor mygostyle.Color, runeBase int) {
	style := vStyleFor(block, sp, cfg, size, baseColor)
	text := vTextFor(block, sp)
	if text == "" {
		return
	}
	consumedRunes := 0
	advanceRune := func(n int) (int, int) {
		if runeBase < 0 {
			return -1, -1
		}
		start := runeBase + consumedRunes
		consumedRunes += n
		return start, start + n
	}
	combine := sp.TextCombine
	if combine == "" {
		combine = block.TextCombine
	}
	if combine == "all" {
		for _, lineText := range strings.Split(text, "\n") {
			if lineText == "" {
				continue
			}
			rs, re := advanceRune(utf8.RuneCountInString(lineText))
			b.place(verticalCell{Kind: vCellCombined, Text: lineText, Advance: style.Size, Cross: style.Size, Style: style, RuneStart: rs, RuneEnd: re})
		}
		if strings.Contains(text, "\n") {
			if runeBase >= 0 {
				consumedRunes++
			}
			b.flushLine()
		}
		return
	}
	digitsMax := 0
	if strings.HasPrefix(combine, "digits") {
		digitsMax = combiningDigitsLimit(combine)
	}

	ruby := sp.Ruby
	clusters := splitGraphemes(text)
	// Distribute annotations across base clusters when possible; a multi-char
	// base with a single (or fewer) annotation stays a ruby group centered
	// along the whole base span.
	rubyFor := make([][]string, len(clusters))
	rubyGroup := make([]float32, len(clusters))
	if len(ruby) > 0 && len(clusters) > 0 {
		if len(ruby) == 1 && len(clusters) > 1 && len(splitGraphemes(ruby[0])) == len(clusters) {
			for i, rc := range splitGraphemes(ruby[0]) {
				rubyFor[i] = []string{rc}
			}
		} else if len(ruby) == len(clusters) && len(clusters) > 1 {
			for i, note := range ruby {
				rubyFor[i] = []string{note}
			}
		} else {
			for _, note := range ruby {
				rubyFor[0] = append(rubyFor[0], note)
			}
			if len(clusters) > 1 {
				rubyGroup[0] = float32(len(clusters)) * style.Size
			}
		}
	}

	var rotated strings.Builder
	rotatedStartRune, rotatedEndRune := -1, -1
	flushRotated := func() {
		if rotated.Len() == 0 {
			return
		}
		run := rotated.String()
		rotated.Reset()
		f := ui.Font{Family: style.Family, Size: style.Size, Weight: style.Weight, Italic: style.Italic, Lang: style.Lang}
		width := shapeRunWidth(run, f)
		if width < style.Size*0.15 {
			width = style.Size * 0.5
		}
		b.place(verticalCell{Kind: vCellRotated, Text: run, Advance: width, Cross: style.Size, Style: style, RuneStart: rotatedStartRune, RuneEnd: rotatedEndRune})
		rotatedStartRune, rotatedEndRune = -1, -1
	}

	digitBuf := ""
	digitStartRune, digitEndRune := -1, -1
	flushDigits := func(force bool) {
		if digitBuf == "" {
			return
		}
		if !force && utf8.RuneCountInString(digitBuf) < digitsMax {
			return
		}
		d := digitBuf
		digitBuf = ""
		flushRotated()
		b.place(verticalCell{Kind: vCellCombined, Text: d, Advance: style.Size, Cross: style.Size, Style: style, RuneStart: digitStartRune, RuneEnd: digitEndRune})
		digitStartRune, digitEndRune = -1, -1
	}

	for i, cl := range clusters {
		clusterRunes := utf8.RuneCountInString(cl)
		if isVerticalNewline(cl) {
			flushDigits(true)
			flushRotated()
			if runeBase >= 0 {
				consumedRunes += clusterRunes
			}
			b.flushLine()
			continue
		}
		if digitsMax > 0 && clusterRunes == 1 {
			r, _ := utf8.DecodeRuneInString(cl)
			if r >= '0' && r <= '9' {
				if digitBuf == "" {
					digitStartRune, digitEndRune = advanceRune(clusterRunes)
				} else {
					_, digitEndRune = advanceRune(clusterRunes)
				}
				digitBuf += cl
				if utf8.RuneCountInString(digitBuf) >= digitsMax {
					flushDigits(true)
				}
				continue
			}
		}
		flushDigits(true)
		if isVerticalSpaceCluster(cl) {
			flushRotated()
			rs, re := advanceRune(clusterRunes)
			b.place(verticalCell{Kind: vCellSpace, Advance: style.Size * 0.5, Cross: style.Size, Style: style, RuneStart: rs, RuneEnd: re})
			continue
		}
		if isRotatedCluster(cl) {
			if rotated.Len() == 0 {
				rotatedStartRune, rotatedEndRune = advanceRune(clusterRunes)
			} else {
				_, rotatedEndRune = advanceRune(clusterRunes)
			}
			rotated.WriteString(cl)
			continue
		}
		flushRotated()
		mapped := cl
		if len(cl) > 0 {
			r, sz := utf8.DecodeRuneInString(cl)
			if mappedRune := verticalPunctuation(r); mappedRune != r {
				mapped = string(mappedRune) + cl[sz:]
			}
		}
		cellStyle := style
		if cellStyle.Features == "" {
			cellStyle.Features = "vert"
		}
		rs, re := advanceRune(clusterRunes)
		cell := verticalCell{Kind: vCellChar, Text: mapped, Advance: style.Size, Cross: style.Size, Style: cellStyle, RuneStart: rs, RuneEnd: re}
		if i < len(rubyFor) && len(rubyFor[i]) > 0 {
			cell.Ruby = append([]string(nil), rubyFor[i]...)
			noteSize := max(float32(8), style.Size*0.5)
			cell.RubyWidth = float32(len(cell.Ruby)) * noteSize * 1.08
			cell.RubyGroupAdvance = rubyGroup[i]
		}
		b.place(cell)
	}
	flushDigits(true)
	flushRotated()
}

// applyVerticalPageOrder returns the line draw order for vertical-rl (lines
// progress from the right edge to the left) or vertical-lr.
func drawVerticalPage(p *ui.Painter, r ui.Rect, page verticalPage, cfg verticalConfig, pitch float32, rtl bool, blockImages map[int]ui.ImageSource) {
	if len(page.Lines) == 1 && page.Lines[0].Image != nil {
		line := page.Lines[0]
		src := blockImages[line.ImageAt]
		if src != nil {
			rect := r
			if r.W > 16 && r.H > 16 {
				rect = ui.Rect{X: r.X + 12, Y: r.Y + 12, W: r.W - 24, H: r.H - 24}
			}
			p.Image(src, rect, ui.Contain)
		} else if line.Image.Alt != "" {
			f := ui.Font{Family: cfg.Family, Size: cfg.BaseSize}
			text := line.Image.Alt
			g := ui.Shape(text, f)
			p.Glyphs(g, r.X+r.W/2-shapeRunWidth(text, f)/2, r.Y+r.H/2, cfg.Muted)
		}
		return
	}
	for li := range page.Lines {
		line := &page.Lines[li]
		var cx float32
		if rtl {
			cx = r.X + r.W - pitch*0.5 - float32(li)*pitch
		} else {
			cx = r.X + pitch*0.5 + float32(li)*pitch
		}
		if cx+pitch*0.25 < r.X || cx-pitch*0.25 > r.X+r.W {
			continue
		}
		y := r.Y
		for ci := range line.Cells {
			cell := &line.Cells[ci]
			drawVerticalCell(p, cell, cx, y, r)
			y += cell.Advance
		}
	}
}

func verticalCellFont(st verticalTextStyle) ui.Font {
	return ui.Font{Family: st.Family, Size: st.Size, Weight: st.Weight, Italic: st.Italic, Features: st.Features, Lang: st.Lang}
}

func verticalGlyphs(cell *verticalCell, f ui.Font) []ui.Glyph {
	key := cell.Text
	if cell.glyphKey == key && len(cell.glyphs) > 0 {
		return cell.glyphs
	}
	cell.glyphs = ui.Shape(cell.Text, f)
	cell.glyphKey = key
	return cell.glyphs
}

func drawVerticalCell(p *ui.Painter, cell *verticalCell, cx, y float32, page ui.Rect) {
	switch cell.Kind {
	case vCellSpace:
		return
	case vCellRotated:
		f := verticalCellFont(cell.Style)
		glyphs := verticalGlyphs(cell, f)
		metrics := f.Metrics()
		ascent, descent := metrics.Ascent, metrics.Descent
		if descent < 0 {
			descent = -descent
		}
		if ascent <= 0 || ascent > cell.Style.Size*2 {
			ascent = cell.Style.Size * 0.88
		}
		if descent < 0 || descent > cell.Style.Size {
			descent = cell.Style.Size * 0.22
		}
		ox := cx - (ascent-descent)/2
		p.Transform(ui.Rotation(90).Around(ox, y), func() {
			p.Glyphs(glyphs, ox, y, cell.Style.Color)
		})
	case vCellCombined:
		f := verticalCellFont(cell.Style)
		w := shapeRunWidth(cell.Text, f)
		if w > cell.Cross*0.94 && w > 0 {
			f.Size = f.Size * (cell.Cross * 0.94 / w)
			if f.Size < 6 {
				f.Size = 6
			}
		}
		glyphs := ui.Shape(cell.Text, f)
		w = shapeRunWidth(cell.Text, f)
		m := f.Metrics()
		ascent, descent := m.Ascent, m.Descent
		if descent < 0 {
			descent = -descent
		}
		if ascent <= 0 || ascent > f.Size*2 {
			ascent = f.Size * 0.88
		}
		if descent < 0 || descent > f.Size {
			descent = f.Size * 0.22
		}
		baseline := y + (cell.Advance+ascent-descent)/2
		p.Glyphs(glyphs, cx-w/2, baseline, cell.Style.Color)
		drawVerticalRuby(p, cell, cx, y)
	default:
		f := verticalCellFont(cell.Style)
		glyphs := verticalGlyphs(cell, f)
		w := shapeRunWidth(cell.Text, f)
		if w <= 0 {
			w = cell.Style.Size
		}
		m := f.Metrics()
		ascent, descent := m.Ascent, m.Descent
		if descent < 0 {
			descent = -descent
		}
		if ascent <= 0 || ascent > cell.Style.Size*2 {
			ascent = cell.Style.Size * 0.88
		}
		if descent < 0 || descent > cell.Style.Size {
			descent = cell.Style.Size * 0.22
		}
		baseline := y + (cell.Advance+ascent-descent)/2
		_ = page
		_ = baseline
		p.Glyphs(glyphs, cx-w/2, baseline-2, cell.Style.Color)
		drawVerticalRuby(p, cell, cx, y)
	}
}

func drawVerticalRuby(p *ui.Painter, cell *verticalCell, cx, y float32) {
	if len(cell.Ruby) == 0 {
		return
	}
	noteSize := max(float32(8), cell.Style.Size*0.5)
	noteFont := ui.Font{Family: cell.Style.Family, Size: noteSize, Weight: cell.Style.Weight, Lang: cell.Style.Lang}
	rightEdge := cx + cell.Cross*0.5 + 2
	for layer, note := range cell.Ruby {
		layerX := rightEdge + float32(layer)*(noteSize*1.08) + noteSize*0.5
		chars := splitGraphemes(note)
		adv := noteSize * 1.06
		total := float32(len(chars)) * adv
		group := cell.RubyGroupAdvance
		if group <= 0 {
			group = cell.Advance
		}
		startY := y + (group-total)/2
		for i, ch := range chars {
			g := ui.Shape(ch, noteFont)
			w := shapeRunWidth(ch, noteFont)
			baseline := startY + float32(i)*adv + adv*0.82
			p.Glyphs(g, layerX-w/2, baseline, cell.Style.Color.Alpha(0.72))
		}
	}
}

type verticalLinkBox struct {
	X, Y, W, H float32
	Text       string
	Href       render.NativeLink
	Note       bool
}

// verticalLinkBoxes computes hit rectangles for link cells on a page in the
// same local coordinates drawVerticalPage uses.
func verticalLinkBoxes(page verticalPage, pageW, pitch float32, rtl bool) []verticalLinkBox {
	var out []verticalLinkBox
	for li := range page.Lines {
		line := &page.Lines[li]
		var cx float32
		if rtl {
			cx = pageW - pitch*0.5 - float32(li)*pitch
		} else {
			cx = pitch*0.5 + float32(li)*pitch
		}
		y := float32(0)
		for ci := range line.Cells {
			cell := &line.Cells[ci]
			if cell.Style.Href != nil {
				w := max(cell.Cross, cell.Style.Size)
				out = append(out, verticalLinkBox{
					X: cx - w/2 - 2, Y: y, W: w + 4, H: cell.Advance,
					Text: cell.Text, Href: *cell.Style.Href, Note: cell.Style.Note,
				})
			}
			y += cell.Advance
		}
	}
	return out
}
