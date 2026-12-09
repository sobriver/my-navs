package server

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"my-navs/internal/auth"
	"my-navs/internal/backup"
	"my-navs/internal/icons"
	"my-navs/internal/navigation"
)

func TestSafeNext(t *testing.T) {
	cases := map[string]string{
		"":                    "/",
		"/admin":              "/admin",
		"/?a=1":               "/?a=1",
		"//evil.com":          "/",
		"/\\evil.com":         "/",
		"https://evil.com":    "/",
		"javascript:alert(1)": "/",
	}
	for in, want := range cases {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q，期望 %q", in, got, want)
		}
	}
}

func TestConfiguredHomePage(t *testing.T) {
	t.Setenv("NAV_PASSWORD", "visitor")
	for _, tc := range []struct {
		home  string
		want  string
		valid bool
	}{{"", "/", true}, {"/admin/backups", "/admin/backups", true}, {"//example.com", "", false}} {
		t.Setenv("HOME_PAGE", tc.home)
		cfg, err := loadConfig()
		if !tc.valid {
			if err == nil {
				t.Fatal("应拒绝无效首页地址")
			}
			continue
		}
		if err != nil || cfg.HomePage != tc.want {
			t.Fatalf("首页配置 %q：%v", tc.home, err)
		}
	}
	dir := t.TempDir()
	store, err := navigation.OpenSQLiteStore(filepath.Join(dir, "navs.db"), filepath.Join(dir, "navs.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Database().Close()
	sessions := auth.New("visitor", "admin", time.Hour, false, []byte("0123456789abcdef0123456789abcdef"))
	app, err := NewApp(&Config{SiteTitle: "Test", HomePage: "/admin/backups"}, store, sessions, icons.NewIcons(dir))
	if err != nil {
		t.Fatal(err)
	}
	b, err := backup.New(store.Database(), dir, dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	app.backup = b
	handler := app.Routes()
	request := httptest.NewRecorder()
	handler.ServeHTTP(request, httptest.NewRequest("GET", "/", nil))
	if request.Code != 303 || request.Header().Get("Location") != "/admin/backups" {
		t.Fatalf("首页跳转失败：%d %s", request.Code, request.Header().Get("Location"))
	}
	request = httptest.NewRecorder()
	handler.ServeHTTP(request, httptest.NewRequest("GET", "/admin/backups", nil))
	if request.Code != 303 || !strings.HasPrefix(request.Header().Get("Location"), "/login?") {
		t.Fatal("备份管理应要求管理员登录")
	}
	r := httptest.NewRequest("GET", "/navigation", nil)
	cookie := httptest.NewRecorder()
	sessions.SetCookie(cookie, r, auth.RoleUser)
	r.AddCookie(cookie.Result().Cookies()[0])
	request = httptest.NewRecorder()
	handler.ServeHTTP(request, r)
	if request.Code != 200 || !strings.Contains(request.Body.String(), `id="navigation-app"`) {
		t.Fatal("导航页应能通过 /navigation 访问")
	}
}

func TestDisplayHelpers(t *testing.T) {
	for in, want := range map[string]string{
		"http://192.168.1.10:8080":   "192.168.1.10:8080",
		"http://192.168.1.1:9090/ui": "192.168.1.1:9090/ui",
		"https://github.com/":        "github.com",
	} {
		if got := displayHost(in); got != want {
			t.Errorf("displayHost(%q) = %q，期望 %q", in, got, want)
		}
	}
	if initial(" pve") != "P" || initial("路由器") != "路" || initial("") != "?" {
		t.Fatal("initial 结果不对")
	}
}

func TestBackupAdminAndHistory(t *testing.T) {
	originalLocal := time.Local
	time.Local = time.FixedZone("CST", 8*60*60)
	t.Cleanup(func() { time.Local = originalLocal })

	dir := t.TempDir()
	s, err := navigation.OpenSQLiteStore(filepath.Join(dir, "navs.db"), filepath.Join(dir, "navs.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Database().Close()
	b, err := backup.New(s.Database(), dir, dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	sessions := auth.New("visitor", "admin", time.Hour, false, []byte("0123456789abcdef0123456789abcdef"))
	a, err := NewApp(&Config{SiteTitle: "Test"}, s, sessions, icons.NewIcons(dir))
	if err != nil {
		t.Fatal(err)
	}
	a.backup = b
	handler := a.Routes()
	form := url.Values{"action": {"save"}, "name": {"照片"}, "source": {dir}, "provider": {"aws"}, "bucket": {"bucket-name"}, "region": {"us-east-1"}, "class": {"archive"},
		"access_key_id": {"test-access-key"}, "secret_access_key": {"test-secret-key"}, "prefix": {"photos"}, "keep": {"1"}, "cron": {"0 3 * * *"}, "storage_dir": {"/backups/photos/"}}
	request := func(method, path, body string, role auth.Role) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		cookie := httptest.NewRecorder()
		sessions.SetCookie(cookie, r, role)
		r.AddCookie(cookie.Result().Cookies()[0])
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/admin/backups", "", auth.RoleUser); w.Code != 303 {
		t.Fatal(w.Code)
	}
	form.Set("storage_dir", "")
	if w := request("POST", "/admin/backups", form.Encode(), auth.RoleAdmin); w.Code != 400 {
		t.Fatal("存储目录留空应被拒绝", w.Code)
	}
	form.Set("storage_dir", "/backups/photos/")
	assets := regexp.MustCompile(`(?:href|src)="(/static/[^"]+)"`)
	for path, entry := range map[string]string{"/": "navigation", "/login": "login", "/admin": "admin", "/admin/backups": "backup"} {
		role := auth.RoleAdmin
		if path == "/login" {
			role = auth.RoleNone
		}
		page := request("GET", path, "", role)
		if !strings.Contains(page.Body.String(), `id="`+entry+`-app"`) ||
			!strings.Contains(page.Body.String(), `type="module" src="/static/react/`+entry+`.js?`) {
			t.Fatalf("%s: 页面没有加载 React 入口 %s", path, entry)
		}
		links := assets.FindAllStringSubmatch(page.Body.String(), -1)
		if page.Code != 200 || len(links) < 2 {
			t.Fatalf("%s: status %d, assets %v", path, page.Code, links)
		}
		for _, link := range links {
			res := request("GET", link[1], "", role)
			if res.Code != 200 || res.Body.Len() == 0 {
				t.Errorf("%s: %d", link[1], res.Code)
			}
		}
	}
	if w := request("POST", "/admin/backups", form.Encode(), auth.RoleAdmin); w.Code != 303 {
		t.Fatal(w.Code, w.Body.String())
	}
	readConfig := func() string {
		t.Helper()
		var config string
		if err := s.Database().QueryRow("SELECT config FROM backup_tasks WHERE id=1").Scan(&config); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(config, "test-access-key") || strings.Contains(config, "test-secret-key") || !strings.Contains(config, "SealedCredentials") {
			t.Fatal("凭据未加密保存")
		}
		var saved struct{ SealedCredentials string }
		if err := json.Unmarshal([]byte(config), &saved); err != nil || saved.SealedCredentials == "" {
			t.Fatal("读取加密凭据失败")
		}
		return saved.SealedCredentials
	}
	initial := readConfig()
	w := request("GET", "/admin/backups?edit=1&format=json", "", auth.RoleAdmin)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"HasCredentials":true`) ||
		strings.Contains(w.Body.String(), "test-access-key") || strings.Contains(w.Body.String(), "test-secret-key") ||
		strings.Contains(w.Body.String(), "SealedCredentials") {
		t.Fatal("编辑页面的凭据状态不正确")
	}
	if strings.Contains(w.Body.String(), "启用定时备份") ||
		!regexp.MustCompile(`"Next":"\d{4}-\d{2}-\d{2} 03:00`).MatchString(w.Body.String()) {
		t.Fatal("已保存任务应直接显示下次执行时间")
	}
	form.Set("id", "1")
	form.Del("access_key_id")
	form.Del("secret_access_key")
	if w := request("POST", "/admin/backups", form.Encode(), auth.RoleAdmin); w.Code != 303 || readConfig() != initial {
		t.Fatal("留空应保留原凭据")
	}
	form.Set("access_key_id", "test-access-key-2")
	if w := request("POST", "/admin/backups", form.Encode(), auth.RoleAdmin); w.Code != 400 || readConfig() != initial {
		t.Fatal("只填写 ID 时应拒绝更改")
	}
	form.Set("secret_access_key", "test-secret-key-2")
	if w := request("POST", "/admin/backups", form.Encode(), auth.RoleAdmin); w.Code != 303 || readConfig() == initial {
		t.Fatal("同时填写 ID 和密钥时应更新凭据")
	}
	copied := request("GET", "/admin/backups?new=1&copy=1&format=json", "", auth.RoleAdmin)
	for _, expected := range []string{`"Edit":{"ID":0`, `"CopyFrom":1`,
		`"Name":"照片"`, `"Bucket":"bucket-name"`, `"Cron":"0 3 * * *"`, `"StorageDir":"backups/photos"`} {
		if copied.Code != 200 || !strings.Contains(copied.Body.String(), expected) {
			t.Fatalf("复制页面缺少 %q", expected)
		}
	}
	if strings.Contains(copied.Body.String(), "test-secret-key") || strings.Contains(copied.Body.String(), "测试归档上传") {
		t.Fatal("复制页面显示了密钥或测试上传入口")
	}
	if w := request("POST", "/admin/backups", "action=test&id=1", auth.RoleAdmin); w.Code != 400 {
		t.Fatal("已移除的测试操作仍可调用")
	}
	form.Set("id", "0")
	form.Set("copy_from", "1")
	form.Set("name", "照片副本")
	form.Del("access_key_id")
	form.Del("secret_access_key")
	if w := request("POST", "/admin/backups", form.Encode(), auth.RoleAdmin); w.Code != 303 {
		t.Fatal(w.Code, w.Body.String())
	}
	var configs, copiedRuns int
	if err := s.Database().QueryRow("SELECT COUNT(*) FROM backup_tasks").Scan(&configs); err != nil || configs != 2 {
		t.Fatalf("复制任务数量 = %d, err = %v", configs, err)
	}
	if err := s.Database().QueryRow("SELECT COUNT(*) FROM backup_runs WHERE task_id=2").Scan(&copiedRuns); err != nil || copiedRuns != 0 {
		t.Fatalf("新任务不应带执行历史，got %d, err = %v", copiedRuns, err)
	}
	form.Set("type", "mariadb")
	form.Set("name", "数据库")
	form.Del("source")
	form.Set("mariadb_host", "mariadb")
	form.Set("mariadb_port", "3306")
	form.Set("mariadb_user", "navs_backup")
	form.Set("mariadb_database", "my_database")
	form.Set("mariadb_password", " db-test-secret ")
	if w := request("POST", "/admin/backups", form.Encode(), auth.RoleAdmin); w.Code != 303 {
		t.Fatal(w.Code, w.Body.String())
	}
	form.Set("id", "3")
	form.Del("copy_from")
	form.Del("mariadb_password")
	if w := request("POST", "/admin/backups", form.Encode(), auth.RoleAdmin); w.Code != 303 {
		t.Fatal("编辑时应保留已保存的 MariaDB 密码", w.Code, w.Body.String())
	}
	var config string
	if err := s.Database().QueryRow("SELECT config FROM backup_tasks WHERE id=3").Scan(&config); err != nil ||
		!strings.Contains(config, "SealedPassword") || strings.Contains(config, "db-test-secret") {
		t.Fatal("MariaDB 密码应加密保存", err)
	}
	w = request("GET", "/admin/backups?edit=3&format=json", "", auth.RoleAdmin)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Type":"mariadb"`) ||
		!strings.Contains(w.Body.String(), `"HasPassword":true`) || strings.Contains(w.Body.String(), "SealedPassword") ||
		strings.Contains(w.Body.String(), "db-test-secret") {
		t.Fatal("MariaDB 编辑页面应显示凭据状态，且不返回凭据", w.Code)
	}
	for i := 0; i < 2; i++ {
		if w := request("POST", "/admin/backups", "action=run&id=1", auth.RoleAdmin); w.Code != 303 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if _, err := s.Database().Exec(`UPDATE backup_runs SET started=?, ended=? WHERE task_id=1 AND id=2`,
		"2026-12-09T18:50:00Z", "2026-12-09T18:50:03Z"); err != nil {
		t.Fatal(err)
	}
	w = request("GET", "/admin/backups?history=1&run=2&format=json", "", auth.RoleAdmin)
	for _, want := range []string{"照片", "排队中", "跳过", "手动", "该任务已在排队或运行",
		`"Started":"2026-12-10 02:50:00"`, `"Ended":"2026-12-10 02:50:03"`, `"Duration":"3s"`, `"Ended":""`} {
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if !regexp.MustCompile(`"Next":"\d{4}-\d{2}-\d{2} 03:00:00"`).MatchString(w.Body.String()) {
		t.Fatal("下次执行应显示本地时间且不带时区标识", w.Body.String())
	}
	if w := request("POST", "/admin/backups", "action=delete&id=1", auth.RoleUser); w.Code != 303 {
		t.Fatal("普通用户不能删除备份任务", w.Code)
	}
	if w := request("POST", "/admin/backups", "action=delete&id=1", auth.RoleAdmin); w.Code != 303 ||
		!strings.Contains(w.Header().Get("Location"), "delete_busy=1") {
		t.Fatal("排队中的任务不能删除", w.Code)
	}
	if _, err := s.Database().Exec("UPDATE backup_runs SET status='成功' WHERE task_id=1"); err != nil {
		t.Fatal(err)
	}
	if w := request("POST", "/admin/backups", "action=delete&id=1", auth.RoleAdmin); w.Code != 303 ||
		!strings.Contains(w.Header().Get("Location"), "deleted=1") {
		t.Fatal("删除任务失败", w.Code)
	}
	var remaining int
	if err := s.Database().QueryRow("SELECT COUNT(*) FROM backup_runs WHERE task_id=1").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("执行记录未删除", err)
	}
	if w := request("POST", "/admin/backups", "action=delete&id=1", auth.RoleAdmin); w.Code != 404 {
		t.Fatal("不存在的任务应返回 404", w.Code)
	}
}
