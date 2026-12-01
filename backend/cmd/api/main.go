package main

import (
	"context"
	"log"

	"github.com/joho/godotenv"

	"business-management/internal/config"
	"business-management/internal/database"
	"business-management/internal/transport/http"
)

func main() {
	if err := godotenv.Load("../.env"); err != nil {
		log.Fatal("Ошибка загрузки .env: ", err)
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatal("Ошибка конфигурации: ", err)
	}

	ctx := context.Background()

	pool, err := database.NewPostgres(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	log.Println("Успешное подключение к PostgreSQL")

	server := http.NewServer(8080, pool)

	log.Println("HTTP-сервер запущен на порту 8080")

	if err := server.Start(); err != nil {
		log.Fatal("Ошибка HTTP-сервера: ", err)
	}
}
