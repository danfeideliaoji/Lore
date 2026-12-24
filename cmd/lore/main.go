package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/danfeideliaoji/Lore/internal/studio"
)

// Explicitly empty values also override settings inherited from older versions.
func setting(name string) string {
	if value, ok := os.LookupEnv(name); ok {
		return value
	}
	if suffix, ok := strings.CutPrefix(name, "LORE_"); ok {
		if value, present := os.LookupEnv("STORY_STUDIO_" + suffix); present {
			return value
		}
		return os.Getenv("DEMO_" + suffix)
	}
	return ""
}

func envDefault(name, fallback string) string {
	if value := setting(name); value != "" {
		return value
	}
	return fallback
}

// Packaged binaries own their data independently of the launch directory.
// "go run" places a transient binary in go-build*/bNNN/exe instead.
func applicationRoot(executable string) (string, error) {
	dir := filepath.Dir(executable)
	if filepath.Base(dir) == "exe" && strings.HasPrefix(filepath.Base(filepath.Dir(filepath.Dir(dir))), "go-build") {
		return os.Getwd()
	}
	if strings.EqualFold(filepath.Base(dir), "bin") {
		return filepath.Dir(dir), nil
	}
	return dir, nil
}

func appPath(base, value string) string {
	if value == "" || filepath.IsAbs(value) {
		return value
	}
	return filepath.Join(base, value)
}

func run(ctx context.Context, openBrowser func(string) error) error {
	autoOpen, err := strconv.ParseBool(envDefault("LORE_OPEN_BROWSER", "true"))
	if err != nil {
		return fmt.Errorf("LORE_OPEN_BROWSER must be true or false")
	}
	cfg := studio.LLMConfig{APIBase: envDefault("LLM_API_BASE", "https://api.openai.com/v1"), Model: envDefault("LLM_MODEL", "gpt-4o-mini"), APIKey: setting("LLM_API_KEY"), ThinkingMode: setting("LLM_THINKING_MODE")}
	if err := configureTurnEnvironment(&cfg); err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	base, err := applicationRoot(executable)
	if err != nil {
		return err
	}
	root := appPath(base, envDefault("LORE_STORY_ROOT", "data/stories"))
	projectsRoot := appPath(base, envDefault("LORE_PROJECT_ROOT", filepath.Join(filepath.Dir(root), "projects")))
	cardPath := appPath(base, setting("LORE_CARD_PATH"))
	booksRoot := appPath(base, setting("LORE_WORLD_BOOK_ROOT"))
	svc, recovered, err := openWorkspace(cfg, projectsRoot, root, cardPath, booksRoot, setting("LORE_WORLD_BOOK_ID"))
	if err != nil {
		return err
	}
	defer svc.Close()
	if err := svc.EnableModelConfigPersistence(filepath.Join(projectsRoot, ".model-config.json")); err != nil {
		return err
	}
	addr := "127.0.0.1:" + envDefault("PORT", "8080")
	httpServer := &http.Server{
		Addr: addr, Handler: studio.NewServer(svc).Handler(),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		// One bounded summary plus the Agent tool loop, within the action deadline.
		WriteTimeout: 375 * time.Second, IdleTimeout: 60 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	// Bind before launching the browser. An occupied port may belong to a different app.
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	home := "http://" + listener.Addr().String() + "/"
	fmt.Printf("Lore：%s\n作品目录：%s（已恢复故事=%v）\n模型已配置=%v\n", home, projectsRoot, recovered, svc.GetSession().IsConfigured)
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpServer.Serve(listener) }()
	if autoOpen && ctx.Err() == nil {
		if err := openBrowser(home); err != nil {
			slog.Warn("无法自动打开浏览器，请手动访问 Lore", "url", home, "error", err)
		}
	}
	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	// Invalidates all in-flight generations even if an upstream ignores cancellation.
	closeErr := svc.Close()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = httpServer.Shutdown(shutdownCtx)
	if err != nil {
		err = errors.Join(err, httpServer.Close())
	}
	listenErr := <-serveErr
	if errors.Is(listenErr, http.ErrServerClosed) {
		listenErr = nil
	}
	return errors.Join(closeErr, err, listenErr)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, openDefaultBrowser); err != nil {
		slog.Error("Lore 已停止", "error", err)
		os.Exit(1)
	}
}
