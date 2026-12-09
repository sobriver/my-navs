package auth

import (
	"testing"
	"time"
)

func testAuth(nav, admin string) *Auth {
	return New(nav, admin, time.Hour, false, []byte("0123456789abcdef0123456789abcdef"))
}

func TestCheckPassword(t *testing.T) {
	a := testAuth("nav", "admin")
	if r := a.Check("nav"); r != RoleUser {
		t.Fatalf("访问密码应得到 RoleUser，实际 %v", r)
	}
	if r := a.Check("admin"); r != RoleAdmin {
		t.Fatalf("管理密码应得到 RoleAdmin，实际 %v", r)
	}
	if r := a.Check("wrong"); r != RoleNone {
		t.Fatalf("错误密码应得到 RoleNone，实际 %v", r)
	}
	same := testAuth("same", "same")
	if r := same.Check("same"); r != RoleAdmin {
		t.Fatalf("两个密码相同时应视为管理员，实际 %v", r)
	}
}

func TestToken(t *testing.T) {
	a := testAuth("nav", "admin")
	now := time.Now()
	tok := a.Issue(RoleAdmin, now)

	if r, _ := a.Verify(tok, now); r != RoleAdmin {
		t.Fatalf("有效令牌校验失败：%v", r)
	}
	if r, _ := a.Verify(tok, now.Add(2*time.Hour)); r != RoleNone {
		t.Fatal("过期令牌不应通过")
	}
	// 把角色改成 1 冒充普通用户，或者把 1 改成 2 提权，签名都会对不上
	forged := "1" + tok[1:]
	if r, _ := a.Verify(forged, now); r != RoleNone {
		t.Fatal("篡改过的令牌不应通过")
	}
	userTok := a.Issue(RoleUser, now)
	if r, _ := a.Verify("2"+userTok[1:], now); r != RoleNone {
		t.Fatal("提权令牌不应通过")
	}
	// 改了管理密码后旧令牌失效
	changed := testAuth("nav", "admin2")
	if r, _ := changed.Verify(tok, now); r != RoleNone {
		t.Fatal("改密码后旧令牌不应通过")
	}
	if r, _ := changed.Verify(userTok, now); r != RoleUser {
		t.Fatal("只改管理密码时，普通用户令牌应继续有效")
	}
}

func TestLimiter(t *testing.T) {
	l := newLimiter()
	now := time.Now()
	for i := 0; i < maxFails-1; i++ {
		if l.Fail("1.2.3.4", now) > 0 {
			t.Fatalf("第 %d 次失败不应锁定", i+1)
		}
	}
	if l.Fail("1.2.3.4", now) == 0 {
		t.Fatal("达到上限应锁定")
	}
	if l.Blocked("1.2.3.4", now) == 0 {
		t.Fatal("应处于锁定状态")
	}
	if l.Blocked("5.6.7.8", now) != 0 {
		t.Fatal("其他 IP 不应受影响")
	}
	if l.Blocked("1.2.3.4", now.Add(lockDuration+time.Second)) != 0 {
		t.Fatal("锁定时间过后应解锁")
	}
}
