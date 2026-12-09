package navigation

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestNormalize(t *testing.T) {
	valid := func() Data {
		return Data{
			Groups: []Group{{ID: "g1", Name: " Home "}},
			Links:  []Link{{ID: "l1", GroupID: "g1", Name: "pve", URL: "https://pve.example.com"}},
		}
	}
	d := valid()
	if err := d.normalize(); err != nil {
		t.Fatalf("合法数据校验失败：%v", err)
	}
	if d.Groups[0].Name != "Home" {
		t.Fatal("名称应去掉首尾空格")
	}

	bad := map[string]func(*Data){
		"javascript 地址": func(d *Data) { d.Links[0].URL = "javascript:alert(1)" },
		"分组不存在":         func(d *Data) { d.Links[0].GroupID = "nope" },
		"分组 ID 重复":      func(d *Data) { d.Groups = append(d.Groups, Group{ID: "g1", Name: "x"}) },
		"空名称":           func(d *Data) { d.Links[0].Name = "  " },
		"非法图标名":         func(d *Data) { d.Links[0].Icon = "../../etc/passwd" },
		"非法 ID":         func(d *Data) { d.Links[0].ID = "a b" },
	}
	for name, mutate := range bad {
		d := valid()
		mutate(&d)
		var inv *ValidationError
		if err := d.normalize(); !errors.As(err, &inv) {
			t.Errorf("%s：应返回校验错误，实际 %v", name, err)
		}
	}
}

func TestStoreConflict(t *testing.T) {
	s, err := OpenStore(filepath.Join(t.TempDir(), "navs.json"))
	if err != nil {
		t.Fatal(err)
	}
	d := s.Snapshot()
	d.Groups = append(d.Groups, Group{ID: "g2", Name: "Cloud"})
	nd, err := s.Replace(d, d.Version)
	if err != nil {
		t.Fatal(err)
	}
	if nd.Version != d.Version+1 {
		t.Fatalf("版本号应递增，实际 %d", nd.Version)
	}
	if _, err := s.Replace(d, d.Version); !errors.Is(err, ErrConflict) {
		t.Fatalf("用旧版本号提交应冲突，实际 %v", err)
	}
	// 重新打开能读到刚才写入的数据
	s2, err := OpenStore(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(s2.Snapshot().Groups); got != 2 {
		t.Fatalf("重新打开后应有 2 个分组，实际 %d", got)
	}
}
