package ui

import (
	"context"
	"fmt"
	"strings"

	"emberquire/internal/core"
	"emberquire/internal/library"
	"emberquire/internal/store"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type App struct {
	storage *store.Store
	library *library.Library
	books   []core.Book
	query   string
	status  string
	busy    bool
	window  *mygo.Window
	grid    ui.GridState
}

func New(storage *store.Store, lib *library.Library) (*App, error) {
	books, err := storage.Books(context.Background())
	return &App{storage: storage, library: lib, books: books}, err
}

func (a *App) Run() error {
	mygo.App.WhenReady(func() {
		a.window = mygo.NewWindow(mygo.WindowOptions{
			Title: "Emberquire", Width: 1080, Height: 720, MinWidth: 640, MinHeight: 480,
			StateKey: "main", Content: ui.View(a.view),
		})
	})
	return mygo.App.Run()
}

func (a *App) view(c *ui.Context) {
	ui.Column(c).Fill().Gap(20).Padding(32).Children(func() {
		ui.Text(c, "Emberquire").FontSize(30).Bold()
		ui.Text(c, "本地优先 · 你的阅读书库").TextColor(c.Theme().TextMuted)
		ui.Row(c).Gap(16).Children(func() {
			ui.TextInput(c, &a.query).Placeholder("搜索书名").Label("搜索").Width(360)
			if ui.PrimaryButton(c, "导入书籍").Clicked() && !a.busy {
				a.importBooks()
			}
		})
		ui.Textf(c, "%d 本书 · EPUB / PDF", len(a.books))
		if len(a.books) == 0 {
			ui.Text(c, "书架还是空的，导入第一本书开始。 ").FontSize(20)
			ui.Text(c, "当前为初始化版本：支持导入与本地存储，阅读渲染将在下一步接入。").TextColor(c.Theme().TextMuted)
		}
		filtered := make([]core.Book, 0, len(a.books))
		for _, book := range a.books {
			if strings.Contains(strings.ToLower(book.Title), strings.ToLower(a.query)) {
				filtered = append(filtered, book)
			}
		}
		ui.GridView(c, &a.grid, len(filtered), 220, 160, func(i int) {
			book := filtered[i]
			ui.Column(c).Gap(12).Padding(16).Children(func() {
				ui.Text(c, strings.ToUpper(book.Format)).Bold()
				ui.Text(c, book.Title).FontSize(18)
				ui.Text(c, fmt.Sprintf("%.1f MB", float64(book.Size)/(1024*1024))).TextColor(c.Theme().TextMuted)
			})
		}).Grow(1).Gap(16)
		if a.status != "" {
			ui.Text(c, a.status)
		}
	})
}

func (a *App) importBooks() {
	a.busy, a.status = true, "正在导入…"
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: a.window, Title: "导入电子书", Multiple: true,
			Filters: []mygo.FileFilter{{Name: "电子书", Extensions: []string{"epub", "pdf"}}},
		})
		added := 0
		if err == nil {
			for _, path := range paths {
				var created bool
				created, err = a.library.Import(context.Background(), path)
				if err != nil {
					break
				}
				if created {
					added++
				}
			}
		}
		books, loadErr := a.storage.Books(context.Background())
		if err == nil {
			err = loadErr
		}
		a.window.Update(func() {
			a.busy = false
			if loadErr == nil {
				a.books = books
			}
			a.status = fmt.Sprintf("已导入 %d 本书，相同内容自动去重。", added)
			if err != nil {
				a.status = "导入失败：" + err.Error()
			}
		})
	}()
}
