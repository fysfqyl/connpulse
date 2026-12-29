package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"connpulse/internal/auth"
	"connpulse/internal/collector"
	"connpulse/internal/config"
	"connpulse/internal/server"
)

//go:embed web/*
var embeddedWeb embed.FS

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("配置错误: %v", err)
	}

	webFS, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		log.Fatalf("加载内嵌前端失败: %v", err)
	}

	authMgr := auth.New(cfg.AdminUser, cfg.AdminPass, cfg.SessionTTL, cfg.CookieSecure)
	col := collector.New(collector.Options{
		IncludeLoopback:  cfg.IncludeLoopback,
		IncludePrivate:   cfg.IncludePrivate,
		ExcludePorts:     cfg.ExcludePorts,
		IncludeProtocols: cfg.IncludeProtocols,
		Demo:             cfg.Demo,
	})

	srv, geoStatus := server.New(cfg, authMgr, col, webFS)
	srv.StartLoops()
	defer srv.Close()

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("ConnPulse 启动成功，监听地址: %s", cfg.ListenAddr)
	log.Printf("采样间隔: %s | 脱敏保留: IPv4=%d段 IPv6=%d组 | 演示模式: %v", cfg.RefreshInterval, cfg.MaskIPv4Keep, cfg.MaskIPv6Keep, cfg.Demo)
	log.Printf("归属地引擎: %s | 在线高精度补全: %v (%s)", geoStatus, cfg.GeoOnline, cfg.GeoOnlineSource)
	if cfg.GeneratedPass {
		log.Printf("未设置管理员密码，已随机生成 -> 用户名: %s  密码: %s", cfg.AdminUser, cfg.AdminPass)
	} else {
		log.Printf("管理员账号: %s（密码已由配置指定）", cfg.AdminUser)
	}

	// 优雅退出
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Println("正在停止服务...")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(ctx)
	}()

	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("HTTP 服务异常退出: %v", err)
	}
}
