// Pixiv 每日排行榜小挂件。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "time/tzdata" // 内嵌时区数据，使 TZ 在没有时区文件的系统上也能生效

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/config"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/imagehost"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/pixiv"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/refresher"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/store"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/web"
)

// version 在构建时通过 -ldflags 注入。
var version = "dev"

const usage = `Pixiv 每日排行榜小挂件

用法：pixiv-widget [命令]

命令：
  serve        启动服务并自动更新排行榜（默认）
  refresh      立即检查并更新一次排行榜
  healthcheck  检查本机服务是否存活
  version      显示版本号

通过环境变量配置，详见 https://github.com/mokeyjay/Pixiv-daily-ranking-widget/blob/master/doc/config.md
`

func main() {
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch command {
	case "serve":
		err = serve(ctx)
	case "refresh":
		err = refresh(ctx)
	case "healthcheck":
		err = healthcheck(ctx)
	case "version":
		fmt.Println(version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "未知命令 %q\n\n%s", command, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误：%v\n", err)
		os.Exit(1)
	}
}

type app struct {
	cfg       *config.Config
	store     *store.Store
	refresher *refresher.Refresher
}

func setup() (*app, error) {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return nil, err
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel})))

	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	hosts, err := imagehost.New(cfg, st)
	if err != nil {
		return nil, err
	}
	return &app{cfg, st, refresher.New(cfg, st, pixiv.New(cfg.Proxy, cfg.Session), hosts)}, nil
}

func serve(ctx context.Context) error {
	a, err := setup()
	if err != nil {
		return err
	}
	// 先监听端口再开始刷新，端口被占用时可以立即报错退出。
	listener, err := net.Listen("tcp", a.cfg.Listen)
	if err != nil {
		return err
	}
	slog.Info("服务已启动", "version", version, "listen", listener.Addr().String())

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	refreshDone := make(chan struct{})
	go func() {
		defer close(refreshDone)
		a.refresher.Loop(ctx)
	}()

	server := &http.Server{
		Handler:           web.Handler(a.cfg, a.store),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelDebug),
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()

	select {
	case err = <-serveErr:
	case <-ctx.Done():
		slog.Info("正在退出")
		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancelShutdown()
		err = server.Shutdown(shutdownCtx)
	}
	cancel()
	<-refreshDone
	return err
}

func refresh(ctx context.Context) error {
	a, err := setup()
	if err != nil {
		return err
	}
	if err := a.refresher.Run(ctx); err != nil {
		return err
	}
	if state := a.store.State(); state != nil {
		fmt.Printf("当前排行榜：%s，共 %d 个作品\n", state.Date, len(state.Items))
	}
	return nil
}

func healthcheck(ctx context.Context) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	host, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host == "" || ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	fmt.Printf("%s", body)
	return nil
}
