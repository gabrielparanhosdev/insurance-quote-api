package config

import (
	"cmp"
	"os"
)

type Config struct {
	Port    string
	DocsDir string
}

func Load() Config {
	return Config{
		Port:    cmp.Or(os.Getenv("PORT"), "8080"),
		DocsDir: cmp.Or(os.Getenv("API_DOCS_DIR"), "api"),
	}
}
