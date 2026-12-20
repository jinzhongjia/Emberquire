//go:build e2e

package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"emberquire/internal/render"
	"github.com/egoist/mygo"
)

func init() {
	readerProbe = func(ctx context.Context, view *mygo.WebView, session *render.Session) error {
		result, err := view.Page().EvalContext(ctx, `({text: document.body.innerText, scripts: document.scripts.length, frames: document.querySelectorAll('iframe,object,embed').length, injected: window.pwned === true, images: [...document.images].map(image => ({loaded: image.complete && image.naturalWidth > 0})), remote: performance.getEntriesByType('resource').some(entry => /^https?:/.test(entry.name))})`)
		if err != nil {
			return err
		}
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		var state struct {
			Text     string `json:"text"`
			Scripts  int    `json:"scripts"`
			Frames   int    `json:"frames"`
			Injected bool   `json:"injected"`
			Remote   bool   `json:"remote"`
			Images   []struct {
				Loaded bool `json:"loaded"`
			} `json:"images"`
		}
		if err := json.Unmarshal(data, &state); err != nil {
			return err
		}
		if state.Scripts != 0 || state.Frames != 0 || state.Injected || state.Remote {
			return errors.New("unexpected active or remote content in book page")
		}
		if session.Book.Format == "epub" && state.Text == "" {
			return errors.New("EPUB page has no readable text")
		}
		if session.Book.Format == "pdf" && (len(state.Images) != 1 || !state.Images[0].Loaded) {
			return errors.New("PDF page image did not load")
		}
		directory := os.Getenv("EMBERQUIRE_E2E_ARTIFACTS")
		if directory == "" {
			return errors.New("missing E2E artifacts directory")
		}
		name := filepath.Join(directory, fmt.Sprintf("%s-%d-page", session.Book.Format, session.Position()))
		if err := os.WriteFile(name+".json", data, 0600); err != nil {
			return err
		}
		image, err := view.CapturePage()
		if err != nil {
			return err
		}
		return os.WriteFile(name+".png", image, 0600)
	}
}
