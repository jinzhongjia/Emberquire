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
	"github.com/egoist/mygo/ui"
)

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
			StateKey:      "main", Content: ui.View(a.view),
		})
		a.window.OnFileDrop(func(e *mygo.FileDropEvent) {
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
func (a *App) askConfirmCtx(title, message, confirmText, cancelText string, destructive bool, onConfirm func(*ui.Context)) {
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

func (a *App) view(c *ui.Context) {
	systemDark := c.Theme().Dark
	c.SetTheme(emberTheme(c, a.appTheme, a.appAccent))
	a.processPendingNavigation()
	m := a.m(c)
	c.OnWindowShortcut(ui.Cmd, ui.KeyComma, func() {
		if !a.busy && a.reader == nil {
			a.screen = "account"
			a.loadDevices()
		}
	})
	defer renderConfirmDialog(c, &a.confirm, paletteFor(c), m)
	defer renderFootnoteDialog(c, a, m)
	defer renderBookInfoDialog(c, a, m)
	if a.reader != nil {
		a.readerView(c)
		return
	}
	if a.screen == "account" {
		a.accountView(c)
		return
	}
	t := c.Theme()
	p := paletteFor(c)
	bar := c.TitleBar()
	topBarH := max(float32(52), bar.Height)
	readingN, unreadN, doneN, unfiledN, byShelf := a.shelfCounts()
	sidebarBg := p.SidebarBg
	if c.Vibrancy() && c.Theme().Dark == systemDark {
		sidebarBg = ui.Transparent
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

	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		// Left translucent Apple Books sidebar.
		ui.Column(c).Width(220).FillHeight().Shrink(0).Background(sidebarBg).Children(func() {
			// Window traffic-light clearance & quiet brand header.
			brandTop := max(float32(14), bar.Bottom+10)
			if bar.Left == 0 {
				brandTop = 16
			}
			ui.Column(c).Shrink(0).DragWindow().Padding(brandTop, 16, 10, 16).Children(func() {
				ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, bookMark).Size(17, 17).TextColor(t.Accent)
					ui.Text(c, "Emberquire").FontSize(13.5).FontWeight(700).LetterSpacing(-0.2).TextColor(t.Text)
				})
			})

			sideSel := a.shelfFilter
			if sideSel == "" {
				sideSel = "__all__"
			}
			var addShelfAnchor ui.Element
			ui.Sidebar(c, &sideSel, func() {
				ui.SidebarSection(c, m.ShelfSectionLibrary(), nil, func() {
					allItem := ui.SidebarItem(c, "__all__", iconLibrary, m.ShelfFilterAll())
					if len(a.books) > 0 {
						allItem.Children(func() { ui.Badge(c, strconv.Itoa(len(a.books))) })
					}
					rItem := ui.SidebarItem(c, "reading", iconReading, m.ShelfFilterReading())
					if readingN > 0 {
						rItem.Children(func() { ui.Badge(c, strconv.Itoa(readingN)) })
					}
					uItem := ui.SidebarItem(c, "unread", iconUnread, m.ShelfFilterUnread())
					if unreadN > 0 {
						uItem.Children(func() { ui.Badge(c, strconv.Itoa(unreadN)) })
					}
					dItem := ui.SidebarItem(c, "done", iconDone, m.ShelfFilterDone())
					if doneN > 0 {
						dItem.Children(func() { ui.Badge(c, strconv.Itoa(doneN)) })
					}
					if len(a.shelves) > 0 || a.shelfFilter == "-" {
						nfItem := ui.SidebarItem(c, "-", iconUnfiled, m.ShelfFilterUnfiled())
						if unfiledN > 0 {
							nfItem.Children(func() { ui.Badge(c, strconv.Itoa(unfiledN)) })
						}
					}
				})
				ui.SidebarSection(c, m.ShelfSectionCollections(), nil, func() {
					for _, shelf := range a.shelves {
						s := shelf
						item := ui.SidebarItem(c, s.ID, iconShelf, s.Name)
						if count := byShelf[s.ID]; count > 0 {
							item.Children(func() { ui.Badge(c, strconv.Itoa(count)) })
						}
						item.ContextMenu(func(menu *ui.Menu) {
							if menu.Item(m.ShelfMoveUp()).Chosen() {
								a.reorderShelf(s.ID, -1)
							}
							if menu.Item(m.ShelfMoveDown()).Chosen() {
								a.reorderShelf(s.ID, 1)
							}
							if menu.Item(m.ShelfRenameEllipsis()).Chosen() {
								a.renameShelf, a.shelfDraft = s.ID, s.Name
							}
							menu.Separator()
							if menu.Item(m.ShelfDeleteCollection()).Chosen() {
								a.deleteShelf(s.ID)
							}
						})
					}
					addShelfAnchor = ui.ButtonBase(c).Key("shelf-new-toggle").Row().AlignItems(ui.Center).Justify(ui.Start).Gap(7).Padding(6, 8).Radius(7).WidthPercent(100)
					if addShelfAnchor.Hovered() {
						addShelfAnchor.Background(t.SurfaceHover)
					}
					addShelfAnchor.Children(func() {
						ui.Icon(c, iconPlus).Size(14, 14).TextColor(t.TextMuted)
						ui.Text(c, m.ShelfNewCollection()).FontSize(13).TextColor(t.TextMuted)
					})
					if addShelfAnchor.Clicked() {
						a.newShelfOpen = !a.newShelfOpen
					}
				})
				if len(a.tagNames) > 0 {
					ui.SidebarSection(c, m.ShelfSectionTags(), nil, func() {
						for _, tag := range a.tagNames {
							n := tag
							ui.SidebarItem(c, "@"+n, iconTag, "#"+n)
						}
					})
				}
			}).Background(ui.Transparent).Grow(1)
			if sideSel == "__all__" {
				a.shelfFilter = ""
			} else {
				a.shelfFilter = sideSel
			}
			ui.PopoverBase(c, addShelfAnchor, &a.newShelfOpen, func(panel ui.Element) {
				styleApplePopover(panel, p)
				panel.Children(func() {
					ui.Text(c, m.ShelfNewCollectionTitle()).FontSize(13).FontWeight(600)
					ui.TextInput(c, &a.newShelf).Placeholder(m.ShelfCollectionPlaceholder()).Label(m.ShelfCollectionLabel()).Width(220)
					ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
						if ui.Button(c, m.CommonCancel()).Clicked() {
							a.newShelfOpen = false
						}
						if ui.PrimaryButton(c, m.CommonCreate()).Key("shelf-new").Disabled(a.busy || strings.TrimSpace(a.newShelf) == "").Clicked() {
							a.newShelfOpen = false
							a.createShelf()
						}
					})
				})
			})

			ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
			ui.Column(c).Padding(8, 10, 12, 10).Gap(2).AlignItems(ui.Stretch).Children(func() {
				statsBtn := ui.ButtonBase(c).Key("stats-toggle").Row().AlignItems(ui.Center).Justify(ui.Start).Gap(7).Padding(5, 8).Radius(7).WidthPercent(100)
				statsCol := t.TextMuted
				switch {
				case a.statsOpen:
					statsBtn.Background(t.Accent.Alpha(0.14))
					statsCol = t.Accent
				case statsBtn.Hovered():
					statsBtn.Background(t.SurfaceHover)
					statsCol = t.Text
				}
				statsBtn.Children(func() {
					ui.Icon(c, iconChart).Size(14, 14).TextColor(statsCol)
					ui.Text(c, m.ShelfReadingStats()).FontSize(12.5).FontWeight(500).TextColor(statsCol)
				})
				if statsBtn.Clicked() {
					a.toggleStats()
				}
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					acctBtn := ui.ButtonBase(c).Key("account").Disabled(a.busy).Row().AlignItems(ui.Center).Justify(ui.Start).Gap(7).Padding(5, 8).Radius(7).Grow(1)
					acctCol := t.TextMuted
					if acctBtn.Hovered() && !a.busy {
						acctBtn.Background(t.SurfaceHover)
						acctCol = t.Text
					}
					acctBtn.Children(func() {
						ui.Icon(c, iconSettings).Size(14, 14).TextColor(acctCol)
						ui.Text(c, m.ShelfSettings()).FontSize(12.5).FontWeight(500).TextColor(acctCol).SingleLine().Grow(1)
						if a.account != "" {
							ui.Box(c).Size(6, 6).Radius(999).Background(t.Success)
						}
					})
					if acctBtn.Clicked() {
						a.screen = "account"
						a.loadDevices()
					}
					if a.engine.Load() != nil {
						if ghostIconButton(c, "sync", iconSync, m.ShelfSyncNow(), false, a.busy) {
							a.syncNow()
						}
					}
				})
			})
		})

		// Crisp 1px vertical hairline separating sidebar and canvas.
		ui.Box(c).Width(1).FillHeight().Background(p.Hairline)

		// Right main library canvas.
		ui.Column(c).Grow(1).FillHeight().Background(t.Background).Children(func() {
			// Unified top toolbar.
			var moreAnchor ui.Element
			ui.Row(c).Height(topBarH).Shrink(0).DragWindow().Padding(0, 24).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, a.currentShelfTitle(m)).FontSize(17).FontWeight(700).LetterSpacing(-0.25).SingleLine()
					ui.Text(c, m.ShelfBookCount(len(a.books))).FontSize(12).TextColor(t.TextMuted)
				})
				for _, shelf := range a.shelves {
					if shelf.ID != a.shelfFilter {
						continue
					}
					s := shelf
					ui.PopoverMenuButton(c, m.CommonManage(), func(menu *ui.Menu) {
						if menu.Item(m.ShelfMoveUp()).Chosen() {
							a.reorderShelf(s.ID, -1)
						}
						if menu.Item(m.ShelfMoveDown()).Chosen() {
							a.reorderShelf(s.ID, 1)
						}
						if menu.Item(m.ShelfRenameEllipsis()).Chosen() {
							a.renameShelf, a.shelfDraft = s.ID, s.Name
						}
						menu.Separator()
						if menu.Item(m.ShelfDeleteCollection()).Chosen() {
							a.deleteShelf(s.ID)
						}
					}, appleMenuOpts(p)).FontSize(12.5).Padding(4, 9).Radius(7)
					break
				}
				if a.formatFilter != "" {
					if ui.Button(c, m.ShelfFormatFilterPill(strings.ToUpper(a.formatFilter))).Key("clear-format").FontSize(12).Padding(3, 9).Radius(999).Clicked() {
						a.setFormat("")
					}
				}
				ui.Spacer(c)
				searchEl := ui.SearchField(c, &a.query).Placeholder(m.ShelfSearchPlaceholder()).Label(m.ShelfSearchLabel()).Width(220)
				if searchEl.Submitted() && strings.TrimSpace(a.query) != "" && !a.busy && !a.search {
					a.searchAll()
				}
				if strings.TrimSpace(a.query) != "" {
					if ghostTextButton(c, "search", iconSearch, m.ShelfFullTextSearch(), false, a.busy || a.search) {
						a.searchAll()
					}
				}
				moreAnchor = ui.PopoverMenuButton(c, m.ShelfOrganize(), func(menu *ui.Menu) {
					menu.Submenu(m.ShelfSort(), func(menu *ui.Menu) {
						for _, opt := range []struct{ value, label string }{
							{"", m.ShelfSortAdded()},
							{"recent", m.ShelfSortRecent()},
							{"title", m.ShelfSortTitle()},
							{"author", m.ShelfSortAuthor()},
							{"progress", m.ShelfSortProgress()},
						} {
							if menu.Item(opt.label).Radio(a.sortBy == opt.value).Chosen() {
								a.setSort(opt.value)
							}
						}
					})
					menu.Submenu(m.ShelfFormat(), func(menu *ui.Menu) {
						if menu.Item(m.CommonAll()).Radio(a.formatFilter == "").Chosen() {
							a.setFormat("")
						}
						for _, format := range formatOrder {
							if menu.Item(strings.ToUpper(format)).Radio(a.formatFilter == format).Chosen() {
								a.setFormat(format)
							}
						}
					})
					menu.Separator()
					if menu.Item(m.ShelfImportFromURLEllipsis()).Chosen() {
						a.urlOpen = true
					}
					menu.Separator()
					if menu.Item(m.ShelfExportMarkdown()).Chosen() {
						a.exportAllNotes()
					}
					if menu.Item(m.ShelfExportJSON()).Chosen() {
						a.exportAllNotesJSON()
					}
				}, appleMenuOpts(p))
				moreAnchor.FontSize(13).Padding(5, 10).Radius(7)
				if ui.PrimaryButton(c, m.ShelfImportBooks()).Disabled(a.busy).FontSize(13).Padding(5, 12).Radius(8).Clicked() {
					a.importBooks()
				}
			})
			ui.Box(c).Height(1).FillWidth().Background(p.Hairline)

			ui.PopoverBase(c, moreAnchor, &a.urlOpen, func(panel ui.Element) {
				styleApplePopover(panel, p)
				panel.Children(func() {
					ui.Text(c, m.ShelfImportFromURL()).FontSize(13).FontWeight(600)
					ui.TextInput(c, &a.urlDraft).Placeholder(m.ShelfURLPlaceholder()).Label(m.ShelfURLLabel()).Width(280)
					ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
						if ui.Button(c, m.CommonCancel()).Clicked() {
							a.urlOpen = false
						}
						if ui.PrimaryButton(c, m.ShelfImport()).Key("url-import").Disabled(a.busy || strings.TrimSpace(a.urlDraft) == "").Clicked() {
							a.urlOpen = false
							a.importFromURL()
						}
					})
				})
			})

			// Main content area.
			ui.Column(c).Grow(1).Padding(20, 28, 12, 28).Gap(16).Children(func() {
				if a.tagBook != "" {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Padding(10, 14).Background(p.ElevatedSubtle).Border(1, p.Hairline).Radius(10).Children(func() {
						ui.Icon(c, iconTag).Size(14, 14).TextColor(t.TextMuted)
						ui.Text(c, m.BookAddTagHeader(a.bookTitle(a.tagBook))).FontSize(12.5).TextColor(t.TextMuted)
						for _, name := range a.tagsBy[a.tagBook] {
							n := name
							if ui.Button(c, "#"+n+" ×").Key("untag-"+n).Disabled(a.busy).FontSize(12).Radius(999).Padding(2, 9).Clicked() {
								a.removeTag(n)
							}
						}
						ui.TextInput(c, &a.tagDraft).Placeholder(m.BookTagPlaceholder()).Width(140)
						if ui.PrimaryButton(c, m.CommonAdd()).Key("tag-add").Disabled(a.busy || strings.TrimSpace(a.tagDraft) == "").FontSize(12.5).Padding(4, 10).Clicked() {
							a.addTag()
						}
						if ui.Button(c, m.CommonCancel()).Key("tag-cancel").FontSize(12.5).Padding(4, 10).Clicked() {
							a.tagBook, a.tagDraft = "", ""
						}
					})
				}
				if a.renameShelf != "" {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(10, 14).Background(p.ElevatedSubtle).Border(1, p.Hairline).Radius(10).Children(func() {
						ui.Text(c, m.ShelfRenameCollection()).FontSize(12.5).TextColor(t.TextMuted)
						ui.TextInput(c, &a.shelfDraft).Placeholder(m.ShelfCollectionPlaceholder()).Width(180)
						if ui.PrimaryButton(c, m.ShelfSaveCollectionName()).Key("shelf-rename-save").Disabled(a.busy || strings.TrimSpace(a.shelfDraft) == "").FontSize(12.5).Padding(4, 10).Clicked() {
							a.saveShelfName()
						}
						if ui.Button(c, m.ShelfCancelRename()).Key("shelf-rename-cancel").FontSize(12.5).Padding(4, 10).Clicked() {
							a.renameShelf = ""
						}
					})
				}
				if a.editBook != "" {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(10, 14).Background(p.ElevatedSubtle).Border(1, p.Hairline).Radius(10).Children(func() {
						ui.Text(c, m.BookEditInfoHeader()).FontSize(12.5).TextColor(t.TextMuted)
						ui.TextInput(c, &a.editTitle).Placeholder(m.BookTitlePlaceholder()).Width(200)
						ui.TextInput(c, &a.editAuthor).Placeholder(m.BookAuthorPlaceholder()).Width(160)
						if ui.PrimaryButton(c, m.BookSaveInfo()).Key("meta-save").Disabled(a.busy || strings.TrimSpace(a.editTitle) == "").FontSize(12.5).Padding(4, 10).Clicked() {
							a.saveBookMeta()
						}
						if ui.Button(c, m.CommonCancel()).Key("meta-cancel").FontSize(12.5).Padding(4, 10).Clicked() {
							a.editBook = ""
						}
					})
				}
				if a.statsOpen {
					a.statsView(c)
				}
				if a.search {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 12).Background(p.ElevatedSubtle).Border(1, p.Hairline).Radius(10).Children(func() {
						ui.Text(c, m.ShelfSearchingFullText()).FontSize(12.5).TextColor(t.TextMuted)
					})
				}
				if len(a.hits) > 0 {
					ui.Column(c).Gap(6).Padding(12, 14).Background(p.ElevatedSubtle).Border(1, p.Hairline).Radius(12).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Children(func() {
							ui.Text(c, m.ShelfSearchResults(len(a.hits))).FontSize(12).FontWeight(600).TextColor(t.TextMuted)
							ui.Spacer(c)
							if ghostIconButton(c, "clear-hits", iconClose, m.CommonClearResults(), false, false) {
								a.hits = nil
							}
						})
						for i, hit := range a.hits {
							h := hit
							ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(6, 10).Background(p.Elevated).Border(1, p.Hairline).Radius(8).Children(func() {
								ui.Text(c, h.Book.Title+" · "+h.Snippet).FontSize(12.5).Grow(1).SingleLine()
								if ui.Button(c, m.ShelfOpenBook(h.Book.Title)).Key(fmt.Sprintf("hit-%d", i)).Disabled(a.busy).FontSize(12).Padding(3, 9).Clicked() {
									a.openBookAt(h.Book.ID, h.Index())
								}
							})
						}
					})
				}

				// Continue Reading hero strip on default unfiltered shelf view.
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
							ui.Row(c).Gap(14).AlignItems(ui.Center).Padding(12, 16).Background(p.ElevatedSubtle).Border(1, p.Hairline).Radius(12).Children(func() {
								ui.Box(c).Size(38, 54).Radius(2, 4, 4, 2).Clip().Shadow(0, 3, 10, -1, p.BookShadow).Children(func() {
									renderBookCoverThumb(c, lastBook, a.coverFor(lastBook), 38, 54, p)
								})
								ui.Column(c).Gap(3).Grow(1).Children(func() {
									ui.Text(c, m.ShelfContinueReading()).FontSize(11).FontWeight(600).TextColor(t.Accent)
									ui.Text(c, lastBook.Title).FontSize(14.5).FontWeight(600).TextColor(t.Text).SingleLine()
									ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
										if lastBook.Author != "" {
											ui.Text(c, lastBook.Author).FontSize(12).TextColor(t.TextMuted).SingleLine()
										}
										if pct > 0 {
											ui.Progress(c, pct).Height(3).Width(140).Radius(2)
											ui.Textf(c, "%.0f%%", pct*100).FontSize(11).TextColor(p.TextTertiary)
										}
									})
								})
								if ui.PrimaryButton(c, m.ShelfContinueReading()).Key("continue").Disabled(a.busy).FontSize(13).Padding(6, 14).Radius(8).Clicked() {
									a.openBook(lastBook.ID)
								}
							})
						}
					}
				}

				switch {
				case len(a.books) == 0:
					ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
						ui.Column(c).Size(56, 56).Center().Background(t.Surface).Radius(16).Children(func() {
							ui.Icon(c, iconReading).Size(26, 26).TextColor(t.TextMuted)
						})
						ui.Text(c, m.ShelfEmptyTitle()).FontSize(17).FontWeight(600).TextColor(t.Text)
						ui.Text(c, m.ShelfEmptySubtitle()).FontSize(13).TextColor(t.TextMuted)
						ui.Row(c).Gap(10).Padding(6, 0, 0, 0).Children(func() {
							if ui.PrimaryButton(c, m.ShelfImportBooks()).Disabled(a.busy).Padding(6, 16).Radius(8).Clicked() {
								a.importBooks()
							}
							if ui.Button(c, m.ShelfImportFromURL()).Disabled(a.busy).Padding(6, 14).Radius(8).Clicked() {
								a.urlOpen = true
							}
						})
					})
				case len(filtered) == 0:
					ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
						ui.Text(c, m.ShelfFilteredEmpty()).FontSize(15).FontWeight(500).TextColor(t.TextMuted)
						if ui.Button(c, m.CommonResetFilters()).Padding(5, 14).Radius(8).Clicked() {
							a.shelfFilter = ""
							a.query = ""
							if a.formatFilter != "" {
								a.setFormat("")
							}
						}
					})
				default:
					ui.GridView(c, &a.grid, len(filtered), 164, 286, func(i int) {
						b := filtered[i]
						percent := a.progressBy[b.ID]
						menu := func(menu *ui.Menu) {
							if menu.Item(m.BookInfoEllipsis()).Chosen() {
								a.openBookInfo(b.ID)
							}
							if menu.Item(m.BookTagsEllipsis()).Chosen() {
								a.tagBook = b.ID
								a.tagDraft = ""
							}
							if menu.Item(m.BookEditInfoEllipsis()).Chosen() {
								a.editBook, a.editTitle, a.editAuthor = b.ID, b.Title, b.Author
							}
							_, nextName := a.nextShelfID(b.ID)
							if menu.Item(m.BookMoveTo(truncateLabel(nextName, 8))).Chosen() {
								a.moveBookShelf(b.ID)
							}
							if percent > 0 && percent < 1 {
								if menu.Item(m.BookMarkFinished()).Chosen() {
									a.markFinished(b.ID)
								}
							}
							menu.Separator()
							if menu.Item(m.BookDeleteEllipsis()).Chosen() {
								a.deleteBook(b)
							}
						}
						bookCoverCard(c, b, a.coverFor(b), percent, p, m, func() { a.openBook(b.ID) }, menu)
					}).Grow(1).Gap(22)
				}
			})

			// Quiet status footer.
			if a.status != "" || a.lastSync != "" {
				ui.Box(c).Height(1).FillWidth().Background(p.Hairline)
				ui.Row(c).Padding(6, 28, 8, 28).AlignItems(ui.Center).Children(func() {
					if a.status != "" {
						ui.Text(c, a.status).FontSize(12).TextColor(t.TextMuted).SingleLine()
					}
					ui.Spacer(c)
					if a.lastSync != "" {
						ui.Text(c, m.ShelfLastSynced(a.lastSync)).FontSize(11.5).TextColor(p.TextTertiary)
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
func (a *App) statsView(c *ui.Context) {
	t := c.Theme()
	p := paletteFor(c)
	m := a.m(c)
	ui.Column(c).Gap(12).Padding(16, 18).Background(p.ElevatedSubtle).Border(1, p.Hairline).Radius(12).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, m.StatsTitle()).FontSize(14).FontWeight(600).TextColor(t.Text)
			ui.Spacer(c)
			if ghostIconButton(c, "stats-close", iconClose, m.StatsClose(), false, false) {
				a.statsOpen = false
			}
		})
		if a.statsLoading {
			ui.Text(c, m.StatsLoading()).FontSize(12.5).TextColor(t.TextMuted)
			return
		}
		ui.Row(c).Gap(12).Children(func() {
			kpi := func(label, value string) {
				ui.Column(c).Grow(1).Gap(2).Padding(10, 14).Background(p.Elevated).Border(1, p.Hairline).Radius(10).Children(func() {
					ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(t.TextMuted)
					ui.Text(c, value).FontSize(19).FontWeight(700).LetterSpacing(-0.3).TextColor(t.Text)
				})
			}
			kpi(m.StatsTotal(), formatDuration(a.statsTotal, m))
			kpi(m.StatsLast7Days(), formatDuration(a.statsWeek, m))
		})
		if len(a.stats) == 0 {
			ui.Text(c, m.StatsEmpty()).FontSize(12.5).TextColor(t.TextMuted)
			return
		}
		maxSec := int64(1)
		for _, stat := range a.stats {
			if stat.Seconds > maxSec {
				maxSec = stat.Seconds
			}
		}
		ui.Column(c).Gap(8).Children(func() {
			for i, stat := range a.stats {
				title := a.bookTitle(stat.BookID)
				if title == "" {
					title = m.BookDeletedPlaceholder()
				}
				ratio := float64(stat.Seconds) / float64(maxSec)
				ui.Column(c).Gap(4).Children(func() {
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Text(c, title).FontSize(12.5).FontWeight(500).Grow(1).SingleLine().Key(fmt.Sprintf("stat-%d", i))
						ui.Text(c, formatDuration(stat.Seconds, m)).FontSize(12).TextColor(t.Text)
						ui.Text(c, m.StatsDays(stat.Days)).FontSize(11.5).TextColor(p.TextTertiary).Width(56).TextAlign(ui.End)
					})
					ui.Progress(c, ratio).Height(3).Radius(2)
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
