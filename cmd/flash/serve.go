package main

import (
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/paulchambaz/flash"
	"github.com/paulchambaz/flash/server"
)

// flashServer is `flash serve`: the API, and optionally the browser UI.
type flashServer struct {
	token   string
	dataDir string
	evalCfg flash.EvalConfig
	decks   *flash.Collection
	web     bool // serve the browser UI at /
}

func runServe(cfg appConfig) error {
	if cfg.ServeToken == "" {
		return fmt.Errorf("serve_token must be set in flash.cfg or FLASH_SERVE_TOKEN")
	}
	dataDir := cfg.ServeData
	if dataDir == "" {
		dataDir = "."
	}
	decks, err := flash.OpenCollection(dataDir, cfg.Params)
	if err != nil {
		return err
	}
	s := &flashServer{token: cfg.ServeToken, dataDir: dataDir, evalCfg: evalConfigFrom(cfg), decks: decks, web: cfg.ServeWeb}

	addr := fmt.Sprintf("%s:%d", cfg.ServeHost, cfg.ServePort)
	log.Printf("flash serve on %s  data=%s", addr, dataDir)
	if s.web {
		log.Print("web UI enabled on / without authentication: protect all but /decks and /activity in the reverse proxy")
	}
	return http.ListenAndServe(addr, s.routes())
}

func (s *flashServer) routes() http.Handler {
	mux := http.NewServeMux()
	server.New(s.decks, s.evalCfg, s.token).Register(mux)
	if s.web {
		s.webRoutes(mux)
	}
	return mux
}

// deckNameFromPath strips directory and extension: "path/to/deck.md" → "deck"
func deckNameFromPath(s string) string {
	return strings.TrimSuffix(filepath.Base(s), filepath.Ext(s))
}
