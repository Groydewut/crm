package http

import (
	"log/slog"
	stdhttp "net/http"

	"business-management/internal/catalog"
	"business-management/internal/categories"
	"business-management/internal/config"
	"business-management/internal/costing"
	"business-management/internal/materials"

	"github.com/jackc/pgx/v5/pgxpool"
)

func NewHandler(cfg config.Config, logger *slog.Logger, pool *pgxpool.Pool) stdhttp.Handler {
	mux := stdhttp.NewServeMux()
	mux.HandleFunc("GET /health/live", liveHandler)
	mux.Handle("GET /health/ready", readyHandler(pool))
	categoryRepo := categories.NewRepository(pool)
	categorySvc := categories.NewService(categoryRepo)
	registerCategoryRoutes(mux, categorySvc)
	materialsRepo := materials.NewRepository(pool)
	materialsSvc := materials.NewService(materialsRepo)
	registerMaterialsRoutes(mux, materialsSvc)
	costingRepo := costing.NewRepository(pool)
	costingSvc := costing.NewService(costingRepo)
	registerCostingRoutes(mux, costingSvc)
	productRepo := catalog.NewRepository(pool)
	productSvc := catalog.NewService(productRepo)
	mediaDir := cfg.MediaDir
	if mediaDir == "" {
		mediaDir = "./uploads"
	}
	registerProductRoutes(mux, productSvc, mediaDir)
	mux.Handle("GET /media/", stdhttp.StripPrefix("/media/", stdhttp.FileServer(stdhttp.Dir(mediaDir))))

	var handler stdhttp.Handler = mux
	handler = securityHeaders(handler)
	handler = cors(cfg.CORSAllowedOrigins, handler)
	handler = recoverPanic(logger, handler)
	handler = accessLog(logger, handler)
	handler = requestID(handler)
	return handler
}

func liveHandler(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
	writeJSON(w, stdhttp.StatusOK, map[string]string{"status": "alive"})
}

func readyHandler(pool *pgxpool.Pool) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			writeJSON(w, stdhttp.StatusServiceUnavailable, map[string]string{
				"status": "not_ready",
				"error":  "database_unavailable",
			})
			return
		}
		writeJSON(w, stdhttp.StatusOK, map[string]string{"status": "ready"})
	})
}
