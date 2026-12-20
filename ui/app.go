package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type App struct {
	storage      *store.Store
	library      *library.Library
	books        []core.Book
	covers       map[string]ui.ImageSource
	query        string
	status       string
	busy         bool
	window       *mygo.Window
	grid         ui.GridState
	reader       *render.Session
	webview      *mygo.WebView
	panel        string
	marks        []core.Bookmark
	notes        []core.Annotation
	hideAINotes  bool
	shelves      []core.Shelf
	shelfByBook  map[string]string // bookID → shelfID (first membership)
	shelfFilter  string            // ""=all, "-"=unshelved, "reading"=在读, else shelfID
	progressBy   map[string]float64
	progressAt   map[string]int64
	markCounts   map[string][2]int
	sortBy       string // ""=added, "recent"=last read, "title", "author", "progress"
	formatFilter string // ""=all, else e.g. "epub"
	statsOpen    bool
	statsLoading bool
	stats        []core.ReadingStat
	statsTotal   int64
	statsWeek    int64
	lastSync     string
	newShelf     string
	urlDraft     string
	tagsBy       map[string][]string // bookID → tag names
	tagNames     []string
	tagBook      string // book currently receiving a tag
	renameShelf  string // shelf currently being renamed
	shelfDraft   string
	editBook     string // book whose metadata is being edited
	editTitle    string
	editAuthor   string
	tagDraft     string
	draftNote    string
	editMark     string
	markDraft    string
	noteColor    string
	editNoteID   string
	bookQuery    string
	bookHits     []core.SearchHit
	bookSearch   bool
	aiBase       string
	aiLive       string
	streamMu     sync.Mutex
	streamText   string
	aiModel      string
	aiEmbed      string
	aiSummary    string
	aiKey        string
	aiQuestion   string
	aiBusy       bool
	convID       string
	convos       []core.Conversation
	chat         []core.Message
	hits         []core.SearchHit
	search       bool
	client       *esync.Client
	engine       atomic.Pointer[esync.Engine]
	syncCancel   context.CancelFunc
	screen       string
	account      string
	devices      []esync.Device
	uploadBooks  bool
	accessToken  string
	refreshToken string
	syncServer   string
	syncEmail    string
	syncCode     string
	codeSent     bool
	syncKey      *esync.Key
	e2eeChecked  bool
	e2eeEnabled  bool
	passphrase   string
	scale        float64
	font         string
	leading      float64
	vertical     bool
	sliderFor    int
	sliderPos    float64
	theme        string
	styleN       int
	active       atomic.Pointer[render.Session]
	ctx          context.Context
	cancel       context.CancelFunc
	jobs         sync.WaitGroup
}

func New(storage *store.Store, lib *library.Library) (*App, error) {
	books, err := storage.Books(context.Background())
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{storage: storage, library: lib, books: books, ctx: ctx, cancel: cancel, scale: 1}
	if value, err := storage.Setting(ctx, "reader.font_scale"); err == nil {
		if scale, perr := strconv.ParseFloat(value, 64); perr == nil {
			a.scale = scale
		}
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
	if v, err := storage.Setting(ctx, "reader.vertical"); err == nil {
		a.vertical = v == "1"
	}
	if sort, err := storage.Setting(ctx, "shelf.sort"); err == nil {
		a.sortBy = sort
	}
	if format, err := storage.Setting(ctx, "shelf.format"); err == nil {
		a.formatFilter = format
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
	for _, s := range a.shelves {
		if s.ID == id {
			return s.Name
		}
	}
	return "未归档"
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
	if err := mygo.Protocol.HandleFunc("book", func(w http.ResponseWriter, r *http.Request) {
		if session := a.active.Load(); session != nil {
			session.ServeHTTP(w, r)
		} else {
			http.NotFound(w, r)
		}
	}); err != nil {
		return err
	}
	defer mygo.Protocol.Unhandle("book")
	mygo.App.WhenReady(func() {
		a.window = mygo.NewWindow(mygo.WindowOptions{
			Title: "Emberquire", Width: 1080, Height: 720, MinWidth: 640, MinHeight: 480,
			StateKey: "main", Content: ui.View(a.view),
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

func (a *App) view(c *ui.Context) {
	c.SetTheme(emberTheme(c))
	if a.reader != nil {
		a.readerView(c)
		return
	}
	if a.screen == "account" {
		a.accountView(c)
		return
	}
	t := c.Theme()
	chip := func(label, key string, active, disabled bool, onClick func()) {
		var el ui.Element
		if active {
			el = ui.PrimaryButton(c, label)
		} else {
			el = ui.Button(c, label)
		}
		el.Key(key).Radius(15).Padding(4, 12).Disabled(disabled)
		if el.Clicked() {
			onClick()
		}
	}
	ui.Column(c).Fill().Gap(12).Padding(24).Children(func() {
		// Brand header
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Width(40).Height(40).AlignItems(ui.Center).Justify(ui.Center).Background(t.Accent).Radius(12).Children(func() {
				ui.Icon(c, bookMark).Size(24, 24).TextColor(t.AccentText)
			})
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, "Emberquire").FontSize(28).Bold().LetterSpacing(-0.3)
				ui.Text(c, "本地优先的阅读书库").FontSize(13).TextColor(t.TextMuted)
			})
			ui.Spacer(c)
			if a.account != "" {
				ui.Text(c, a.account).FontSize(13).TextColor(t.TextMuted)
			}
			if a.engine.Load() != nil {
				if ui.PrimaryButton(c, "同步").Key("sync").Disabled(a.busy).Clicked() {
					a.syncNow()
				}
			}
			if ui.Button(c, "账号").Key("account").Disabled(a.busy).Clicked() {
				a.screen = "account"
				a.loadDevices()
			}
		})
		// Primary actions
		ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
			ui.TextInput(c, &a.query).Placeholder("搜索书名、作者或标签…").Label("搜索").Width(330)
			if ui.Button(c, "全文搜索").Key("search").Disabled(a.busy || a.search || strings.TrimSpace(a.query) == "").Clicked() {
				a.searchAll()
			}
			if ui.PrimaryButton(c, "导入书籍").Disabled(a.busy).Clicked() {
				a.importBooks()
			}
			if last := a.lastRead(); last != "" {
				if ui.Button(c, "继续《"+truncateLabel(a.bookTitle(last), 12)+"》").Key("continue").Disabled(a.busy).Clicked() {
					a.openBook(last)
				}
			}
			if ui.Button(c, "导出 Markdown").Key("export-all").Disabled(a.busy).Clicked() {
				a.exportAllNotes()
			}
			if ui.Button(c, "导出 JSON").Key("export-all-json").Disabled(a.busy).Clicked() {
				a.exportAllNotesJSON()
			}
		})
		// Reading-state filters and sorting
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			chip("全部", "shelf-all", a.shelfFilter == "", false, func() { a.shelfFilter = "" })
			chip("未归档", "shelf-none", a.shelfFilter == "-", false, func() { a.shelfFilter = "-" })
			chip("在读", "shelf-reading", a.shelfFilter == "reading", false, func() { a.shelfFilter = "reading" })
			chip("未读", "shelf-unread", a.shelfFilter == "unread", false, func() { a.shelfFilter = "unread" })
			chip("读完", "shelf-done", a.shelfFilter == "done", false, func() { a.shelfFilter = "done" })
			if ui.Button(c, "统计").Key("stats").Radius(15).Padding(4, 12).Clicked() {
				a.toggleStats()
			}
			if ui.Button(c, "排序："+a.sortLabel()).Key("sort").Radius(15).Padding(4, 12).Clicked() {
				a.cycleSort()
			}
			if ui.Button(c, "格式："+a.formatLabel()).Key("format").Radius(15).Padding(4, 12).Clicked() {
				a.cycleFormat()
			}
		})
		// Shelves and import sources
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			for _, shelf := range a.shelves {
				s := shelf
				chip(s.Name, "shelf-"+s.ID, a.shelfFilter == s.ID, false, func() { a.shelfFilter = s.ID })
				if a.shelfFilter == s.ID {
					if ui.Button(c, "前移").Key("shelfup-"+s.ID).Disabled(a.busy).Radius(8).Padding(4, 8).Clicked() {
						a.reorderShelf(s.ID, -1)
					}
					if ui.Button(c, "后移").Key("shelfdn-"+s.ID).Disabled(a.busy).Radius(8).Padding(4, 8).Clicked() {
						a.reorderShelf(s.ID, 1)
					}
					if ui.Button(c, "改名").Key("renshelf-"+s.ID).Disabled(a.busy).Radius(8).Padding(4, 8).Clicked() {
						a.renameShelf, a.shelfDraft = s.ID, s.Name
					}
					if ui.Button(c, "删除").Key("delshelf-"+s.ID).Disabled(a.busy).Radius(8).Padding(4, 8).Clicked() {
						a.deleteShelf(s.ID)
					}
				}
			}
			ui.TextInput(c, &a.newShelf).Placeholder("新分组名").Width(136)
			if ui.Button(c, "新建分组").Key("shelf-new").Disabled(a.busy || strings.TrimSpace(a.newShelf) == "").Clicked() {
				a.createShelf()
			}
			ui.TextInput(c, &a.urlDraft).Placeholder("https://…/book.epub").Width(190)
			if ui.Button(c, "链接导入").Key("url-import").Disabled(a.busy || strings.TrimSpace(a.urlDraft) == "").Clicked() {
				a.importFromURL()
			}
		})
		if len(a.tagNames) > 0 {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, "标签").FontSize(13).TextColor(t.TextMuted)
				for _, name := range a.tagNames {
					n := name
					chip("#"+n, "tag-"+n, a.shelfFilter == "@"+n, false, func() { a.shelfFilter = "@" + n })
				}
			})
		}
		if a.tagBook != "" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 12).Background(t.Surface).Border(1, t.Border).Radius(10).Children(func() {
				ui.Text(c, "给《"+a.bookTitle(a.tagBook)+"》加标签：").TextColor(t.TextMuted)
				for _, name := range a.tagsBy[a.tagBook] {
					n := name
					if ui.Button(c, "#"+n+" ×").Key("untag-"+n).Disabled(a.busy).Radius(12).Padding(3, 8).Clicked() {
						a.removeTag(n)
					}
				}
				ui.TextInput(c, &a.tagDraft).Placeholder("标签名").Width(150)
				if ui.PrimaryButton(c, "添加").Key("tag-add").Disabled(a.busy || strings.TrimSpace(a.tagDraft) == "").Clicked() {
					a.addTag()
				}
				if ui.Button(c, "取消").Key("tag-cancel").Clicked() {
					a.tagBook, a.tagDraft = "", ""
				}
			})
		}
		if a.renameShelf != "" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 12).Background(t.Surface).Border(1, t.Border).Radius(10).Children(func() {
				ui.Text(c, "重命名分组：").TextColor(t.TextMuted)
				ui.TextInput(c, &a.shelfDraft).Placeholder("分组名").Width(180)
				if ui.PrimaryButton(c, "保存组名").Key("shelf-rename-save").Disabled(a.busy || strings.TrimSpace(a.shelfDraft) == "").Clicked() {
					a.saveShelfName()
				}
				if ui.Button(c, "取消改名").Key("shelf-rename-cancel").Clicked() {
					a.renameShelf = ""
				}
			})
		}
		if a.editBook != "" {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 12).Background(t.Surface).Border(1, t.Border).Radius(10).Children(func() {
				ui.Text(c, "编辑《"+a.bookTitle(a.editBook)+"》：").TextColor(t.TextMuted)
				ui.TextInput(c, &a.editTitle).Placeholder("书名").Width(200)
				ui.TextInput(c, &a.editAuthor).Placeholder("作者").Width(160)
				if ui.PrimaryButton(c, "保存信息").Key("meta-save").Disabled(a.busy || strings.TrimSpace(a.editTitle) == "").Clicked() {
					a.saveBookMeta()
				}
				if ui.Button(c, "取消编辑").Key("meta-cancel").Clicked() {
					a.editBook = ""
				}
			})
		}
		if a.statsOpen {
			a.statsView(c)
		}
		ui.Textf(c, "%d 本书  ·  EPUB / PDF / TXT / MD / HTML / MOBI / CBZ / CBR / FB2", len(a.books)).FontSize(13).TextColor(t.TextMuted)
		if a.search {
			ui.Text(c, "正在搜索全文…").TextColor(t.TextMuted)
		}
		for i, hit := range a.hits {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(6, 10).Background(t.Surface).Border(1, t.Border).Radius(8).Children(func() {
				ui.Text(c, hit.Book.Title+" · "+hit.Snippet).Grow(1).SingleLine()
				if ui.Button(c, "打开 "+hit.Book.Title).Key(fmt.Sprintf("hit-%d", i)).Disabled(a.busy).Clicked() {
					a.openBookAt(hit.Book.ID, hit.Index())
				}
			})
		}
		if len(a.books) == 0 {
			ui.Column(c).Gap(8).Padding(28).AlignItems(ui.Center).Background(t.Surface).Border(1, t.Border).Radius(16).Children(func() {
				ui.Text(c, "书架还是空的，导入第一本书开始。 ").FontSize(20).Bold()
				ui.Text(c, "支持 EPUB / PDF / TXT / MD / HTML / MOBI / CBZ / CBR / FB2，阅读进度与笔记保存在本机。").TextColor(t.TextMuted)
			})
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
		ui.GridView(c, &a.grid, len(filtered), 224, 360, func(i int) {
			book := filtered[i]
			ui.Column(c).Gap(6).Padding(12).Background(t.Surface).Border(1, t.Border).Radius(14).Children(func() {
				ui.Column(c).AlignItems(ui.Center).Justify(ui.Center).Height(92).Background(t.SurfaceHover).Radius(8).Children(func() {
					if cover := a.coverFor(book); cover != nil {
						ui.Image(c, cover).Fit(ui.Contain).Height(88)
					} else {
						ui.Text(c, strings.ToUpper(book.Format)).FontSize(15).Bold().TextColor(t.Accent).LetterSpacing(1.2)
					}
				})
				ui.Text(c, book.Title).FontSize(17).Bold().MaxLines(2)
				if book.Author != "" {
					ui.Text(c, book.Author).FontSize(13).TextColor(t.TextMuted).SingleLine()
				}
				if len(a.tagsBy[book.ID]) > 0 {
					ui.Text(c, "#"+strings.Join(a.tagsBy[book.ID], " #")).FontSize(13).TextColor(t.Accent).SingleLine()
				}
				if shelfID := a.shelfByBook[book.ID]; shelfID != "" {
					ui.Text(c, "分组："+a.shelfName(shelfID)).FontSize(13).TextColor(t.TextMuted).SingleLine()
				}
				if book.Path == "" {
					ui.Text(c, "云端 · 首次打开时下载").FontSize(13).TextColor(t.Accent)
				}
				counts := a.markCounts[book.ID]
				percent := a.progressBy[book.ID]
				hasProgress := percent > 0
				hasMarks := counts[0]+counts[1] > 0
				if hasProgress && hasMarks {
					ui.Row(c).Gap(8).Children(func() {
						ui.Text(c, fmt.Sprintf("读到 %.0f%%", percent*100)).FontSize(13).TextColor(t.Accent)
						ui.Text(c, fmt.Sprintf("书签 %d · 笔记 %d", counts[0], counts[1])).FontSize(13).TextColor(t.TextMuted)
					})
				} else if hasProgress {
					ui.Text(c, fmt.Sprintf("读到 %.0f%%", percent*100)).FontSize(13).TextColor(t.Accent)
				} else if hasMarks {
					ui.Text(c, fmt.Sprintf("书签 %d · 笔记 %d", counts[0], counts[1])).FontSize(13).TextColor(t.TextMuted)
				}
				if hasProgress {
					ui.Progress(c, percent).Height(4)
				}
				ui.Row(c).Gap(4).Children(func() {
					if ui.PrimaryButton(c, "阅读").Key(book.ID).Disabled(a.busy).FontSize(13).Padding(4, 12).Clicked() {
						a.openBook(book.ID)
					}
					if ui.Button(c, "标签").Key("tagbtn-"+book.ID).Disabled(a.busy).FontSize(13).Padding(4, 10).Clicked() {
						a.tagBook = book.ID
						a.tagDraft = ""
					}
					if ui.Button(c, "信息").Key("meta-"+book.ID).Disabled(a.busy).FontSize(13).Padding(4, 10).Clicked() {
						a.editBook, a.editTitle, a.editAuthor = book.ID, book.Title, book.Author
					}
				})
				ui.Row(c).Gap(4).Children(func() {
					_, nextName := a.nextShelfID(book.ID)
					if ui.Button(c, "移到 "+truncateLabel(nextName, 5)).Key("move-"+book.ID).Disabled(a.busy).FontSize(13).Padding(4, 10).Clicked() {
						a.moveBookShelf(book.ID)
					}
					if ui.Button(c, "删除").Key("delete-"+book.ID).Disabled(a.busy).FontSize(13).Padding(4, 10).Clicked() {
						a.deleteBook(book)
					}
				})
				if percent > 0 && percent < 1 {
					ui.Row(c).Children(func() {
						if ui.Button(c, "读完").Key("finish-"+book.ID).Disabled(a.busy).FontSize(13).Padding(4, 10).Clicked() {
							a.markFinished(book.ID)
						}
					})
				}
			})
		}).Grow(1).Gap(16)
		if a.lastSync != "" {
			ui.Text(c, "上次同步 "+a.lastSync).FontSize(12).TextColor(t.TextMuted)
		}
		if a.status != "" {
			ui.Text(c, a.status).FontSize(13).TextColor(t.Accent)
		}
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
				a.status = "创建分组失败：" + err.Error()
				return
			}
			a.newShelf = ""
			a.shelves = append(a.shelves, shelf)
			a.status = "已创建分组 " + shelf.Name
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
				a.status = "加标签失败：" + err.Error()
				return
			}
			a.tagsBy[bookID] = append(a.tagsBy[bookID], name)
			a.tagNames, _ = a.storage.TagNames(a.ctx)
			a.tagDraft = ""
			a.status = "已加标签 #" + name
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
				a.status = "移动失败：" + err.Error()
				return
			}
			a.shelfByBook[bookID] = next
			a.status = "已移到 " + nextName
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
				a.status = "搜索失败：" + err.Error()
				return
			}
			a.hits = hits
			if len(hits) == 0 {
				a.status = "全文没有找到「" + query + "」"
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
	a.busy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		confirmed := false
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: a.window, Type: mygo.MessageWarning,
			Title:   "删除书籍",
			Message: "删除《" + book.Title + "》？",
			Detail:  "书籍会从书架移除，导入的本机文件保留。",
			Buttons: []string{"删除", "取消"}, DefaultButton: 1, CancelButton: 1, DestructiveButtons: []int{0},
		})
		if err == nil {
			confirmed = res.Button == 0
		}
		var delErr error
		var books []core.Book
		var loadErr error
		if confirmed {
			delErr = a.storage.DeleteBook(a.ctx, book.ID)
			if delErr == nil {
				a.kickSync()
			}
		}
		books, loadErr = a.storage.Books(a.ctx)
		a.window.Update(func() {
			a.busy = false
			if loadErr == nil {
				a.books = books
			}
			switch {
			case delErr != nil:
				a.status = "删除失败：" + delErr.Error()
			case confirmed:
				delete(a.covers, book.ID)
				a.status = "已删除《" + book.Title + "》。"
			default:
				a.status = ""
			}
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
	a.busy, a.status = true, "正在导入…"
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: a.window, Title: "导入电子书", Multiple: true,
			Filters: []mygo.FileFilter{{Name: "电子书", Extensions: []string{"epub", "pdf", "txt", "md", "markdown", "html", "htm", "mobi", "azw3", "cbz", "cbr", "fb2"}}},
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
	a.busy, a.status = true, "正在导入…"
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
		a.status = fmt.Sprintf("已导入 %d 本书，相同内容自动去重。", added)
		if len(fails) > 0 {
			a.status = fmt.Sprintf("已导入 %d 本，%d 个失败：%s", added, len(fails), fails[0])
		}
		if err != nil {
			a.status = "导入失败：" + err.Error()
		}
	})
}

func formatDuration(seconds int64) string {
	if seconds < 60 {
		return fmt.Sprintf("%d 秒", seconds)
	}
	if seconds < 3600 {
		return fmt.Sprintf("%d 分钟", seconds/60)
	}
	return fmt.Sprintf("%d 小时 %d 分钟", seconds/3600, seconds%3600/60)
}

// statsView renders the local reading-time panel.
func (a *App) statsView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(10).Padding(16).Background(t.Surface).Border(1, t.Border).Radius(14).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "阅读统计").FontSize(17).Bold()
			ui.Spacer(c)
			if !a.statsLoading {
				ui.Text(c, "累计 "+formatDuration(a.statsTotal)).FontSize(13).TextColor(t.Accent)
				ui.Text(c, "近 7 天 "+formatDuration(a.statsWeek)).FontSize(13).TextColor(t.TextMuted)
			}
		})
		if a.statsLoading {
			ui.Text(c, "正在统计…").TextColor(t.TextMuted)
			return
		}
		if len(a.stats) == 0 {
			ui.Text(c, "还没有阅读记录，翻开一本书开始计时。").FontSize(13).TextColor(t.TextMuted)
			return
		}
		for i, stat := range a.stats {
			title := a.bookTitle(stat.BookID)
			if title == "" {
				title = "已删除的书"
			}
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).Grow(1).SingleLine().Key(fmt.Sprintf("stat-%d", i))
				ui.Text(c, formatDuration(stat.Seconds)).FontSize(13).TextColor(t.Accent)
				ui.Textf(c, "%d 天", stat.Days).FontSize(13).TextColor(t.TextMuted)
			})
		}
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
				a.status = "统计读取失败"
				return
			}
			a.stats, a.statsTotal, a.statsWeek = stats, total, week
		})
	}()
}

func (a *App) sortLabel() string {
	switch a.sortBy {
	case "recent":
		return "最近阅读"
	case "title":
		return "标题"
	case "author":
		return "作者"
	case "progress":
		return "进度"
	}
	return "导入时间"
}

// cycleSort rotates shelf ordering and persists it as a synced setting.
func (a *App) cycleSort() {
	switch a.sortBy {
	case "":
		a.sortBy = "recent"
	case "recent":
		a.sortBy = "title"
	case "title":
		a.sortBy = "author"
	case "author":
		a.sortBy = "progress"
	default:
		a.sortBy = ""
	}
	if a.storage == nil {
		return
	}
	if err := a.storage.SetSyncedSetting(a.ctx, "shelf.sort", a.sortBy); err == nil {
		a.kickSync()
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
				a.status = "标记失败：" + err.Error()
				return
			}
			a.progressBy[bookID] = 1
			a.status = "已标记读完。"
		})
	}()
}

// deleteShelf removes the active shelf; its member rows stay untouched
// and re-resolve to unshelved.
func (a *App) deleteShelf(id string) {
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
				a.status = "删除分组失败：" + err.Error()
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
			a.status = "已删除分组。"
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
				a.status = "删标签失败：" + err.Error()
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
	a.busy, a.status = true, "正在下载…"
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
				a.status = "保存信息失败：" + err.Error()
				return
			}
			for i := range a.books {
				if a.books[i].ID == id {
					a.books[i].Title, a.books[i].Author = title, author
				}
			}
			a.editBook = ""
			a.status = "已保存《" + title + "》。"
		})
	}()
}

var formatOrder = []string{"epub", "pdf", "txt", "md", "html", "mobi", "cbz", "cbr", "fb2"}

func (a *App) formatLabel() string {
	if a.formatFilter == "" {
		return "全部"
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
			err = errors.New("还没有任何书签或笔记")
		}
		if err == nil {
			err = os.WriteFile(path, []byte(data), 0o600)
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = "导出失败：" + err.Error()
				return
			}
			a.status = "已导出到 " + path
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
			err = errors.New("还没有任何书签或笔记")
		}
		if err == nil {
			err = os.WriteFile(path, append(data, '\n'), 0o600)
		}
		a.window.Update(func() {
			a.busy = false
			if err != nil {
				a.status = "导出失败：" + err.Error()
				return
			}
			a.status = "已导出到 " + path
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
				a.status = "重命名失败：" + err.Error()
				return
			}
			for i := range a.shelves {
				if a.shelves[i].ID == id {
					a.shelves[i].Name = name
				}
			}
			a.renameShelf = ""
			a.status = "已重命名为 " + name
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
				a.status = "排序失败：" + err.Error()
				return
			}
			a.shelves = shelves
		})
	}()
}
