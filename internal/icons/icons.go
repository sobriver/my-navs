package icons

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"my-navs/internal/fileutil"
)

const MaxSize = 512 << 10

// 图标文件按内容哈希命名，同一张图只存一份，也可以放心地长期缓存。
var iconPattern = regexp.MustCompile(`^[0-9a-f]{32}\.(png|jpg|gif|webp|ico|svg)$`)

var iconTypes = map[string]string{
	"png":  "image/png",
	"jpg":  "image/jpeg",
	"gif":  "image/gif",
	"webp": "image/webp",
	"ico":  "image/x-icon",
	"svg":  "image/svg+xml",
}

var ErrBadImage = errors.New("不是支持的图片格式（png / jpg / gif / webp / ico / svg）")

// RemoteStatusError 表示连上了远程服务器但它返回了非 200，和网络不通区分开。
type RemoteStatusError int

func (e RemoteStatusError) Error() string {
	return fmt.Sprintf("下载失败：远程返回 %d", int(e))
}

type Icons struct {
	dir    string
	client *http.Client
}

func NewIcons(dir string) *Icons {
	// 默认 Transport 会读取 HTTPS_PROXY 等环境变量，服务器访问不了外网时可以走代理
	return &Icons{dir: dir, client: &http.Client{Timeout: 15 * time.Second}}
}

// sniffIcon 根据文件内容判断图片类型，不信任扩展名和 Content-Type。
func sniffIcon(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return "jpg"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "webp"
	case bytes.HasPrefix(b, []byte{0, 0, 1, 0}):
		return "ico"
	}
	head := b
	if len(head) > 4096 {
		head = head[:4096]
	}
	head = bytes.ToLower(bytes.TrimSpace(bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))))
	if bytes.HasPrefix(head, []byte("<")) && bytes.Contains(head, []byte("<svg")) && !bytes.Contains(head, []byte("<html")) {
		return "svg"
	}
	return ""
}

func (ic *Icons) Save(b []byte) (string, error) {
	if len(b) == 0 {
		return "", errors.New("图片是空的")
	}
	if len(b) > MaxSize {
		return "", errors.New("图片不能超过 512KB")
	}
	ext := sniffIcon(b)
	if ext == "" {
		return "", ErrBadImage
	}
	sum := sha256.Sum256(b)
	name := hex.EncodeToString(sum[:16]) + "." + ext
	path := filepath.Join(ic.dir, name)
	if _, err := os.Stat(path); err == nil {
		// 刷新修改时间，避免还没保存到链接上就被 GC 清掉
		now := time.Now()
		os.Chtimes(path, now, now)
		return name, nil
	}
	if err := fileutil.WriteAtomic(path, b); err != nil {
		return "", err
	}
	return name, nil
}

func (ic *Icons) Fetch(ctx context.Context, raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("图片地址无效")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; my-navs)")
	req.Header.Set("Accept", "image/*,*/*;q=0.8")
	resp, err := ic.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载失败：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", RemoteStatusError(resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxSize+1))
	if err != nil {
		return "", fmt.Errorf("下载失败：%v", err)
	}
	return ic.Save(b)
}

// ---------- 从网站获取图标 ----------

const (
	maxPageSize  = 1 << 20
	maxSiteTries = 6
)

var (
	ErrBadSiteURL = errors.New("链接地址无效，需要以 http:// 或 https:// 开头")
	ErrNoSiteIcon = errors.New("没在该网站找到可用的图标")

	commentPattern = regexp.MustCompile(`(?s)<!--.*?-->`)
	tagPattern     = regexp.MustCompile(`(?is)<(link|base)\b[^>]*>`)
	attrPattern    = regexp.MustCompile(`(?s)([a-zA-Z-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	sizePattern    = regexp.MustCompile(`(\d+)[xX](\d+)`)
)

// FetchSite 找出网页声明的图标并保存。按清晰度依次尝试，最后退回到站点根目录的 /favicon.ico。
func (ic *Icons) FetchSite(ctx context.Context, raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", ErrBadSiteURL
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// 网页打不开也不直接放弃，有些站点首页需要登录，但 favicon.ico 还能拿到
	page, base, pageErr := ic.fetchPage(ctx, u)
	cands := siteIcons(page, base)
	cands = append(cands,
		(&url.URL{Scheme: base.Scheme, Host: base.Host, Path: "/favicon.ico"}).String(),
		(&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/favicon.ico"}).String())

	seen := map[string]bool{}
	tries := 0
	for _, c := range cands {
		if seen[c] || tries >= maxSiteTries {
			continue
		}
		seen[c] = true
		tries++
		var name string
		if strings.HasPrefix(c, "data:") {
			name, err = ic.saveDataURL(c)
		} else {
			name, err = ic.Fetch(ctx, c)
		}
		if err == nil {
			return name, nil
		}
	}
	if pageErr != nil {
		return "", pageErr
	}
	return "", ErrNoSiteIcon
}

// fetchPage 下载网页，返回 <head> 部分和跳转之后的最终地址。
func (ic *Icons) fetchPage(ctx context.Context, u *url.URL) (string, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", u, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; my-navs)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8")
	resp, err := ic.client.Do(req)
	if err != nil {
		return "", u, fmt.Errorf("访问网站失败：%v", err)
	}
	defer resp.Body.Close()
	// 非 200 的页面（比如登录页、404）里也可能有图标声明，照样解析
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxPageSize))
	page := string(b)
	if i := strings.Index(strings.ToLower(page), "</head>"); i >= 0 {
		page = page[:i]
	}
	return page, resp.Request.URL, nil
}

// siteIcons 从网页的 <link> 标签里提取图标地址，按清晰度从高到低排列。
func siteIcons(page string, base *url.URL) []string {
	type cand struct {
		url   string
		score int
	}
	var cands []cand
	page = commentPattern.ReplaceAllString(page, "")
	for _, m := range tagPattern.FindAllStringSubmatch(page, -1) {
		attrs := map[string]string{}
		for _, a := range attrPattern.FindAllStringSubmatch(m[0], -1) {
			attrs[strings.ToLower(a[1])] = html.UnescapeString(a[2] + a[3] + a[4])
		}
		href := strings.TrimSpace(attrs["href"])
		if href == "" {
			continue
		}
		if strings.EqualFold(m[1], "base") {
			if b, err := base.Parse(href); err == nil {
				base = b
			}
			continue
		}
		score := iconScore(strings.Fields(strings.ToLower(attrs["rel"])), attrs["sizes"], attrs["type"], href)
		if score == 0 {
			continue
		}
		if strings.HasPrefix(href, "data:") {
			cands = append(cands, cand{href, score})
			continue
		}
		ref, err := base.Parse(href)
		if err != nil || (ref.Scheme != "http" && ref.Scheme != "https") {
			continue
		}
		cands = append(cands, cand{ref.String(), score})
	}
	slices.SortStableFunc(cands, func(a, b cand) int { return b.score - a.score })
	urls := make([]string, len(cands))
	for i, c := range cands {
		urls[i] = c.url
	}
	return urls
}

// iconScore 估计图标的清晰度，0 表示不是图标。
// apple-touch-icon 通常 180px，排在最前；其次是 SVG；普通图标按声明的尺寸排，没写尺寸的当作 16px。
func iconScore(rel []string, sizes, typ, href string) int {
	var apple, plain bool
	for _, r := range rel {
		switch r {
		case "apple-touch-icon", "apple-touch-icon-precomposed":
			apple = true
		case "icon":
			plain = true
		}
	}
	size := 0
	for _, m := range sizePattern.FindAllStringSubmatch(sizes, -1) {
		if n, _ := strconv.Atoi(m[1]); n > size {
			size = n
		}
	}
	svg := strings.Contains(typ, "svg") || strings.HasSuffix(strings.ToLower(strings.SplitN(href, "?", 2)[0]), ".svg")
	switch {
	case apple:
		return 3000 + size
	case plain && svg:
		return 2000
	case plain:
		return 1000 + max(size, 16)
	}
	return 0
}

// saveDataURL 保存网页里以 data: 内联的图标。
func (ic *Icons) saveDataURL(s string) (string, error) {
	meta, payload, ok := strings.Cut(strings.TrimPrefix(s, "data:"), ",")
	if !ok {
		return "", ErrBadImage
	}
	var b []byte
	var err error
	if strings.HasSuffix(strings.ToLower(meta), ";base64") {
		b, err = base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
	} else {
		var p string
		p, err = url.PathUnescape(payload)
		b = []byte(p)
	}
	if err != nil {
		return "", ErrBadImage
	}
	return ic.Save(b)
}

func (ic *Icons) Read(name string) ([]byte, error) {
	if !iconPattern.MatchString(name) {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(filepath.Join(ic.dir, name))
}

func (ic *Icons) Serve(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !iconPattern.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(ic.dir, name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", iconTypes[name[strings.LastIndexByte(name, '.')+1:]])
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	// 直接打开 SVG 时禁止其中的脚本执行
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	http.ServeContent(w, r, name, st.ModTime(), f)
}

// GC 删除没有被任何链接引用、且超过一小时没动过的图标文件。
func (ic *Icons) GC(keep map[string]bool) {
	entries, err := os.ReadDir(ic.dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-time.Hour)
	for _, e := range entries {
		name := e.Name()
		if keep[name] || !iconPattern.MatchString(name) {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		os.Remove(filepath.Join(ic.dir, name))
	}
}

// ValidName reports whether name is a stored icon filename.
func ValidName(name string) bool { return iconPattern.MatchString(name) }
