package main

import (
	"context"
	"flag"
	"log"
	"os"
	"path/filepath"

	"emberquire/internal/library"
	"emberquire/internal/store"
	"emberquire/ui"
	_ "github.com/egoist/mygo/plugins/automation"
)

func main() {
	dataDir := flag.String("data-dir", "", "library data directory (defaults to the user config directory)")
	flag.Parse()
	if *dataDir == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			log.Fatal(err)
		}
		*dataDir = filepath.Join(root, "Emberquire")
	}
	if err := run(*dataDir); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(root string) error {
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	storage, err := store.Open(context.Background(), filepath.Join(root, "library.sqlite"))
	if err != nil {
		return err
	}
	defer storage.Close()
	app, err := ui.New(storage, library.New(root, storage))
	if err != nil {
		return err
	}
	return app.Run()
}
