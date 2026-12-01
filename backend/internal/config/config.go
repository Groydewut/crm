package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	DBHost     string
	DBPort     int
	DBUser     string
	DBPassword string
	DBName     string
	DBSSLMode  string
}

func Load() (Config, error) {
	var cfg Config

	var err error

	cfg.DBHost, err = requiredEnv("DB_HOST")
	if err != nil {
		return cfg, err
	}

	port, err := requiredEnv("DB_PORT")
	if err != nil {
		return cfg, err
	}

	cfg.DBPort, err = strconv.Atoi(port)
	if err != nil || cfg.DBPort < 1 || cfg.DBPort > 65535 {
		return cfg, fmt.Errorf("некорректный DB_PORT")
	}

	cfg.DBUser, err = requiredEnv("DB_USER")
	if err != nil {
		return cfg, err
	}

	cfg.DBPassword, err = requiredEnv("DB_PASSWORD")
	if err != nil {
		return cfg, err
	}

	cfg.DBName, err = requiredEnv("DB_NAME")
	if err != nil {
		return cfg, err
	}

	cfg.DBSSLMode, err = requiredEnv("DB_SSLMODE")
	if err != nil {
		return cfg, err
	}

	return cfg, nil
}

func requiredEnv(key string) (string, error) {
	value, exists := os.LookupEnv(key)

	if !exists || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("не задана переменная окружения %s", key)
	}

	return value, nil
}
