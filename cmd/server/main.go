package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/audit"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/store"
	webui "benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/web"
	"benzhi-project-2d9029d2-87de-4077-a5e7-ac82f554ae93/internal/workflow"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Printf("启动失败: %v", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("server", flag.ContinueOnError)
	flagAddress := flags.String("addr", "", "回环监听地址，例如 127.0.0.1:19081")
	dataDir := flags.String("data", "data", "本地持久化数据目录")
	selfCheck := flags.Bool("selfcheck", false, "运行真实 HTTP 全流程自检后退出")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("无法识别的位置参数: %v", flags.Args())
	}
	address, err := resolveAddress(*flagAddress)
	if err != nil {
		return err
	}
	if *selfCheck {
		return runSelfCheck(address)
	}
	return serve(config{Address: address, DataDir: filepath.Clean(*dataDir)})
}

func serve(cfg config) error {
	repo, err := store.Open(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("打开数据存储: %w", err)
	}
	service := workflow.New(repo)
	projector := audit.New(repo)
	ui := webui.New(service, projector)
	listener, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		return fmt.Errorf("监听 %s: %w", cfg.Address, err)
	}
	server := &http.Server{
		Handler: ui.Handler(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second,
	}
	log.Printf("能力验证偏差闭环工作台已启动: http://%s", listener.Addr().String())
	errChannel := make(chan error, 1)
	go func() { errChannel <- server.Serve(listener) }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-errChannel:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("优雅关闭服务: %w", err)
		}
		err := <-errChannel
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
