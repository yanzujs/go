package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"gindemo/internal/middleware"
	"gindemo/internal/order"
	"gindemo/internal/product"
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

	// 2. 组装依赖：repo → cache → service → handler。
	// 没有 Spring 那种容器，依赖就是构造函数一行行传进去。
	repo := user.NewRepo(pool)
	if err := repo.EnsureSchema(ctx); err != nil {
		fatal(logger, "初始化用户表失败", err)
	}

	productRepo := product.NewRepo(pool)
	if err := productRepo.EnsureSchema(ctx); err != nil {
		fatal(logger, "初始化商品表失败", err)
	}

	orderRepo := order.NewRepo(pool)
	if err := orderRepo.EnsureSchema(ctx); err != nil {
		fatal(logger, "初始化订单表失败", err)
	}

	redisURL := os.Getenv("REDIS_URL")
	cache, err := user.NewCache(ctx, redisURL)
	if err != nil {
		fatal(logger, "初始化缓存失败", err)
	}
	if redisURL == "" {
		logger.Info("缓存使用进程内实现（未配置 REDIS_URL）")
	} else {
		logger.Info("缓存使用 Redis", "url", redisURL)
	}

	svc := user.NewService(repo, cache)
	defer svc.Close()
	users := user.NewHandler(svc)
	products := product.NewHandler(product.NewService(productRepo))
	orders := order.NewHandler(order.NewService(pool))

	// 3. 中间件 + 路由
	r := gin.New()

	// 每 IP 平均 20 req/s，允许瞬时突发 40 个；可用环境变量覆盖，方便演示和压测
	limiter := middleware.NewLimiter(
		envFloat(logger, "RATE_LIMIT_RPS", 20),
		envInt(logger, "RATE_LIMIT_BURST", 40),
	)
	defer limiter.Close()

	r.Use(
		gin.Recovery(),
		middleware.RequestID(),
		middleware.AccessLog(logger), // 放在限流前，429 也会被记日志
		middleware.Timeout(10*time.Second),
		limiter.Middleware(),
	)

	apiKey := os.Getenv("API_KEY")
	if apiKey == "" {
		logger.Warn("API_KEY 未设置，/api 不启用鉴权（仅适合本地开发）")
	}
	api := r.Group("/api", middleware.APIKey(apiKey))
	users.Register(api)
	products.Register(api)
	orders.Register(api)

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

// envFloat / envInt 是"读环境变量，缺失或非法就用默认值"的小工具。
// 配置写错不该让服务起不来，但必须留下一条警告。
func envFloat(logger *slog.Logger, key string, def float64) float64 {
	raw := os.Getenv(key)
	if raw == "" {
		return def
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		logger.Warn("环境变量不合法，使用默认值", "key", key, "value", raw, "default", def)
		return def
	}
	return v
}

func envInt(logger *slog.Logger, key string, def int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		logger.Warn("环境变量不合法，使用默认值", "key", key, "value", raw, "default", def)
		return def
	}
	return v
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
