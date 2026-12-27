package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"emberquire/internal/library"
	"emberquire/internal/store"
	"emberquire/internal/testutil"
)

func main() {
	root := os.Args[1]
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(root, "library.sqlite"))
	if err != nil { panic(err) }
	lib := library.New(root, st)
	src := filepath.Join(root, "fixture.epub")
	os.WriteFile(src, testutil.EPUB(&testing.T{}), 0600)
	if _, err := lib.Import(ctx, src); err != nil { panic(err) }
	st.SetSetting(ctx, "ui.language", "zh-Hans")
	st.Close()
}
