package ui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"emberquire/internal/core"
	"emberquire/internal/export"
	"emberquire/internal/library"
	"emberquire/internal/render"
	"emberquire/internal/store"
	esync "emberquire/internal/sync"
	"emberquire/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.GridState is gone: GridView takes items, a key and a cell function; a grid of elements is a Box with s.Columns(…)
// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
type App struct {
	storage             *store.Store
	library             *library.Library
	books               []core.Book
	covers              map[string]ui.ImageSource
	query               string
	status              string
	busy                bool
	urlOpen             bool
	newShelfOpen        bool
	settingsOpen        bool
	confirm             confirmModal
	window              *mygo.Window
	grid                ui.GridState
	reader              *render.Session
	page                render.NativePage
	pageImage           ui.ImageSource
	spreadPages         []ui.ImageSource
	spreadStart         int
	blockImages         map[int]ui.ImageSource
	columns             int
	spreadIdx           int
	spreadTotal         int
	lastEffCols         int
	fixedFit            string // local fixed-layout zoom: "page" or "width"
	fixedPages          []fixedPageModel
	fixedPlan           fixedSpreadPlan
	fixedLandscape      bool
	landAtEnd           bool
	pageGen             int
	pageCache           pagePaginationCache
	verticalCache       verticalLayoutCache
	readerScroll        ui.ScrollState
	readerHistory       []readerLocation
	pendingNav          *pendingNavigation
	pendingLandBlock    int
	pendingLandOffset   int
	hasLandBlock        bool
	retryLandBlock      int
	retryLandOffset     int
	pendingSpread       int
	hasPendingSpread    bool
	pendingScrollY      float32
	hasPendingScroll    bool
	readerBlock         int
	readerOffset        int
	hasReaderAnchor     bool
	lastLayoutKey       layoutKey
	hasLayoutKey        bool
	lastScrollAnchor    float32
	hasLastScrollAnchor bool
	preserveLandAnchor  bool
	lastProgressWrite   time.Time
	progressDirty       bool
	hasSavedAnchor      bool
	savedAnchorBlock    int
	savedAnchorOffset   int
	flowCache           flowLayoutCache
	footnoteOpen        bool
	footnoteBlocks      []render.NativeBlock
	footnoteTitle       string
	panel               string
	marks               []core.Bookmark
	notes               []core.Annotation
	hideAINotes         bool
	shelves             []core.Shelf
	shelfByBook         map[string]string // bookID → shelfID (first membership)
	shelfFilter         string            // ""=all, "-"=unshelved, "reading"=在读, else shelfID
	progressBy          map[string]float64
	progressAt          map[string]int64
	markCounts          map[string][2]int
	sortBy              string // ""=added, "recent"=last read, "title", "author", "progress"
	formatFilter        string // ""=all, else e.g. "epub"
	statsOpen           bool
	statsLoading        bool
	stats               []core.ReadingStat
	statsTotal          int64
	statsWeek           int64
	lastSync            string
	newShelf            string
	urlDraft            string
	tagsBy              map[string][]string // bookID → tag names
	tagNames            []string
	tagBook             string // book currently receiving a tag
	renameShelf         string // shelf currently being renamed
	shelfDraft          string
	editBook            string // book whose metadata is being edited
	editTitle           string
	editAuthor          string
	tagDraft            string
	draftNote           string
	editMark            string
	markDraft           string
	noteColor           string
	editNoteID          string
	bookQuery           string
	bookSearchQuery     string
	bookHits            []core.SearchHit
	bookSearch          bool
	aiBase              string
	aiLive              string
	streamMu            sync.Mutex
	streamText          string
	aiModel             string
	aiEmbed             string
	aiSummary           string
	aiKey               string
	aiQuestion          string
	aiBusy              bool
	convID              string
	convos              []core.Conversation
	chat                []core.Message
	hits                []core.SearchHit
	search              bool
	client              *esync.Client
	engine              atomic.Pointer[esync.Engine]
	syncCancel          context.CancelFunc
	screen              string
	account             string
	devices             []esync.Device
	uploadBooks         bool
	accessToken         string
	refreshToken        string
	syncServer          string
	syncEmail           string
	syncCode            string
	codeSent            bool
	syncKey             *esync.Key
	e2eeChecked         bool
	e2eeEnabled         bool
	passphrase          string
	scale               float64
	fontSize            float64
	fontSizeDraft       string
	fontSizeDraftFor    float64
	fontSlider          float64
	font                string
	leading             float64
	writingMode         string
	publisherStyles     bool
	publisherFonts      bool
	lastReaderBg        string
	lastReaderFg        string
	sliderFor           int
	sliderPos           float64
	sliderRTL           bool
	theme               string
	appTheme            string
	appAccent           string
	lang                string
	styleN              int
	mediaStates         map[string]*mediaBlockState
	audioEngine         audioBackend
	openVideo           func(string) (videoHandle, error)
	readAloud           *readAloudController
	readAloudBlock      int
	readAloudChapter    int
	readAloudErr        string
	infoBook            string
	infoOpen            bool
	infoLoading         bool
	infoData            *core.BookInfo
	infoErr             string
	active              atomic.Pointer[render.Session]
	ctx                 context.Context
	cancel              context.CancelFunc
	jobs                sync.WaitGroup
}

func New(storage *store.Store, lib *library.Library) (*App, error) {
	books, err := storage.Books(context.Background())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{storage: storage, library: lib, books: books, ctx: ctx, cancel: cancel, scale: 1, fontSize: 18, columns: 1, writingMode: "auto", publisherFonts: true, fixedFit: "page"}
	if value, err := storage.Setting(ctx, "reader.font_size"); err == nil {
		if px, perr := strconv.ParseFloat(value, 64); perr == nil && px >= 12 && px <= 36 {
			a.fontSize = clampFontSize(px)
			a.scale = clampFontScale(a.fontSize / 18.0)
		}
	} else if value, err := storage.Setting(ctx, "reader.font_scale"); err == nil {
		if scale, perr := strconv.ParseFloat(value, 64); perr == nil {
			a.scale = clampFontScale(scale)
			a.fontSize = clampFontSize(math.Round(a.scale * 18))
		}
	}
	if value, err := storage.Setting(ctx, "reader.columns"); err == nil {
		if cols, perr := strconv.Atoi(value); perr == nil {
			a.columns = clampColumns(cols)
		}
	}
	if value, err := storage.Setting(ctx, "reader.fixed_fit"); err == nil {
		a.fixedFit = normalizeFixedFit(value)
	}
	if theme, err := storage.Setting(ctx, "reader.theme"); err == nil {
		a.theme = theme
	}
	if font, err := storage.Setting(ctx, "reader.font"); err == nil {
		a.font = font
	}
	if leading, err := storage.Setting(ctx, "reader.line_height"); err == nil {
		if value, perr := strconv.ParseFloat(leading, 64); perr == nil {
			a.leading = value
		}
	}
	if v, ok := loadWritingModePref(ctx, storage); ok {
		a.writingMode = v
	}
	if v, err := storage.Setting(ctx, "reader.publisher_styles"); err == nil {
		a.publisherStyles = v == "1"
	}
	if v, err := storage.Setting(ctx, "reader.publisher_fonts"); err == nil {
		a.publisherFonts = v != "0"
	}
	if sort, err := storage.Setting(ctx, "shelf.sort"); err == nil {
		a.sortBy = sort
	}
	if format, err := storage.Setting(ctx, "shelf.format"); err == nil {
		a.formatFilter = format
	}
	if lang, err := storage.Setting(ctx, "ui.language"); err == nil {
		a.lang = lang
	}
	if mode, err := storage.Setting(ctx, "ui.theme"); err == nil {
		a.appTheme = mode
	}
	if accent, err := storage.Setting(ctx, "ui.accent"); err == nil {
		a.appAccent = accent
	}
	a.loadSyncState()
	a.refreshShelfData()
	return a, nil
}

// refreshShelfData reloads shelf metadata and per-book membership.
func (a *App) refreshShelfData() {
	shelves, _ := a.storage.Shelves(a.ctx)
	a.shelves = shelves
	a.shelfByBook = map[string]string{}
	for _, book := range a.books {
		if id, _ := a.storage.ShelfOf(a.ctx, book.ID); id != "" {
			a.shelfByBook[book.ID] = id
		}
	}
	a.progressBy, _ = a.storage.ProgressByBook(a.ctx)
	a.progressAt, _ = a.storage.ProgressTimes(a.ctx)
	a.markCounts, _ = a.storage.MarkCounts(a.ctx)
	a.setLastSync()
	ids := make([]string, len(a.books))
	for i, book := range a.books {
		ids[i] = book.ID
	}
	a.tagsBy, _ = a.storage.TagsFor(a.ctx, ids...)
	a.tagNames, _ = a.storage.TagNames(a.ctx)
}

// shelfFilterMatch reports whether a book belongs to the active filter.
func (a *App) shelfFilterMatch(bookID string) bool {
	shelf := a.shelfByBook[bookID]
	switch a.shelfFilter {
	case "":
		return true
	case "-":
		return shelf == ""
	case "reading":
		percent := a.progressBy[bookID]
		return percent > 0 && percent < 1
	case "unread":
		return a.progressBy[bookID] == 0
	case "done":
		return a.progressBy[bookID] >= 1
	}
	if name, ok := strings.CutPrefix(a.shelfFilter, "@"); ok {
		for _, tag := range a.tagsBy[bookID] {
			if tag == name {
				return true
			}
		}
		return false
	}
	return shelf == a.shelfFilter
}

// nextShelfID cycles 未归档 → shelves → 未归档 for a book card.
func (a *App) nextShelfID(bookID string) (string, string) {
	current := a.shelfByBook[bookID]
	order := make([]string, 0, len(a.shelves)+1)
	order = append(order, "")
	for _, s := range a.shelves {
		order = append(order, s.ID)
	}
	next := ""
	for i, id := range order {
		if id == current {
			next = order[(i+1)%len(order)]
			break
		}
	}
	return next, a.shelfName(next)
}

func (a *App) shelfName(id string) string {
	return a.shelfNameWith(id, a.bgm())
}

func (a *App) shelfNameWith(id string, m locales.Messages) string {
	for _, s := range a.shelves {
		if s.ID == id {
			return s.Name
		}
	}
	return m.ShelfFilterUnfiled()
}

// truncateLabel shortens a display label for narrow cards.
func truncateLabel(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}

func (a *App) Run() error {
	mygo.App.SetName("Emberquire")
	defer func() {
		a.cancel()
		a.jobs.Wait()
		if session := a.active.Swap(nil); session != nil {
			session.Close()
		}
	}()
	mygo.App.WhenReady(func() {
		if a.lang != "" {
			mygo.App.SetLocale(a.lang)
		}
		a.window = mygo.NewWindow(mygo.WindowOptions{
			Title: "Emberquire", Width: 1180, Height: 760, MinWidth: 760, MinHeight: 520,
			TitleBarStyle: mygo.TitleBarHiddenInset,
			Vibrancy:      mygo.VibrancySidebar,
			StateKey:      "main", Content: ui.View(func() { reactive(a.view) }),
		})
		a.window.OnFileDrop(func(e *mygo.FileDropEvent) {
			defer touch()
			if a.reader != nil || a.screen != "" || a.busy {
				return
			}
			var paths []string
			for _, path := range e.Paths {
				if supportedExt(path) {
					paths = append(paths, path)
				}
			}
			if len(paths) > 0 {
				a.importPaths(paths)
			}
		})
	})
	return mygo.App.Run()
}

func (a *App) currentShelfTitle(m locales.Messages) string {
	switch a.shelfFilter {
	case "":
		return m.ShelfTitleAll()
	case "-":
		return m.ShelfFilterUnfiled()
	case "reading":
		return m.ShelfFilterReading()
	case "unread":
		return m.ShelfFilterUnread()
	case "done":
		return m.ShelfFilterDone()
	}
	if name, ok := strings.CutPrefix(a.shelfFilter, "@"); ok {
		return "#" + name
	}
	return a.shelfNameWith(a.shelfFilter, m)
}

func (a *App) shelfCounts() (reading, unread, done, unfiled int, byShelf map[string]int) {
	byShelf = make(map[string]int, len(a.shelves))
	for _, book := range a.books {
		p := a.progressBy[book.ID]
		switch {
		case p >= 1:
			done++
		case p > 0:
			reading++
		default:
			unread++
		}
		if sid := a.shelfByBook[book.ID]; sid != "" {
			byShelf[sid]++
		} else {
			unfiled++
		}
	}
	return
}

func (a *App) askConfirm(title, message, confirmText, cancelText string, destructive bool, onConfirm func()) {
	a.confirm = confirmModal{
		open:        true,
		title:       title,
		message:     message,
		confirmText: confirmText,
		cancelText:  cancelText,
		destructive: destructive,
		onConfirm:   onConfirm,
	}
}

// askConfirmCtx is askConfirm for actions that need the current UI context
// (for example opening a URL in the system browser).
func (a *App) askConfirmCtx(title, message, confirmText, cancelText string, destructive bool, onConfirm func()) {
	a.confirm = confirmModal{
		open:         true,
		title:        title,
		message:      message,
		confirmText:  confirmText,
		cancelText:   cancelText,
		destructive:  destructive,
		onConfirmCtx: onConfirm,
	}
}

func (a *App) view() {
	c := ui.Current()
	systemDark := c.Theme().Dark
	c.SetTheme(emberTheme(a.appTheme, a.appAccent))
	a.processPendingNavigation()
	m := a.m()
	// TODO(mygo 1.0): c.OnWindowShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown
	c.OnWindowShortcut(ui.Cmd, ui.KeyComma, func() {
		defer touch()
		if !a.busy && a.reader == nil {
			a.screen = "account"
			a.loadDevices()
		}
	})
	defer renderConfirmDialog(&a.confirm, paletteFor(), m)
	defer renderFootnoteDialog(a, m)
	defer renderBookInfoDialog(a, m)
	if a.reader != nil {
		a.readerView()
		return
	}
	if a.screen == "account" {
		a.accountView()
		return
	}

	p := paletteFor()
	// TODO(mygo 1.0): c.TitleBar() returns a ui.Reader[ui.TitleBar] in 1.0: read it with Get in a binding to follow it
	bar := c.TitleBar()
	topBarH := max(float32(52), bar.Height)
	readingN, unreadN, doneN, unfiledN, byShelf := a.shelfCounts()
	sidebarBg := p.SidebarBg
	// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if c.Vibrancy() && c.Theme().Dark == systemDark {
		sidebarBg = style.Transparent
	}

	filtered := make([]core.Book, 0, len(a.books))
	for _, book := range a.books {
		if a.formatFilter != "" && book.Format != a.formatFilter {
			continue
		}
		if !a.shelfFilterMatch(book.ID) {
			continue
		}
		if a.bookMatches(book, a.query) {
			filtered = append(filtered, book)
		}
	}
	switch a.sortBy {
	case "recent":
		sort.SliceStable(filtered, func(i, j int) bool {
			return a.progressAt[filtered[i].ID] > a.progressAt[filtered[j].ID]
		})
	case "title":
		sort.SliceStable(filtered, func(i, j int) bool {
			return strings.ToLower(filtered[i].Title) < strings.ToLower(filtered[j].Title)
		})
	case "author":
		sort.SliceStable(filtered, func(i, j int) bool {
			ai, aj := strings.ToLower(strings.TrimSpace(filtered[i].Author)), strings.ToLower(strings.TrimSpace(filtered[j].Author))
			if ai == aj {
				return strings.ToLower(filtered[i].Title) < strings.ToLower(filtered[j].Title)
			}
			if ai == "" || aj == "" {
				return aj == ""
			}
			return ai < aj
		})
	case "progress":
		sort.SliceStable(filtered, func(i, j int) bool {
			pi, pj := a.progressBy[filtered[i].ID], a.progressBy[filtered[j].ID]
			if pi == pj {
				return strings.ToLower(filtered[i].Title) < strings.ToLower(filtered[j].Title)
			}
			return pi > pj
		})
	}

	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		// Left translucent Apple Books sidebar.
		// TODO(mygo 1.0): .Background(sidebarBg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(220), style.Height(style.Fill), style.NoShrink(true), style.Background(sidebarBg)).Children(func() {
			// Window traffic-light clearance & quiet brand header.
			brandTop := max(float32(14), bar.Bottom+10)
			if bar.Left == 0 {
				brandTop = 16
			}
			// TODO(mygo 1.0): .Padding(brandTop) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.NoShrink(true), style.Padding(brandTop, 16, 10, 16)).DragWindow().Children(func() {
				ui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
					ui.Icon(bookMark).Style(style.Width(17), style.Height(17), style.TextColor(style.Palette.Accent))
					ui.Text("Emberquire").Style(style.FontSize(13.5), style.FontWeight(700), style.LetterSpacing(-0.2), style.TextColor(style.Palette.Text))
				})
			})

			sideSel := a.shelfFilter
			if sideSel == "" {
				sideSel = "__all__"
			}
			var addShelfAnchor ui.Element
			// TODO(mygo 1.0): ui.Sidebar takes a signal in 1.0, not a pointer: keep sideSel in a *ui.Signal and pass it
			ui.Sidebar(&sideSel, func() {
				ui.SidebarSection(m.ShelfSectionLibrary(), nil, func() {
					allItem := ui.SidebarItem("__all__", iconLibrary, m.ShelfFilterAll())
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if len(a.books) > 0 {
						allItem.Children(func() { ui.Badge(strconv.Itoa(len(a.books))) })
					}
					rItem := ui.SidebarItem("reading", iconReading, m.ShelfFilterReading())
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if readingN > 0 {
						rItem.Children(func() { ui.Badge(strconv.Itoa(readingN)) })
					}
					uItem := ui.SidebarItem("unread", iconUnread, m.ShelfFilterUnread())
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if unreadN > 0 {
						uItem.Children(func() { ui.Badge(strconv.Itoa(unreadN)) })
					}
					dItem := ui.SidebarItem("done", iconDone, m.ShelfFilterDone())
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if doneN > 0 {
						dItem.Children(func() { ui.Badge(strconv.Itoa(doneN)) })
					}
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if len(a.shelves) > 0 || a.shelfFilter == "-" {
						nfItem := ui.SidebarItem("-", iconUnfiled, m.ShelfFilterUnfiled())
						if unfiledN > 0 {
							nfItem.Children(func() { ui.Badge(strconv.Itoa(unfiledN)) })
						}
					}
				})
				ui.SidebarSection(m.ShelfSectionCollections(), nil, func() {
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, shelf := range a.shelves {
						s := shelf
						item := ui.SidebarItem(s.ID, iconShelf, s.Name)
						if count := byShelf[s.ID]; count > 0 {
							item.Children(func() { ui.Badge(strconv.Itoa(count)) })
						}
						item.ContextMenu(func(menu *ui.Menu) {
							menu.Item(m.ShelfMoveUp()).OnClick(func() {
								defer touch()
								a.reorderShelf(s.ID, -1)
							})
							menu.Item(m.ShelfMoveDown()).OnClick(func() {
								defer touch()
								a.reorderShelf(s.ID, 1)
							})
							// TODO(mygo 1.0): this handler changes a.renameShelf, a.shelfDraft, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
							menu.Item(m.ShelfRenameEllipsis()).OnClick(func() {
								defer touch()
								a.renameShelf, a.shelfDraft = s.ID, s.Name
							})
							menu.Separator()
							menu.Item(m.ShelfDeleteCollection()).OnClick(func() {
								defer touch()
								a.deleteShelf(s.ID)
							})
						})
					}
					addShelfAnchor = ui.ButtonBase().Key("shelf-new-toggle").Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.Start), style.Gap(7), style.Padding(6, 8), style.Radius(7), style.Width(style.Percent(100)))
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					if addShelfAnchor.Hovered() {
						// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
						addShelfAnchor.Background(style.Palette.SurfaceHover)
					}
					addShelfAnchor.Children(func() {
						ui.Icon(iconPlus).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
						ui.Text(m.ShelfNewCollection()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					})
					// TODO(mygo 1.0): this handler changes a.newShelfOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					addShelfAnchor.OnClick(func() {
						defer touch()
						a.newShelfOpen = !a.newShelfOpen
					})
				})
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if len(a.tagNames) > 0 {
					ui.SidebarSection(m.ShelfSectionTags(), nil, func() {
						for _, tag := range a.tagNames {
							n := tag
							ui.SidebarItem("@"+n, iconTag, "#"+n)
						}
					})
				}
			}).Style(style.Background(style.Transparent), style.Grow(1))
			if sideSel == "__all__" {
				a.shelfFilter = ""
			} else {
				a.shelfFilter = sideSel
			}
			// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.newShelfOpen in a *ui.Signal and pass it
			ui.PopoverBase(addShelfAnchor, &a.newShelfOpen, func(panel ui.Element) {
				styleApplePopover(panel, p)
				panel.Children(func() {
					ui.Text(m.ShelfNewCollectionTitle()).Style(style.FontSize(13), style.FontWeight(600))
					// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.newShelf in a *ui.Signal and pass it
					ui.TextInput(&a.newShelf).Placeholder(m.ShelfCollectionPlaceholder()).Label(m.ShelfCollectionLabel()).Style(style.Width(220))
					ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
						ui.Button(m.CommonCancel()).OnClick(func() {
							defer touch()
							a.newShelfOpen = false
						})
						ui.PrimaryButton(m.CommonCreate()).Key("shelf-new").Disabled(a.busy || strings.TrimSpace(a.newShelf) == "").OnClick(func() {
							defer touch()
							a.newShelfOpen = false
							a.createShelf()
						})
					})
				})
			})

			// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
			ui.Column().Style(style.Padding(8, 10, 12, 10), style.Gap(2), style.Align(style.Stretch)).Children(func() {
				statsBtn := ui.ButtonBase().Key("stats-toggle").Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.Start), style.Gap(7), style.Padding(5, 8), style.Radius(7), style.Width(style.Percent(100)))
				statsCol := style.Palette.TextMuted
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				switch {
				case a.statsOpen:
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					statsBtn.Background(style.Palette.Accent.Alpha(0.14))
					statsCol = style.Palette.Accent
				case statsBtn.Hovered():
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					statsBtn.Background(style.Palette.SurfaceHover)
					statsCol = style.Palette.Text
				}
				statsBtn.Children(func() {
					ui.Icon(iconChart).Style(style.Width(14), style.Height(14), style.TextColor(statsCol))
					ui.Text(m.ShelfReadingStats()).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(statsCol))
				})
				statsBtn.OnClick(func() {
					defer touch()
					a.toggleStats()
				})
				ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					acctBtn := ui.ButtonBase().Key("account").Disabled(a.busy).Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Justify(style.Start), style.Gap(7), style.Padding(5, 8), style.Radius(7), style.Grow(1))
					acctCol := style.Palette.TextMuted
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					if acctBtn.Hovered() && !a.busy {
						// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
						acctBtn.Background(style.Palette.SurfaceHover)
						acctCol = style.Palette.Text
					}
					acctBtn.Children(func() {
						ui.Icon(iconSettings).Style(style.Width(14), style.Height(14), style.TextColor(acctCol))
						ui.Text(m.ShelfSettings()).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(acctCol), style.SingleLine(true), style.Grow(1))
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if a.account != "" {
							ui.Box().Style(style.Width(6), style.Height(6), style.Radius(999), style.Background(style.Palette.Success))
						}
					})
					// TODO(mygo 1.0): this handler changes a.screen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					acctBtn.OnClick(func() {
						defer touch()
						a.screen = "account"
						a.loadDevices()
					})
					if a.engine.Load() != nil {
						if ghostIconButton("sync", iconSync, m.ShelfSyncNow(), false, a.busy) {
							a.syncNow()
						}
					}
				})
			})
		})

		// Crisp 1px vertical hairline separating sidebar and canvas.
		// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(1), style.Height(style.Fill), style.Background(p.Hairline))

		// Right main library canvas.
		ui.Column().Style(style.Grow(1), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
			// Unified top toolbar.
			var moreAnchor ui.Element
			// TODO(mygo 1.0): .Height(topBarH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Height(topBarH), style.NoShrink(true), style.Padding(0, 24), style.Gap(10), style.Align(style.Center)).DragWindow().Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(a.currentShelfTitle(m)).Style(style.FontSize(17), style.FontWeight(700), style.LetterSpacing(-0.25), style.SingleLine(true))
					ui.Text(m.ShelfBookCount(len(a.books))).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, shelf := range a.shelves {
					if shelf.ID != a.shelfFilter {
						continue
					}
					s := shelf
					ui.PopoverMenuButton(m.CommonManage(), func(menu *ui.Menu) {
						menu.Item(m.ShelfMoveUp()).OnClick(func() {
							defer touch()
							a.reorderShelf(s.ID, -1)
						})
						menu.Item(m.ShelfMoveDown()).OnClick(func() {
							defer touch()
							a.reorderShelf(s.ID, 1)
						})
						menu.Item(m.ShelfRenameEllipsis()).OnClick(func() {
							defer touch()
							a.renameShelf, a.shelfDraft = s.ID, s.Name
						})
						menu.Separator()
						menu.Item(m.ShelfDeleteCollection()).OnClick(func() {
							defer touch()
							a.deleteShelf(s.ID)
						})
					}, appleMenuOpts(p)).Style(style.FontSize(12.5), style.Padding(4, 9), style.Radius(7))
					break
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if a.formatFilter != "" {
					ui.Button(m.ShelfFormatFilterPill(strings.ToUpper(a.formatFilter))).Key("clear-format").Style(style.FontSize(12), style.Padding(3, 9), style.Radius(999)).OnClick(func() {
						defer touch()
						a.setFormat("")
					})
				}
				ui.Spacer()
				// TODO(mygo 1.0): ui.SearchField takes a signal in 1.0, not a pointer: keep a.query in a *ui.Signal and pass it
				searchEl := ui.SearchField(&a.query).Placeholder(m.ShelfSearchPlaceholder()).Label(m.ShelfSearchLabel()).Style(style.Width(220))
				// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
				if searchEl.Submitted() && strings.TrimSpace(a.query) != "" && !a.busy && !a.search {
					a.searchAll()
				}
				if strings.TrimSpace(a.query) != "" {
					if ghostTextButton("search", iconSearch, m.ShelfFullTextSearch(), false, a.busy || a.search) {
						a.searchAll()
					}
				}
				moreAnchor = ui.PopoverMenuButton(m.ShelfOrganize(), func(menu *ui.Menu) {
					menu.Submenu(m.ShelfSort(), func(menu *ui.Menu) {
						for _, opt := range []struct{ value, label string }{
							{"", m.ShelfSortAdded()},
							{"recent", m.ShelfSortRecent()},
							{"title", m.ShelfSortTitle()},
							{"author", m.ShelfSortAuthor()},
							{"progress", m.ShelfSortProgress()},
						} {
							menu.Item(opt.label).Radio(a.sortBy == opt.value).OnClick(func() {
								defer touch()
								a.setSort(opt.value)
							})
						}
					})
					menu.Submenu(m.ShelfFormat(), func(menu *ui.Menu) {
						menu.Item(m.CommonAll()).Radio(a.formatFilter == "").OnClick(func() {
							defer touch()
							a.setFormat("")
						})
						for _, format := range formatOrder {
							menu.Item(strings.ToUpper(format)).Radio(a.formatFilter == format).OnClick(func() {
								defer touch()
								a.setFormat(format)
							})
						}
					})
					menu.Separator()
					// TODO(mygo 1.0): this handler changes a.urlOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
					menu.Item(m.ShelfImportFromURLEllipsis()).OnClick(func() {
						defer touch()
						a.urlOpen = true
					})
					menu.Separator()
					menu.Item(m.ShelfExportMarkdown()).OnClick(func() {
						defer touch()
						a.exportAllNotes()
					})
					menu.Item(m.ShelfExportJSON()).OnClick(func() {
						defer touch()
						a.exportAllNotesJSON()
					})
				}, appleMenuOpts(p))
				// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
				moreAnchor.FontSize(13).Padding(5, 10).Radius(7)
				ui.PrimaryButton(m.ShelfImportBooks()).Disabled(a.busy).Style(style.FontSize(13), style.Padding(5, 12), style.Radius(8)).OnClick(func() {
					defer touch()
					a.importBooks()
				})
			})
			// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))

			// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.urlOpen in a *ui.Signal and pass it
			ui.PopoverBase(moreAnchor, &a.urlOpen, func(panel ui.Element) {
				styleApplePopover(panel, p)
				panel.Children(func() {
					ui.Text(m.ShelfImportFromURL()).Style(style.FontSize(13), style.FontWeight(600))
					// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.urlDraft in a *ui.Signal and pass it
					ui.TextInput(&a.urlDraft).Placeholder(m.ShelfURLPlaceholder()).Label(m.ShelfURLLabel()).Style(style.Width(280))
					ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
						ui.Button(m.CommonCancel()).OnClick(func() {
							defer touch()
							a.urlOpen = false
						})
						ui.PrimaryButton(m.ShelfImport()).Key("url-import").Disabled(a.busy || strings.TrimSpace(a.urlDraft) == "").OnClick(func() {
							defer touch()
							a.urlOpen = false
							a.importFromURL()
						})
					})
				})
			})

			// Main content area.
			ui.Column().Style(style.Grow(1), style.Padding(20, 28, 12, 28), style.Gap(16)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if a.tagBook != "" {
					// TODO(mygo 1.0): .Background(p.ElevatedSubtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true), style.Padding(10, 14), style.Background(p.ElevatedSubtle), style.BorderWidth(1), style.BorderColor(p.Hairline), style.Radius(10)).Children(func() {
						ui.Icon(iconTag).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
						ui.Text(m.BookAddTagHeader(a.bookTitle(a.tagBook))).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
						for _, name := range a.tagsBy[a.tagBook] {
							n := name
							ui.Button("#"+n+" ×").Key("untag-"+n).Disabled(a.busy).Style(style.FontSize(12), style.Radius(999), style.Padding(2, 9)).OnClick(func() {
								defer touch()
								a.removeTag(n)
							})
						}
						// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.tagDraft in a *ui.Signal and pass it
						ui.TextInput(&a.tagDraft).Placeholder(m.BookTagPlaceholder()).Style(style.Width(140))
						ui.PrimaryButton(m.CommonAdd()).Key("tag-add").Disabled(a.busy || strings.TrimSpace(a.tagDraft) == "").Style(style.FontSize(12.5), style.Padding(4, 10)).OnClick(func() {
							defer touch()
							a.addTag()
						})
						// TODO(mygo 1.0): this handler changes a.tagBook, a.tagDraft, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						ui.Button(m.CommonCancel()).Key("tag-cancel").Style(style.FontSize(12.5), style.Padding(4, 10)).OnClick(func() {
							defer touch()
							a.tagBook, a.tagDraft = "", ""
						})
					})
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if a.renameShelf != "" {
					// TODO(mygo 1.0): .Background(p.ElevatedSubtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(10, 14), style.Background(p.ElevatedSubtle), style.BorderWidth(1), style.BorderColor(p.Hairline), style.Radius(10)).Children(func() {
						ui.Text(m.ShelfRenameCollection()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
						// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.shelfDraft in a *ui.Signal and pass it
						ui.TextInput(&a.shelfDraft).Placeholder(m.ShelfCollectionPlaceholder()).Style(style.Width(180))
						ui.PrimaryButton(m.ShelfSaveCollectionName()).Key("shelf-rename-save").Disabled(a.busy || strings.TrimSpace(a.shelfDraft) == "").Style(style.FontSize(12.5), style.Padding(4, 10)).OnClick(func() {
							defer touch()
							a.saveShelfName()
						})
						ui.Button(m.ShelfCancelRename()).Key("shelf-rename-cancel").Style(style.FontSize(12.5), style.Padding(4, 10)).OnClick(func() {
							defer touch()
							a.renameShelf = ""
						})
					})
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if a.editBook != "" {
					// TODO(mygo 1.0): .Background(p.ElevatedSubtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(10, 14), style.Background(p.ElevatedSubtle), style.BorderWidth(1), style.BorderColor(p.Hairline), style.Radius(10)).Children(func() {
						ui.Text(m.BookEditInfoHeader()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
						// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.editTitle in a *ui.Signal and pass it
						ui.TextInput(&a.editTitle).Placeholder(m.BookTitlePlaceholder()).Style(style.Width(200))
						// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.editAuthor in a *ui.Signal and pass it
						ui.TextInput(&a.editAuthor).Placeholder(m.BookAuthorPlaceholder()).Style(style.Width(160))
						ui.PrimaryButton(m.BookSaveInfo()).Key("meta-save").Disabled(a.busy || strings.TrimSpace(a.editTitle) == "").Style(style.FontSize(12.5), style.Padding(4, 10)).OnClick(func() {
							defer touch()
							a.saveBookMeta()
						})
						// TODO(mygo 1.0): this handler changes a.editBook, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						ui.Button(m.CommonCancel()).Key("meta-cancel").Style(style.FontSize(12.5), style.Padding(4, 10)).OnClick(func() {
							defer touch()
							a.editBook = ""
						})
					})
				}
				if a.statsOpen {
					a.statsView()
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if a.search {
					// TODO(mygo 1.0): .Background(p.ElevatedSubtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(8, 12), style.Background(p.ElevatedSubtle), style.BorderWidth(1), style.BorderColor(p.Hairline), style.Radius(10)).Children(func() {
						ui.Text(m.ShelfSearchingFullText()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
					})
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if len(a.hits) > 0 {
					// TODO(mygo 1.0): .Background(p.ElevatedSubtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(style.Gap(6), style.Padding(12, 14), style.Background(p.ElevatedSubtle), style.BorderWidth(1), style.BorderColor(p.Hairline), style.Radius(12)).Children(func() {
						ui.Row().Style(style.Align(style.Center)).Children(func() {
							ui.Text(m.ShelfSearchResults(len(a.hits))).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
							ui.Spacer()
							if ghostIconButton("clear-hits", iconClose, m.CommonClearResults(), false, false) {
								a.hits = nil
							}
						})
						for i, hit := range a.hits {
							h := hit
							// TODO(mygo 1.0): .Background(p.Elevated) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Border(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(6, 10), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Hairline), style.Radius(8)).Children(func() {
								ui.Text(h.Book.Title+" · "+h.Snippet).Style(style.FontSize(12.5), style.Grow(1), style.SingleLine(true))
								ui.Button(m.ShelfOpenBook(h.Book.Title)).Key(fmt.Sprintf("hit-%d", i)).Disabled(a.busy).Style(style.FontSize(12), style.Padding(3, 9)).OnClick(func() {
									defer touch()
									a.openBookAt(h.Book.ID, h.Index())
								})
							})
						}
					})
				}

				// Continue Reading hero strip on default unfiltered shelf view.
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if a.shelfFilter == "" && a.formatFilter == "" && strings.TrimSpace(a.query) == "" && !a.statsOpen {
					if lastID := a.lastRead(); lastID != "" {
						var lastBook core.Book
						for _, b := range a.books {
							if b.ID == lastID {
								lastBook = b
								break
							}
						}
						if lastBook.ID != "" {
							pct := a.progressBy[lastBook.ID]
							// TODO(mygo 1.0): .Background(p.ElevatedSubtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Border(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Style(style.Gap(14), style.Align(style.Center), style.Padding(12, 16), style.Background(p.ElevatedSubtle), style.BorderWidth(1), style.BorderColor(p.Hairline), style.Radius(12)).Children(func() {
								// TODO(mygo 1.0): .Shadow(p.BookShadow) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Box().Style(style.Width(38), style.Height(54), style.Overflow(style.Clip), style.Shadow(style.BoxShadow{X: 0, Y: 3, Blur: 10, Spread: -1, Color: p.BookShadow}), style.Radius(2, 4, 4, 2)).Children(func() {
									renderBookCoverThumb(lastBook, a.coverFor(lastBook), 38, 54, p)
								})
								ui.Column().Style(style.Gap(3), style.Grow(1)).Children(func() {
									ui.Text(m.ShelfContinueReading()).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(style.Palette.Accent))
									ui.Text(lastBook.Title).Style(style.FontSize(14.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
									ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
										if lastBook.Author != "" {
											ui.Text(lastBook.Author).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
										}
										if pct > 0 {
											ui.ProgressBar(pct).Style(style.Height(3), style.Width(140), style.Radius(2))
											// TODO(mygo 1.0): .TextColor(p.TextTertiary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
											ui.Textf("%.0f%%", pct*100).Style(style.FontSize(11), style.TextColor(p.TextTertiary))
										}
									})
								})
								ui.PrimaryButton(m.ShelfContinueReading()).Key("continue").Disabled(a.busy).Style(style.FontSize(13), style.Padding(6, 14), style.Radius(8)).OnClick(func() {
									defer touch()
									a.openBook(lastBook.ID)
								})
							})
						}
					}
				}

				// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				switch {
				case len(a.books) == 0:
					ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
						ui.Column().Style(style.Width(56), style.Height(56), style.Align(style.Center), style.Justify(style.Center), style.Background(style.Palette.Surface), style.Radius(16)).Children(func() {
							ui.Icon(iconReading).Style(style.Width(26), style.Height(26), style.TextColor(style.Palette.TextMuted))
						})
						ui.Text(m.ShelfEmptyTitle()).Style(style.FontSize(17), style.FontWeight(600), style.TextColor(style.Palette.Text))
						ui.Text(m.ShelfEmptySubtitle()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
						ui.Row().Style(style.Gap(10), style.Padding(6, 0, 0, 0)).Children(func() {
							ui.PrimaryButton(m.ShelfImportBooks()).Disabled(a.busy).Style(style.Padding(6, 16), style.Radius(8)).OnClick(func() {
								defer touch()
								a.importBooks()
							})
							ui.Button(m.ShelfImportFromURL()).Disabled(a.busy).Style(style.Padding(6, 14), style.Radius(8)).OnClick(func() {
								defer touch()
								a.urlOpen = true
							})
						})
					})
				case len(filtered) == 0:
					ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
						ui.Text(m.ShelfFilteredEmpty()).Style(style.FontSize(15), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
						// TODO(mygo 1.0): this handler changes a.shelfFilter, a.query, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						ui.Button(m.CommonResetFilters()).Style(style.Padding(5, 14), style.Radius(8)).OnClick(func() {
							defer touch()
							a.shelfFilter = ""
							a.query = ""
							if a.formatFilter != "" {
								a.setFormat("")
							}
						})
					})
				default:
					// TODO(mygo 1.0): ui.GridView takes the items and a key in 1.0, not a *GridState: ui.GridView(items, key, func(it T, r ui.ListRow) { … }).CellSize(minWidth, height)
					ui.GridView(&a.grid, len(filtered), 164, 286, func(i int) {
						b := filtered[i]
						percent := a.progressBy[b.ID]
						menu := func(menu *ui.Menu) {
							menu.Item(m.BookInfoEllipsis()).OnClick(func() {
								defer touch()
								a.openBookInfo(b.ID)
							})
							menu.Item(m.BookTagsEllipsis()).OnClick(func() {
								defer touch()
								a.tagBook = b.ID
								a.tagDraft = ""
							})
							// TODO(mygo 1.0): this handler changes a.editTitle, a.editAuthor, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
							menu.Item(m.BookEditInfoEllipsis()).OnClick(func() {
								defer touch()
								a.editBook, a.editTitle, a.editAuthor = b.ID, b.Title, b.Author
							})
							_, nextName := a.nextShelfID(b.ID)
							menu.Item(m.BookMoveTo(truncateLabel(nextName, 8))).OnClick(func() {
								defer touch()
								a.moveBookShelf(b.ID)
							})
							if percent > 0 && percent < 1 {
								menu.Item(m.BookMarkFinished()).OnClick(func() {
									defer touch()
									a.markFinished(b.ID)
								})
							}
							menu.Separator()
							menu.Item(m.BookDeleteEllipsis()).OnClick(func() {
								defer touch()
								a.deleteBook(b)
							})
						}
						bookCoverCard(b, a.coverFor(b), percent, p, m, func() { a.openBook(b.ID) }, menu)
					}).Style(style.Grow(1), style.Gap(22))
				}
			})

			// Quiet status footer.
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.status != "" || a.lastSync != "" {
				// TODO(mygo 1.0): .Background(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(p.Hairline))
				ui.Row().Style(style.Padding(6, 28, 8, 28), style.Align(style.Center)).Children(func() {
					if a.status != "" {
						ui.Text(a.status).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					}
					ui.Spacer()
					if a.lastSync != "" {
						// TODO(mygo 1.0): .TextColor(p.TextTertiary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(m.ShelfLastSynced(a.lastSync)).Style(style.FontSize(11.5), style.TextColor(p.TextTertiary))
					}
				})
			}
		})
	})
}

func (a *App) createShelf() {
	name := strings.TrimSpace(a.newShelf)
	if name == "" {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		shelf, err := a.storage.CreateShelf(a.ctx, name)
		if err == nil {
			a.kickSync()
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusShelfCreateFailed(err.Error())
				return
			}
			a.newShelf = ""
			a.shelves = append(a.shelves, shelf)
			a.status = a.bgm().StatusShelfCreated(shelf.Name)
		})
	}()
}

func (a *App) bookTitle(id string) string {
	for _, book := range a.books {
		if book.ID == id {
			return book.Title
		}
	}
	return ""
}

func (a *App) addTag() {
	name := strings.TrimSpace(a.tagDraft)
	bookID := a.tagBook
	if name == "" || bookID == "" {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := a.storage.TagBook(a.ctx, bookID, name)
		if err == nil {
			a.kickSync()
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusTagAddFailed(err.Error())
				return
			}
			a.tagsBy[bookID] = append(a.tagsBy[bookID], name)
			a.tagNames, _ = a.storage.TagNames(a.ctx)
			a.tagDraft = ""
			a.status = a.bgm().StatusTagAdded(name)
		})
	}()
}

func (a *App) moveBookShelf(bookID string) {
	next, nextName := a.nextShelfID(bookID)
	current := a.shelfByBook[bookID]
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		var err error
		if current != "" {
			err = a.storage.RemoveFromShelf(a.ctx, current, bookID)
		}
		if err == nil && next != "" {
			err = a.storage.AddToShelf(a.ctx, next, bookID)
		}
		if err == nil {
			a.kickSync()
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusMoveFailed(err.Error())
				return
			}
			a.shelfByBook[bookID] = next
			a.status = a.bgm().StatusMovedTo(nextName)
		})
	}()
}

// syncClient builds the sync API client lazily from stored credentials.
// Returns nil until the user has configured a server and signed in.
func (a *App) syncClient() *esync.Client {
	if a.client != nil {
		return a.client
	}
	base, _ := a.storage.Setting(a.ctx, "sync.base_url")
	token, _ := a.storage.Setting(a.ctx, "sync.access_token")
	if base == "" || token == "" {
		return nil
	}
	client := &esync.Client{
		BaseURL:      strings.TrimSuffix(base, "/"),
		Token:        token,
		RefreshToken: a.refreshToken,
		OnTokens:     a.persistTokens,
	}
	a.client = client
	return client
}

// persistTokens stores a rotated access/refresh token pair and keeps any
// cached client in sync.
func (a *App) persistTokens(access, refresh string) {
	a.accessToken, a.refreshToken = access, refresh
	if a.client != nil {
		a.client.Token, a.client.RefreshToken = access, refresh
	}
	_ = a.storage.SetSetting(context.Background(), "sync.access_token", access)
	_ = a.storage.SetSetting(context.Background(), "sync.refresh_token", refresh)
}

func (a *App) searchAll() {
	query := strings.TrimSpace(a.query)
	if query == "" || a.search {
		return
	}
	a.search = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		hits, err := a.storage.Search(a.ctx, query)
		a.window.Update(func() {
			a.search = false
			if err != nil {
				a.status = a.bgm().StatusSearchFailed(err.Error())
				return
			}
			a.hits = hits
			if len(hits) == 0 {
				a.status = a.bgm().StatusSearchEmpty(query)
			}
		})
	}()
}

func (a *App) coverFor(book core.Book) ui.ImageSource {
	if book.Cover == "" {
		return nil
	}
	if a.covers == nil {
		a.covers = make(map[string]ui.ImageSource)
	}
	if src, loaded := a.covers[book.ID]; loaded {
		return src
	}
	var src ui.ImageSource
	if a.library != nil {
		if data, err := a.library.Cover(context.Background(), book.ID); err == nil {
			src, _ = ui.DecodeImage(data)
		}
	}
	a.covers[book.ID] = src
	return src
}

func (a *App) deleteBook(book core.Book) {
	b := book
	m := a.bgm()
	a.askConfirm(
		m.BookDeleteConfirmTitle(b.Title),
		m.BookDeleteConfirmDetail(),
		m.CommonDelete(),
		m.CommonCancel(),
		true,
		func() { a.performDeleteBook(b) },
	)
}

func (a *App) performDeleteBook(book core.Book) {
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		delErr := a.storage.DeleteBook(a.ctx, book.ID)
		if delErr == nil {
			a.kickSync()
		}
		books, loadErr := a.storage.Books(a.ctx)
		a.window.Update(func() {
			a.busy = false
			if loadErr == nil {
				a.books = books
			}
			if delErr != nil {
				a.status = a.bgm().StatusBookDeleteFailed(delErr.Error())
				return
			}
			delete(a.covers, book.ID)
			a.status = a.bgm().StatusBookDeleted(book.Title)
		})
	}()
}

var importExts = map[string]bool{
	".epub": true, ".pdf": true, ".txt": true,
	".mobi": true, ".azw3": true, ".cbz": true, ".cbr": true, ".fb2": true,
	".md": true, ".markdown": true, ".html": true, ".htm": true,
}

func supportedExt(path string) bool {
	return importExts[strings.ToLower(filepath.Ext(path))]
}

func (a *App) importBooks() {
	m := a.bgm()
	a.busy, a.status = true, m.StatusImporting()
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: a.window, Title: m.DialogImportTitle(), Multiple: true,
			Filters: []mygo.FileFilter{{Name: m.DialogFilterEbooks(), Extensions: []string{"epub", "pdf", "txt", "md", "markdown", "html", "htm", "mobi", "azw3", "cbz", "cbr", "fb2"}}},
		})
		if err != nil {
			a.finishImport(0, []string{err.Error()})
			return
		}
		a.importPaths(paths)
	}()
}

// importPaths imports a list of files in the background.
func (a *App) importPaths(paths []string) {
	a.busy, a.status = true, a.bgm().StatusImporting()
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		added := 0
		var fails []string
		for _, path := range paths {
			created, err := a.library.Import(a.ctx, path)
			if err != nil {
				fails = append(fails, filepath.Base(path)+"："+err.Error())
				continue
			}
			if created {
				added++
			}
		}
		a.finishImport(added, fails)
	}()
}

func (a *App) finishImport(added int, fails []string) {
	books, loadErr := a.storage.Books(a.ctx)
	var err error
	if loadErr != nil {
		err = loadErr
	}
	if added > 0 {
		a.kickSync()
	}
	a.window.Update(func() {
		a.busy = false
		if loadErr == nil {
			a.books = books
		}
		a.status = a.bgm().StatusImported(added)
		if len(fails) > 0 {
			a.status = a.bgm().StatusImportedWithErrors(added, len(fails), fails[0])
		}
		if err != nil {
			a.status = a.bgm().StatusImportFailed(err.Error())
		}
	})
}

func formatDuration(seconds int64, m locales.Messages) string {
	if seconds < 60 {
		return m.StatsSeconds(int(seconds))
	}
	if seconds < 3600 {
		return m.StatsMinutes(int(seconds / 60))
	}
	return m.StatsHoursMinutes(int(seconds/3600), int(seconds%3600/60))
}

// statsView renders the local reading-time panel with clean Apple KPI cards.
func (a *App) statsView() {
	p := paletteFor()
	m := a.m()
	// TODO(mygo 1.0): .Background(p.ElevatedSubtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Gap(12), style.Padding(16, 18), style.Background(p.ElevatedSubtle), style.BorderWidth(1), style.BorderColor(p.Hairline), style.Radius(12)).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			ui.Text(m.StatsTitle()).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(style.Palette.Text))
			ui.Spacer()
			if ghostIconButton("stats-close", iconClose, m.StatsClose(), false, false) {
				a.statsOpen = false
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.statsLoading {
			ui.Text(m.StatsLoading()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
			return
		}
		ui.Row().Style(style.Gap(12)).Children(func() {
			kpi := func(label, value string) {
				// TODO(mygo 1.0): .Background(p.Elevated) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(style.Grow(1), style.Gap(2), style.Padding(10, 14), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Hairline), style.Radius(10)).Children(func() {
					ui.Text(label).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
					ui.Text(value).Style(style.FontSize(19), style.FontWeight(700), style.LetterSpacing(-0.3), style.TextColor(style.Palette.Text))
				})
			}
			kpi(m.StatsTotal(), formatDuration(a.statsTotal, m))
			kpi(m.StatsLast7Days(), formatDuration(a.statsWeek, m))
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(a.stats) == 0 {
			ui.Text(m.StatsEmpty()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
			return
		}
		maxSec := int64(1)
		for _, stat := range a.stats {
			if stat.Seconds > maxSec {
				maxSec = stat.Seconds
			}
		}
		ui.Column().Style(style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i, stat := range a.stats {
				title := a.bookTitle(stat.BookID)
				if title == "" {
					title = m.BookDeletedPlaceholder()
				}
				ratio := float64(stat.Seconds) / float64(maxSec)
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
						ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(500), style.Grow(1), style.SingleLine(true)).Key(fmt.Sprintf("stat-%d", i))
						ui.Text(formatDuration(stat.Seconds, m)).Style(style.FontSize(12), style.TextColor(style.Palette.Text))
						// TODO(mygo 1.0): .TextColor(p.TextTertiary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(m.StatsDays(stat.Days)).Style(style.FontSize(11.5), style.TextColor(p.TextTertiary), style.Width(56), style.TextAlign(style.End))
					})
					ui.ProgressBar(ratio).Style(style.Height(3), style.Radius(2))
				})
			}
		})
	})
}

func (a *App) toggleStats() {
	if a.statsOpen {
		a.statsOpen = false
		return
	}
	a.statsOpen, a.statsLoading = true, true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		stats, err := a.storage.ReadingStats(a.ctx)
		total, err2 := a.storage.ReadingTotal(a.ctx)
		week, err3 := a.storage.ReadingSince(a.ctx, 7)
		a.window.Update(func() {
			a.statsLoading = false
			if err != nil || err2 != nil || err3 != nil {
				a.status = a.bgm().StatsReadFailed()
				return
			}
			a.stats, a.statsTotal, a.statsWeek = stats, total, week
		})
	}()
}

func (a *App) sortLabel() string {
	m := a.bgm()
	switch a.sortBy {
	case "recent":
		return m.ShelfSortRecent()
	case "title":
		return m.ShelfSortTitle()
	case "author":
		return m.ShelfSortAuthor()
	case "progress":
		return m.ShelfSortProgress()
	}
	return m.ShelfSortAdded()
}

// setSort selects shelf ordering and persists it as a synced setting.
func (a *App) setSort(value string) {
	a.sortBy = value
	if a.storage == nil {
		return
	}
	if err := a.storage.SetSyncedSetting(a.ctx, "shelf.sort", a.sortBy); err == nil {
		a.kickSync()
	}
}

// cycleSort rotates shelf ordering.
func (a *App) cycleSort() {
	switch a.sortBy {
	case "":
		a.setSort("recent")
	case "recent":
		a.setSort("title")
	case "title":
		a.setSort("author")
	case "author":
		a.setSort("progress")
	default:
		a.setSort("")
	}
}

// applySyncedShelfPrefs reloads synced shelf sort and format filters when
// another device changed them.
func (a *App) applySyncedShelfPrefs() {
	if a.storage == nil {
		return
	}
	if sort, err := a.storage.Setting(a.ctx, "shelf.sort"); err == nil {
		a.sortBy = sort
	}
	if format, err := a.storage.Setting(a.ctx, "shelf.format"); err == nil {
		a.formatFilter = format
	}
}

// lastRead returns the book ID with the most recent reading progress.
func (a *App) lastRead() string {
	var id string
	var at int64
	for bookID, when := range a.progressAt {
		if when > at && a.progressBy[bookID] < 1 {
			id, at = bookID, when
		}
	}
	return id
}

// markFinished sets the book's progress to 100% keeping its locator.
func (a *App) markFinished(bookID string) {
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		loc, err := a.storage.Progress(a.ctx, bookID)
		if err == nil {
			loc.Percent = 1
			err = a.storage.SaveProgress(a.ctx, bookID, loc)
		}
		if err == nil {
			a.kickSync()
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusMarkFailed(err.Error())
				return
			}
			a.progressBy[bookID] = 1
			a.status = a.bgm().StatusMarkedFinished()
		})
	}()
}

// deleteShelf prompts with a custom dialog before removing the shelf; its
// member rows stay untouched and re-resolve to unshelved.
func (a *App) deleteShelf(id string) {
	m := a.bgm()
	name := a.shelfNameWith(id, m)
	a.askConfirm(
		m.ShelfDeleteCollectionConfirm(name),
		m.ShelfDeleteCollectionDetail(),
		m.CommonDelete(),
		m.CommonCancel(),
		true,
		func() { a.performDeleteShelf(id) },
	)
}

func (a *App) performDeleteShelf(id string) {
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := a.storage.DeleteShelf(a.ctx, id)
		if err == nil {
			a.kickSync()
		}
		shelves, loadErr := a.storage.Shelves(a.ctx)
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusShelfDeleteFailed(err.Error())
				return
			}
			if loadErr == nil {
				a.shelves = shelves
			}
			a.shelfFilter = ""
			for bookID, shelfID := range a.shelfByBook {
				if shelfID == id {
					delete(a.shelfByBook, bookID)
				}
			}
			a.status = a.bgm().StatusShelfDeleted()
		})
	}()
}

// removeTag untags the book currently in tag-editing mode.
func (a *App) removeTag(name string) {
	bookID := a.tagBook
	if bookID == "" {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := a.storage.UntagBook(a.ctx, bookID, name)
		if err == nil {
			a.kickSync()
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusTagRemoveFailed(err.Error())
				return
			}
			tags := a.tagsBy[bookID][:0]
			for _, t := range a.tagsBy[bookID] {
				if t != name {
					tags = append(tags, t)
				}
			}
			a.tagsBy[bookID] = tags
			a.tagNames, _ = a.storage.TagNames(a.ctx)
		})
	}()
}

// importFromURL downloads and imports a remote book link.
func (a *App) importFromURL() {
	raw := strings.TrimSpace(a.urlDraft)
	a.busy, a.status = true, a.bgm().StatusDownloading()
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		added, err := a.library.ImportURL(a.ctx, raw)
		_ = added
		var fails []string
		if err != nil {
			fails = []string{err.Error()}
		}
		a.finishImport(map[bool]int{true: 1, false: 0}[added], fails)
		if added {
			a.window.Update(func() { a.urlDraft = "" })
		}
	}()
}

// saveBookMeta persists a renamed title/author and syncs the book entity.
func (a *App) saveBookMeta() {
	id, title, author := a.editBook, strings.TrimSpace(a.editTitle), strings.TrimSpace(a.editAuthor)
	if id == "" || title == "" {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := a.storage.UpdateBookMeta(a.ctx, id, title, author)
		if err == nil {
			a.kickSync()
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusBookMetaFailed(err.Error())
				return
			}
			for i := range a.books {
				if a.books[i].ID == id {
					a.books[i].Title, a.books[i].Author = title, author
				}
			}
			a.editBook = ""
			a.status = a.bgm().StatusBookMetaSaved(title)
		})
	}()
}

var formatOrder = []string{"epub", "pdf", "txt", "md", "html", "mobi", "cbz", "cbr", "fb2"}

func (a *App) formatLabel() string {
	if a.formatFilter == "" {
		return a.bgm().CommonAll()
	}
	return strings.ToUpper(a.formatFilter)
}

// cycleFormat walks "" and the known formats, skipping formats no book uses.
func (a *App) cycleFormat() {
	order := append([]string{""}, formatOrder...)
	index := 0
	for i, format := range order {
		if format == a.formatFilter {
			index = i
		}
	}
	for step := 1; step <= len(order); step++ {
		next := order[(index+step)%len(order)]
		if next == "" || a.hasFormat(next) {
			a.formatFilter = next
			a.persistFormat()
			return
		}
	}
}

func (a *App) hasFormat(format string) bool {
	for _, book := range a.books {
		if book.Format == format {
			return true
		}
	}
	return false
}

func (a *App) setFormat(value string) {
	a.formatFilter = value
	a.persistFormat()
}

func (a *App) persistFormat() {
	if a.storage == nil {
		return
	}
	if err := a.storage.SetSyncedSetting(a.ctx, "shelf.format", a.formatFilter); err == nil {
		a.kickSync()
	}
}

// exportAllNotes writes a Markdown digest of every book's marks.
func (a *App) exportAllNotes() {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{DefaultPath: "emberquire-notes.md"})
	if err != nil || path == "" {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		data, err := export.All(a.ctx, a.storage, a.books)
		if err == nil && data == "" {
			err = errors.New(a.bgm().StatusNoNotesToExport())
		}
		if err == nil {
			err = os.WriteFile(path, []byte(data), 0o600)
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusExportFailed(err.Error())
				return
			}
			a.status = a.bgm().StatusExportedTo(path)
		})
	}()
}

// exportAllNotesJSON writes every book's bookmarks and notes as JSON.
func (a *App) exportAllNotesJSON() {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{DefaultPath: "emberquire-notes.json"})
	if err != nil || path == "" {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		data, err := export.AllJSON(a.ctx, a.storage, a.books)
		if err == nil && string(data) == "[]" {
			err = errors.New(a.bgm().StatusNoNotesToExport())
		}
		if err == nil {
			err = os.WriteFile(path, append(data, '\n'), 0o600)
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusExportFailed(err.Error())
				return
			}
			a.status = a.bgm().StatusExportedTo(path)
		})
	}()
}

// bookMatches reports whether a book matches the shelf query against
// title, author, and its tag names.
func (a *App) bookMatches(book core.Book, query string) bool {
	query = strings.ToLower(query)
	if strings.Contains(strings.ToLower(book.Title), query) || strings.Contains(strings.ToLower(book.Author), query) {
		return true
	}
	for _, tag := range a.tagsBy[book.ID] {
		if strings.Contains(strings.ToLower(tag), query) {
			return true
		}
	}
	return false
}

// saveShelfName persists a shelf rename and syncs the shelf entity.
func (a *App) saveShelfName() {
	id, name := a.renameShelf, strings.TrimSpace(a.shelfDraft)
	if id == "" || name == "" {
		return
	}
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := a.storage.RenameShelf(a.ctx, id, name)
		if err == nil {
			a.kickSync()
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusShelfRenameFailed(err.Error())
				return
			}
			for i := range a.shelves {
				if a.shelves[i].ID == id {
					a.shelves[i].Name = name
				}
			}
			a.renameShelf = ""
			a.status = a.bgm().StatusShelfRenamed(name)
		})
	}()
}

// setLastSync reloads the persisted last-sync timestamp into a display form.
func (a *App) setLastSync() {
	when, err := a.storage.Setting(a.ctx, "last_sync_at")
	if err != nil {
		return
	}
	if t, err := time.Parse(time.RFC3339, when); err == nil {
		a.lastSync = t.Local().Format("01-02 15:04")
	} else {
		a.lastSync = when
	}
}

// reorderShelf moves the active shelf one position and reloads the row.
func (a *App) reorderShelf(id string, dir int) {
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := a.storage.ReorderShelf(a.ctx, id, dir)
		if err == nil {
			a.kickSync()
		}
		shelves, _ := a.storage.Shelves(a.ctx)
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = a.bgm().StatusShelfReorderFailed(err.Error())
				return
			}
			a.shelves = shelves
		})
	}()
}
