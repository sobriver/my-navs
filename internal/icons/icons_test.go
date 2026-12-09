package icons

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestSniffIcon(t *testing.T) {
	cases := map[string]string{
		"\x89PNG\r\n\x1a\nxxxx":                       "png",
		"\xef\xbb\xbf  <?xml version=\"1.0\"?><svg/>": "svg",
		"<svg xmlns='http://www.w3.org/2000/svg'/>":   "svg",
		"<!doctype html><html><svg></svg></html>":     "",
		"hello": "",
	}
	for in, want := range cases {
		if got := sniffIcon([]byte(in)); got != want {
			t.Errorf("sniffIcon(%q) = %q，期望 %q", strings.ToValidUTF8(in, "?"), got, want)
		}
	}
}

func TestSiteIcons(t *testing.T) {
	page := `<html><head>
<!-- <link rel="apple-touch-icon" href="/commented.png"> -->
<base href="/app/">
<link rel="mask-icon" href="/mask.svg">
<link rel="stylesheet" href="/style.css">
<link rel="shortcut icon" href="favicon.ico">
<link rel=icon sizes="32x32" href="icon-32.png?v=1&amp;x=2">
<link href='icon-192.png' sizes='192x192' rel='icon'>
<link rel="icon" type="image/svg+xml" href="logo.svg">
<link rel="apple-touch-icon" href="https://cdn.example.com/apple.png">
<link rel="icon" href="javascript:alert(1)">`
	base, _ := url.Parse("https://example.com/index.html")
	got := siteIcons(page, base)
	want := []string{
		"https://cdn.example.com/apple.png",
		"https://example.com/app/logo.svg",
		"https://example.com/app/icon-192.png",
		"https://example.com/app/icon-32.png?v=1&x=2",
		"https://example.com/app/favicon.ico",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("siteIcons 结果不对：\n得到 %q\n期望 %q", got, want)
	}
}

func TestFetchSite(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nfake")
	ico := []byte{0, 0, 1, 0, 1, 2, 3}
	svg := `<svg xmlns="http://www.w3.org/2000/svg"/>`
	mux := http.NewServeMux()
	// 首选的 apple-touch-icon 是 404，应该退到下一个候选
	mux.HandleFunc("/a/", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<head><link rel="apple-touch-icon" href="/missing.png"><link rel="icon" href="/a/icon.png"></head>`)
	})
	mux.HandleFunc("/a/icon.png", func(w http.ResponseWriter, r *http.Request) { w.Write(png) })
	// 页面没声明图标，用 /favicon.ico
	mux.HandleFunc("/b/", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "<html><head><title>b</title></head></html>")
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) { w.Write(ico) })
	// 内联的 SVG 图标
	mux.HandleFunc("/c/", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<link rel="icon" href="data:image/svg+xml,`+url.PathEscape(svg)+`">`)
	})
	// 跳转之后相对地址按最终页面解析
	mux.HandleFunc("/d/", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/a/", http.StatusFound) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ic := NewIcons(t.TempDir())
	want := func(b []byte) string {
		name, err := ic.Save(b)
		if err != nil {
			t.Fatal(err)
		}
		return name
	}
	cases := map[string]string{
		"/a/": want(png),
		"/b/": want(ico),
		"/c/": want([]byte(svg)),
		"/d/": want(png),
	}
	for path, name := range cases {
		got, err := ic.FetchSite(context.Background(), srv.URL+path)
		if err != nil || got != name {
			t.Errorf("FetchSite(%s) = %q, %v，期望 %q", path, got, err, name)
		}
	}

	// 什么都没有
	empty := httptest.NewServer(http.NotFoundHandler())
	defer empty.Close()
	if _, err := ic.FetchSite(context.Background(), empty.URL); !errors.Is(err, ErrNoSiteIcon) {
		t.Errorf("找不到图标时应返回 ErrNoSiteIcon，实际 %v", err)
	}
	if _, err := ic.FetchSite(context.Background(), "ftp://example.com"); !errors.Is(err, ErrBadSiteURL) {
		t.Errorf("非 http 地址应返回 ErrBadSiteURL，实际 %v", err)
	}
}
