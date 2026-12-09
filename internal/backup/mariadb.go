package backup

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

type mariaDBSource struct {
	Host, User, Database string
	Port                 int
	SealedPassword       []byte `json:",omitempty"`
}

const mariaDBPasswordContext = "mariadb-password"

func (b *Service) mariaDBPassword(source *mariaDBSource) (string, error) {
	if source == nil || source.Host == "" || len(source.Host) > 253 || strings.ContainsAny(source.Host, " /\\|\x00\t\r\n") ||
		source.Port < 1 || source.Port > 65535 || source.User == "" || strings.ContainsAny(source.User, "\x00\r\n") {
		return "", errors.New("请填写有效的 MariaDB 主机、端口和备份用户名")
	}
	if strings.HasPrefix(source.Database, "-") || strings.ContainsAny(source.Database, "\x00\r\n") || len([]rune(source.Database)) > 64 {
		return "", errors.New("MariaDB 数据库名称无效")
	}
	if len(source.SealedPassword) == 0 {
		return "", errors.New("请填写 MariaDB 备份密码")
	}
	password, err := b.cipher.Open(nil, nil, source.SealedPassword, []byte(mariaDBPasswordContext))
	if err != nil || len(password) == 0 || strings.ContainsRune(string(password), 0) {
		return "", errors.New("MariaDB 备份密码无效，请重新填写")
	}
	return string(password), nil
}

func (source *mariaDBSource) dump(ctx context.Context, w io.Writer, password string) error {
	args := []string{
		"--no-defaults", "--protocol=tcp",
		"--host=" + source.Host, "--port=" + strconv.Itoa(source.Port), "--user=" + source.User,
		"--single-transaction", "--quick", "--no-tablespaces", "--hex-blob", "--routines", "--events", "--triggers",
	}
	if source.Database == "" {
		args = append(args, "--all-databases")
	} else {
		args = append(args, "--databases", source.Database)
	}
	cmd := exec.CommandContext(ctx, "mariadb-dump", args...)
	cmd.Env = []string{"MYSQL_PWD=" + password}
	gz := gzip.NewWriter(w)
	cmd.Stdout = gz
	var stderr dumpStderr
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("找不到 mariadb-dump，请使用包含 MariaDB 客户端的镜像")
		}
		msg := strings.TrimSpace(strings.ReplaceAll(stderr.String(), password, "[已隐藏]"))
		if msg != "" {
			return fmt.Errorf("MariaDB 导出失败：%w：%s", err, msg)
		}
		return fmt.Errorf("MariaDB 导出失败：%w", err)
	}
	return gz.Close()
}

type dumpStderr struct{ strings.Builder }

func (s *dumpStderr) Write(p []byte) (int, error) {
	const limit = 4096
	_, _ = s.Builder.Write(p[:min(len(p), limit-s.Len())])
	return len(p), nil
}
