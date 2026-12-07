package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"gindemo/internal/middleware"
	"gindemo/internal/user"
)

// 本地便携版 Postgres 是 trust 认证，所以不用密码
const defaultDSN = "postgres://postgres@127.0.0.1:5432/learn?sslmode=disable"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = defaultDSN
	}

	// 1. 建连接池（用池，不要用单连接）
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		fatal(logger, "创建连接池失败", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		fatal(logger, "连接数据库失败", err)
	}
	logger.Info("数据库已连接", "dsn", dsn)

	// 2. 组装依赖：repo → service → handler。
	// 没有 Spring 那种容器，依赖就是构造函数一行行传进去。
	repo := user.NewRepo(pool)
	if err := repo.EnsureSchema(ctx); err != nil {
		fatal(logger, "初始化表失败", err)
	}
	users := user.NewHandler(user.NewService(repo))

	// 3. 中间件 + 路由
	r := gin.New()
	r.Use(
		gin.Recovery(),
		middleware.RequestID(),
		middleware.AccessLog(logger),
		middleware.Timeout(10*time.Second),
	)

	apiKey := os.Getenv("API_KEY")
	if apiKey == "" {
		logger.Warn("API_KEY 未设置，/api 不启用鉴权（仅适合本地开发）")
	}
	api := r.Group("/api", middleware.APIKey(apiKey))
	users.Register(api)

	r.GET("/health", health(pool)) // 基础设施探针，不属于任何业务域，留在 main

	// 4. 启动 + 优雅关闭
	srv := &http.Server{Addr: ":8080", Handler: r}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal(logger, "服务启动失败", err)
		}
	}()
	logger.Info("服务已启动", "addr", "http://127.0.0.1:8080")

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	logger.Info("收到退出信号，正在关闭...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("关闭超时", "error", err)
	}
	logger.Info("已退出")
}

func fatal(logger *slog.Logger, msg string, err error) {
	logger.Error(msg, "error", err)
	os.Exit(1)
}

func health(pool *pgxpool.Pool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := pool.Ping(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "db down", "error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
}
