package server

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	SiteTitle     string
	HomePage      string
	NavPassword   string
	AdminPassword string
	SessionTTL    time.Duration
	ListenHost    string
	Port          string
	DataDir       string
	TrustProxy    bool
}

func loadConfig() (*Config, error) {
	c := &Config{
		SiteTitle:     envOr("SITE_TITLE", "我的导航"),
		HomePage:      envOr("HOME_PAGE", "/"),
		NavPassword:   os.Getenv("NAV_PASSWORD"),
		AdminPassword: os.Getenv("ADMIN_PASSWORD"),
		ListenHost:    os.Getenv("LISTEN_HOST"),
		Port:          envOr("PORT", "8080"),
		DataDir:       envOr("DATA_DIR", "./data"),
		TrustProxy:    isTrue(os.Getenv("TRUST_PROXY")),
	}
	if c.NavPassword == "" {
		return nil, errors.New("必须设置环境变量 NAV_PASSWORD")
	}
	if c.HomePage != "/" && c.HomePage != "/admin/backups" {
		return nil, fmt.Errorf("HOME_PAGE 无效：%q，请使用 / 或 /admin/backups", c.HomePage)
	}
	if c.AdminPassword == "" {
		c.AdminPassword = c.NavPassword
	}
	days := 30
	if v := os.Getenv("SESSION_DAYS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 3650 {
			return nil, fmt.Errorf("SESSION_DAYS 无效：%q", v)
		}
		days = n
	}
	c.SessionTTL = time.Duration(days) * 24 * time.Hour
	return c, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func isTrue(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
