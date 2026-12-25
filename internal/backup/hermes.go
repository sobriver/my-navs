package backup

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

//go:embed hermes_remote.py
var hermesRemote string

type HermesSettings struct {
	Host, User, Auth, Home, Command string
	Port                            int
}

type hermesSource struct {
	HermesSettings
	Fingerprint  string
	SealedSecret []byte
}

type clientHermes struct {
	HermesSettings
	HasSecret bool
}

// Bind encrypted credentials to the verified SSH endpoint, including on edit/copy.
func (h *hermesSource) identity() string {
	return fmt.Sprintf("hermes-ssh/v1|%s|%d|%s|%s|%s", h.Host, h.Port, h.User, h.Auth, h.Fingerprint)
}

func (h *hermesSource) validate() error {
	if h == nil || h.Host == "" || len(h.Host) > 253 || strings.ContainsAny(h.Host, " /\\|\x00\t\r\n[]") ||
		(strings.Contains(h.Host, ":") && net.ParseIP(h.Host) == nil) || h.Port < 1 || h.Port > 65535 {
		return errors.New("请填写有效的 SSH 主机和端口")
	}
	if h.User == "" || len(h.User) > 128 || strings.ContainsAny(h.User, " /\\|\x00\t\r\n") || (h.Auth != "password" && h.Auth != "key") {
		return errors.New("请填写 SSH 用户名并选择密码或私钥")
	}
	for _, p := range []string{h.Home, h.Command} {
		if p != "" && (!path.IsAbs(p) || path.Clean(p) != p || p == "/" || len(p) > 1024 || strings.ContainsAny(p, "|\x00\r\n")) {
			return errors.New("Hermes 路径请留空自动检测，或填写 Linux 绝对路径")
		}
	}
	if h.Command != "" && path.Base(h.Command) != "hermes" {
		return errors.New("请指定名为 hermes 的可执行文件")
	}
	return nil
}

func (b *Service) hermesAuth(h *hermesSource) (ssh.AuthMethod, error) {
	if err := h.validate(); err != nil {
		return nil, err
	}
	if len(h.SealedSecret) == 0 || h.Fingerprint == "" {
		return nil, errors.New("请填写 SSH 登录凭证，连接信息变化后需重新填写")
	}
	secret, err := b.cipher.Open(nil, nil, h.SealedSecret, []byte(h.identity()))
	if err != nil || len(secret) == 0 {
		return nil, errors.New("请填写 SSH 登录凭证，连接信息变化后需重新填写")
	}
	if h.Auth == "password" {
		return ssh.Password(string(secret)), nil
	}
	signer, err := ssh.ParsePrivateKey(secret)
	if err != nil {
		return nil, errors.New("无法解析 SSH 私钥，请使用无需口令的专用私钥")
	}
	return ssh.PublicKeys(signer), nil
}

type hermesReport struct {
	Version, Home, Command           string
	Size                             int64
	SHA256                           string
	Profiles                         int
	ExitCode                         int
	External, Plugins, NoCredentials bool
	Error                            string
}

func (r hermesReport) summary() string {
	s := fmt.Sprintf("Hermes 配置备份，含 %d 个附加 Profile。", r.Profiles)
	if r.NoCredentials {
		s += " 未发现 .env 或 auth.json，请核对外部凭证。"
	}
	if r.External {
		s += " 检测到外部工具或服务，请核对新机的路径、依赖和授权。"
	}
	if r.Plugins {
		s += " 插件运行环境需在新机就绪。"
	}
	return s
}

// Pin the SSH host key when new credentials are supplied. Never send an
// existing encrypted credential to a newly discovered server.
func (b *Service) prepareHermes(ctx context.Context, h *hermesSource, secret string) error {
	if err := h.validate(); err != nil {
		return err
	}
	if secret == "" {
		return nil
	}
	if _, err := h.connect(ctx, nil); err != nil {
		return err
	}
	h.SealedSecret = b.cipher.Seal(nil, nil, []byte(secret), []byte(h.identity()))
	return nil
}

func (b *Service) testHermes(w http.ResponseWriter, r *http.Request, h *hermesSource) {
	var report hermesReport
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	err := b.prepareHermes(ctx, h, r.PostForm.Get("ssh_secret"))
	if err == nil {
		var auth ssh.AuthMethod
		auth, err = b.hermesAuth(h)
		if err == nil {
			report, err = h.run(ctx, auth, nil)
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		report = hermesReport{Error: err.Error()}
		w.WriteHeader(http.StatusBadRequest)
	}
	json.NewEncoder(w).Encode(report)
}

// With no auth, stop at the host key exchange before sending any credentials.
func (h *hermesSource) connect(ctx context.Context, auth ssh.AuthMethod) (*ssh.Client, error) {
	addr := net.JoinHostPort(h.Host, strconv.Itoa(h.Port))
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, errors.New("无法连接 SSH，请检查地址、端口及容器网络")
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	var observed string
	cfg := &ssh.ClientConfig{User: h.User, HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
		observed = ssh.FingerprintSHA256(key)
		if auth == nil || observed != h.Fingerprint {
			return errors.New("停止 SSH 握手")
		}
		return nil
	}}
	if auth != nil {
		cfg.Auth = []ssh.AuthMethod{auth}
	}
	c, channels, requests, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		if observed != "" && auth == nil {
			h.Fingerprint = observed
			return nil, nil
		}
		if observed != "" && observed != h.Fingerprint {
			return nil, errors.New("SSH 服务器身份已变化，连接已中止。请核实服务器，确认无误后重新输入 SSH 凭证并保存")
		}
		return nil, errors.New("SSH 握手或认证失败，请检查用户名、凭证及 SSH 服务")
	}
	conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, channels, requests), nil
}

func (h *hermesSource) run(ctx context.Context, auth ssh.AuthMethod, w io.Writer) (report hermesReport, err error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	client, err := h.connect(ctx, auth)
	if err != nil {
		return report, err
	}
	defer client.Close()
	stop := context.AfterFunc(ctx, func() { client.Close() })
	defer stop()
	session, err := client.NewSession()
	if err != nil {
		return report, errors.New("无法创建 SSH 会话")
	}
	defer session.Close()
	// Only a fixed command goes through the login shell. JSON string arguments
	// travel on stdin and are never interpreted by that shell.
	mode := "backup"
	if w == nil {
		mode = "test"
	}
	args, _ := json.Marshal([]string{h.Home, h.Command, mode})
	session.Stdin = strings.NewReader("source, executable, mode = " + string(args) + "\n" + hermesRemote)
	stdout, err := session.StdoutPipe()
	if err != nil {
		return report, err
	}
	if err = session.Start("python3 -I -"); err != nil {
		return report, errors.New("无法启动远端 Python 3")
	}
	report, err = readHermes(stdout, w)
	if ctx.Err() != nil {
		return report, ctx.Err()
	}
	if err != nil {
		return report, err
	}
	if err = session.Wait(); err != nil {
		return report, errors.New("远端备份未正常结束，请检查 SSH 连接及临时目录权限")
	}
	return report, nil
}

// Read a bounded metadata line followed by exactly the ZIP bytes. Keep stderr
// and CLI output out of both the archive and the persistent execution log.
func readHermes(src io.Reader, w io.Writer) (hermesReport, error) {
	var r hermesReport
	reader := bufio.NewReaderSize(src, 8192)
	header, err := reader.ReadSlice('\n')
	if err != nil || json.Unmarshal(header, &r) != nil {
		return r, errors.New("远端应答无效，请检查 python3、登录脚本及 SSH 连接")
	}
	if r.Error != "" {
		messages := map[string]string{
			"home":        "未找到可读的 Hermes config.yaml，请检查 SSH 用户及数据目录",
			"cli":         "找不到 Hermes 命令，请填写绝对路径",
			"interpreter": "Hermes 启动器或其解释器不存在，请检查命令路径和 Python 环境",
			"permission":  "SSH 用户无权执行 Hermes，请检查启动器和解释器权限",
			"timeout":     "hermes backup 执行超时",
			"stage":       "提取配置失败，请检查文件权限、符号链接及临时磁盘空间",
			"backup":      "hermes backup 执行失败，请用同一 SSH 用户检查命令和运行环境",
			"zip":         "官方 ZIP 缺失配置、内容异常或校验失败，已取消上传",
		}
		if msg := messages[r.Error]; msg != "" {
			if r.ExitCode != 0 {
				msg += fmt.Sprintf("（退出码 %d）", r.ExitCode)
			}
			if path.IsAbs(r.Command) && len(r.Command) <= 1024 && !strings.ContainsAny(r.Command, "\r\n\x00") {
				msg += "，命令路径 " + r.Command
			}
			return hermesReport{}, errors.New(msg)
		}
		return hermesReport{}, errors.New("远端备份失败")
	}
	if r.Size < 4 || !path.IsAbs(r.Home) || !path.IsAbs(r.Command) {
		return r, errors.New("远端备份元数据不完整")
	}
	if signature, err := reader.Peek(4); err != nil || string(signature) != "PK\x03\x04" {
		return r, errors.New("远端返回的文件不是有效的 ZIP 备份")
	}
	hash := sha256.New()
	if w == nil {
		w = io.Discard
	}
	if _, err := io.CopyN(io.MultiWriter(w, hash), reader, r.Size); err != nil {
		return r, fmt.Errorf("传输 Hermes ZIP 失败：%w", err)
	}
	if _, err := reader.ReadByte(); err != io.EOF || fmt.Sprintf("%x", hash.Sum(nil)) != r.SHA256 {
		return r, errors.New("Hermes ZIP 长度或 SHA256 校验失败")
	}
	return r, nil
}
