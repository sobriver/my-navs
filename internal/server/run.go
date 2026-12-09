package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"my-navs/internal/auth"
	"my-navs/internal/backup"
	"my-navs/internal/icons"
	"my-navs/internal/navigation"
)

func Run() {
	// scratch 镜像里没有 curl，Docker 健康检查直接调用自身
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}

	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}

	iconDir := filepath.Join(cfg.DataDir, "icons")
	if err := os.MkdirAll(iconDir, 0o755); err != nil {
		log.Fatal(dataDirError(cfg.DataDir, err))
	}
	secret, err := auth.LoadSecret(filepath.Join(cfg.DataDir, ".secret"))
	if err != nil {
		log.Fatal(dataDirError(cfg.DataDir, err))
	}
	store, err := navigation.OpenSQLiteStore(filepath.Join(cfg.DataDir, "navs.db"), filepath.Join(cfg.DataDir, "navs.json"))
	if err != nil {
		log.Fatal(dataDirError(cfg.DataDir, err))
	}
	defer store.Database().Close()
	backups, err := backup.New(store.Database(), cfg.DataDir, os.Getenv("BACKUP_ROOTS"), secret)
	if err != nil {
		log.Fatal(err)
	}

	app, err := NewApp(cfg, store, auth.New(cfg.NavPassword, cfg.AdminPassword, cfg.SessionTTL, cfg.TrustProxy, secret), icons.NewIcons(iconDir))
	if err != nil {
		log.Fatal(err)
	}
	app.backup = backups

	srv := &http.Server{
		Addr:              net.JoinHostPort(cfg.ListenHost, cfg.Port),
		Handler:           app.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	backupDone := make(chan struct{})
	go func() { defer close(backupDone); backups.Run(ctx) }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			log.Printf("HTTP 服务关闭失败：%v", err)
		}
	}()

	log.Printf("my-navs 已启动，监听 :%s，数据目录 %s", cfg.Port, cfg.DataDir)
	if cfg.ListenHost == "127.0.0.1" {
		log.Printf("本地首页：http://127.0.0.1:%s/", cfg.Port)
		log.Printf("备份管理：http://127.0.0.1:%s/admin/backups", cfg.Port)
	}
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-done
	select {
	case <-backupDone:
	case <-time.After(17 * time.Second):
		log.Print("备份任务关闭超时")
	}
	log.Print("已退出")
}

func healthcheck() int {
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + envOr("PORT", "8080") + "/healthz")
	if err != nil {
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func dataDirError(dir string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("数据目录 %s 没有写权限：%v\n容器以 UID 65532 运行，请在宿主机执行：sudo chown -R 65532:65532 ./data", dir, err)
	}
	return err
}
