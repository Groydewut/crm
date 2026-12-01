package http

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

type DBPinger interface {
	Ping(ctx context.Context) error
}

type Server struct {
	server *http.Server
	db     DBPinger
}

func NewServer(port int, db DBPinger) *Server {
	s := &Server{
		db: db,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.healthHandler)

	s.server = &http.Server{
		Addr:    fmt.Sprintf(":%d", port),
		Handler: mux,
	}

	return s
}

func (s *Server) healthHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := s.db.Ping(ctx); err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

func (s *Server) Start() error {
	return s.server.ListenAndServe()
}
