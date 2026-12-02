// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build console

// Command console is a desktop GUI (Wails, React) for trying the Robotelos
// conversation protocol by hand: each tab is one independent client with its
// own connection. It talks to the local stack of `robotelos dev up`; with CONSOLE_EMBEDDED=1
// it starts an embedded server with a mock agent on local ports instead. It is a development tool, not a product UI.
package main

import (
	"context"
	"embed"
	"log"
	"os"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	hub := NewHub(nil)
	control := NewControl()
	err := wails.Run(&options.App{
		Title:  "Robotelos protocol console",
		Width:  1100,
		Height: 800,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 244, G: 245, B: 249, A: 1},
		OnStartup: func(ctx context.Context) {
			hub.ctx = ctx
			hub.emit = func(name string, data any) { runtime.EventsEmit(ctx, name, data) }
			if os.Getenv("CONSOLE_EMBEDDED") != "1" {
				home, _ := os.UserHomeDir()
				hub.live = liveServer(os.Getenv, home)
				if hub.live.Error != "" {
					log.Print(hub.live.Error)
				}
				return
			}
			e, err := startEmbedded(400 * time.Millisecond)
			if err != nil {
				log.Printf("embedded server: %v", err)
				return
			}
			hub.embedded = e
		},
		OnShutdown: func(context.Context) {
			_ = control.ControlDisconnect()
			if hub.embedded != nil {
				hub.embedded.close()
			}
		},
		Bind: []any{hub, control},
	})
	if err != nil {
		log.Fatal(err)
	}
}
