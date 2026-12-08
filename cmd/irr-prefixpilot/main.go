// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"irr-prefixpilot/internal/api"
	"irr-prefixpilot/internal/config"
	"irr-prefixpilot/internal/irr"
	"irr-prefixpilot/internal/repository"
	"irr-prefixpilot/internal/routerdriver"
	"irr-prefixpilot/internal/routerdriver/junos"
	"irr-prefixpilot/internal/service"
	"irr-prefixpilot/pkg/crypto"
	"irr-prefixpilot/pkg/logger"
	"irr-prefixpilot/web"
)

func main() {
	configPath := flag.String("config", "/etc/irr-prefixpilot/config.yaml", "Path to bootstrap config.yaml")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FATAL: load config failed: %v\n", err)
		os.Exit(1)
	}

	logMgr, err := logger.NewManager(cfg.Runtime.LogDir, 30, true, cfg.Runtime.AlsoStdout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FATAL: initialize logger in %s failed: %v\n", cfg.Runtime.LogDir, err)
		os.Exit(1)
	}
	defer logMgr.Close()

	cipher, err := crypto.NewCipher(cfg.Security.MasterKey)
	if err != nil {
		logMgr.System.Error("initialize AES-256-GCM cipher failed", "error", err.Error())
		os.Exit(1)
	}

	db, err := repository.OpenDatabase(cfg.Database)
	if err != nil {
		logMgr.System.Error("connect and migrate database failed", "driver", cfg.Database.Driver, "error", err.Error())
		os.Exit(1)
	}
	repo := repository.New(db)

	irrEngine := irr.NewEngine(cfg.Runtime.Bgpq4Path, nil)
	drivers := []routerdriver.Driver{
		junos.NewDriver(),
	}

	svc, err := service.New(cfg, repo, cipher, irrEngine, drivers, logMgr)
	if err != nil {
		logMgr.System.Error("initialize orchestration service failed", "error", err.Error())
		os.Exit(1)
	}
	defer svc.Scheduler().Stop()

	distFS, _ := web.DistFS()
	apiServer := api.NewServer(cfg, svc, cipher, distFS)

	httpSrv := &http.Server{
		Addr:              cfg.Server.Listen,
		Handler:           apiServer.Engine(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Duration(cfg.Server.ReadTimeoutSec) * time.Second,
		WriteTimeout:      time.Duration(cfg.Server.WriteTimeoutSec) * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		logMgr.System.Info("IRR PrefixPilot server listening",
			"listen", cfg.Server.Listen,
			"db_driver", cfg.Database.Driver,
			"bgpq4_path", cfg.Runtime.Bgpq4Path,
			"log_dir", cfg.Runtime.LogDir,
		)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logMgr.System.Error("http server terminated unexpectedly", "error", err.Error())
			os.Exit(1)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	logMgr.System.Info("received shutdown signal, draining server...", "signal", sig.String())

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	logMgr.System.Info("IRR PrefixPilot stopped cleanly")
}
