package http

import (
	"log/slog"
	stdhttp "net/http"

	"business-management/internal/config"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Server struct {
	*stdhttp.Server
}

func NewServer(cfg config.Config, logger *slog.Logger, pool *pgxpool.Pool) *Server {
	handler := NewHandler(cfg, logger, pool)
	return &Server{Server: &stdhttp.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    1 << 20,
	}}
}
