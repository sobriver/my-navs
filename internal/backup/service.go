package backup

import (
	"context"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/robfig/cron/v3"
)

const (
	backupDirectory = "directory"
	backupMariaDB   = "mariadb"
	backupHermes    = "hermes"
)

type backupTask struct {
	ID                                                                      int64
	Name, Source, Provider, Bucket, Region, Class, Credential, Prefix, Cron string
	Keep                                                                    int
	StorageDir                                                              string
	SealedCredentials                                                       []byte         `json:",omitempty"`
	Type                                                                    string         `json:",omitempty"`
	MariaDB                                                                 *mariaDBSource `json:",omitempty"`
	Hermes                                                                  *hermesSource  `json:",omitempty"`
}

func (t backupTask) kind() string {
	if t.Type == "" {
		return backupDirectory
	}
	return t.Type
}

type backupRun struct {
	ID                                                    int64
	TaskID                                                int64
	Trigger, Started, Ended, Status, Message, Key, Target string
	Bytes                                                 int64
	Deleted                                               bool
}

type Service struct {
	cipher cipher.AEAD
	db     *sql.DB
	roots  []string
	dbPath string
	wake   chan struct{}
}

var backupParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
var credentialName = regexp.MustCompile("^[A-Z][A-Z0-9_]{0,47}$")
var backupPrefix = regexp.MustCompile("^[\\p{L}\\p{N}_.-]{1,80}$")
var errTaskBusy = errors.New("任务正在排队或运行，请结束后再删除")

func (b *Service) validate(t backupTask) error {
	if t.Name == "" || len([]rune(t.Name)) > 100 || t.Keep < 1 || t.Keep > 10000 || !backupPrefix.MatchString(t.Prefix) {
		return fmt.Errorf("请填写任务名、有效的文件名前缀和 1–10000 之间的保留份数")
	}
	if _, err := t.schedule(); err != nil {
		return err
	}
	dir := t.StorageDir
	if dir == "" || len([]byte(dir)) > 800 || strings.ContainsAny(dir, "\\\r\n\t") {
		return fmt.Errorf("请填写有效的存储目录，使用 / 表示根目录")
	}
	if dir != "/" {
		for _, segment := range strings.Split(dir, "/") {
			if segment == "." || segment == ".." || segment == "" {
				return fmt.Errorf("存储目录不能包含空目录、. 或 ..")
			}
		}
	}
	switch t.kind() {
	case backupDirectory:
		if _, err := b.source(t.Source); err != nil {
			return err
		}
	case backupMariaDB:
		if _, err := b.mariaDBPassword(t.MariaDB); err != nil {
			return err
		}
	case backupHermes:
		if _, err := b.hermesAuth(t.Hermes); err != nil {
			return err
		}
	default:
		return fmt.Errorf("请选择有效的任务类型")
	}
	_, _, _, err := b.client(t)
	return err
}

func New(db *sql.DB, dataDir, roots string, secret []byte) (*Service, error) {
	aead, err := credentialCipher(secret)
	if err != nil {
		return nil, err
	}
	b := &Service{db: db, cipher: aead, wake: make(chan struct{}, 1)}
	b.dbPath, _ = filepath.Abs(filepath.Join(dataDir, "navs.db"))
	if resolved, err := filepath.EvalSymlinks(b.dbPath); err == nil {
		b.dbPath = resolved
	}
	for _, root := range filepath.SplitList(roots) {
		if !filepath.IsAbs(root) {
			return nil, fmt.Errorf("BACKUP_ROOTS 必须使用绝对路径")
		}
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			return nil, err
		}
		b.roots = append(b.roots, resolved)
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS backup_tasks (
 id INTEGER PRIMARY KEY AUTOINCREMENT, config BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS backup_runs (
 id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL, trigger TEXT NOT NULL,
 started TEXT NOT NULL DEFAULT '', ended TEXT NOT NULL DEFAULT '', status TEXT NOT NULL,
 message TEXT NOT NULL DEFAULT '', object_key TEXT NOT NULL DEFAULT '', target TEXT NOT NULL DEFAULT '',
 bytes INTEGER NOT NULL DEFAULT 0, deleted INTEGER NOT NULL DEFAULT 0);
 CREATE INDEX IF NOT EXISTS backup_runs_task ON backup_runs(task_id,id DESC);
 UPDATE backup_runs SET status='中断', ended=strftime('%Y-%m-%dT%H:%M:%SZ','now'),
 message='服务重启，请重新执行' WHERE status IN ('运行中','排队中');`)
	return b, err
}

func (t backupTask) schedule() (cron.Schedule, error) {
	if len(strings.Fields(t.Cron)) != 5 {
		return nil, fmt.Errorf("请填写五段 Cron")
	}
	schedule, err := backupParser.Parse(t.Cron)
	if err != nil {
		return nil, fmt.Errorf("Cron 无效：%v", err)
	}
	if schedule.Next(time.Now()).IsZero() {
		return nil, fmt.Errorf("Cron 没有可执行的日期")
	}
	return schedule, nil
}

func withinBackupRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (b *Service) source(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("源目录必须是绝对路径")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("无法访问源目录：%v", err)
	}
	for _, root := range b.roots {
		if withinBackupRoot(root, resolved) {
			info, err := os.Stat(resolved)
			if err == nil && info.IsDir() {
				return resolved, nil
			}
			break
		}
	}
	return "", fmt.Errorf("源目录必须位于 BACKUP_ROOTS 指定的可读目录下")
}

func (t backupTask) target() (endpoint, class string, err error) {
	if (t.Credential != "" && !credentialName.MatchString(t.Credential)) || !regexp.MustCompile("^[a-z0-9][a-z0-9.-]{1,62}$").MatchString(t.Bucket) ||
		!regexp.MustCompile("^[a-z0-9-]{1,40}$").MatchString(t.Region) {
		return "", "", fmt.Errorf("存储桶、区域或凭据名称无效")
	}
	switch t.Provider {
	case "aws", "oss":
		if t.Class == "standard" {
			class = "STANDARD"
		}
		if t.Class == "archive" {
			class = "GLACIER"
		}
		if t.Class == "deep" {
			class = "DEEP_ARCHIVE"
		}
		if t.Provider == "oss" {
			endpoint = "https://oss-" + t.Region + ".aliyuncs.com"
		}
	case "cos":
		if t.Class == "standard" {
			class = "STANDARD"
		}
		if t.Class == "archive" {
			class = "ARCHIVE"
		}
		if t.Class == "deep" {
			class = "DEEP_ARCHIVE"
		}
		endpoint = "https://cos." + t.Region + ".myqcloud.com"
	}
	if class == "" {
		return "", "", fmt.Errorf("请选择有效的存储服务和存储类型")
	}
	if custom := t.legacySetting("_ENDPOINT"); custom != "" {
		u, err := url.Parse(custom)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return "", "", fmt.Errorf("自定义 Endpoint 必须为 HTTPS URL")
		}
		endpoint = strings.TrimSuffix(custom, "/")
	}
	return endpoint, class, nil
}

func (t backupTask) legacySetting(suffix string) string {
	if t.Credential == "" {
		return ""
	}
	return os.Getenv(t.Credential + suffix)
}

func (b *Service) client(t backupTask) (*s3.Client, string, string, error) {
	endpoint, class, err := t.target()
	if err != nil {
		return nil, "", "", err
	}
	creds, err := b.credentials(t)
	if err != nil {
		return nil, "", "", err
	}
	options := s3.Options{
		Region:                     t.Region,
		HTTPClient:                 backupHTTPClient,
		Credentials:                aws.NewCredentialsCache(credentials.NewStaticCredentialsProvider(creds.ID, creds.Secret, creds.Token)),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if endpoint != "" {
		options.BaseEndpoint = aws.String(endpoint)
		options.UsePathStyle = pathStyleEnabled(t.legacySetting("_PATH_STYLE"))
	}
	return s3.New(options), class, t.Provider + "|" + t.Region + "|" + endpoint + "|" + t.Bucket, nil
}

var backupHTTPClient = &http.Client{
	Timeout:       10 * time.Minute,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (b *Service) tasks() ([]backupTask, error) {
	rows, err := b.db.Query("SELECT id,config FROM backup_tasks ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []backupTask
	for rows.Next() {
		var t backupTask
		var id int64
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &t); err != nil {
			return nil, err
		}
		t.ID = id
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

func (b *Service) task(id int64) (backupTask, error) {
	var data []byte
	var t backupTask
	if err := b.db.QueryRow("SELECT config FROM backup_tasks WHERE id=?", id).Scan(&data); err != nil {
		return t, err
	}
	err := json.Unmarshal(data, &t)
	t.ID = id
	return t, err
}

func (b *Service) enqueue(id int64, trigger string) error {
	result, err := b.db.Exec(`INSERT INTO backup_runs(task_id,trigger,status,ended,message)
 SELECT id,?,CASE WHEN busy THEN '跳过' ELSE '排队中' END,
 CASE WHEN busy THEN ? ELSE '' END, CASE WHEN busy THEN '该任务已在排队或运行' ELSE '' END
 FROM (SELECT id, EXISTS(SELECT 1 FROM backup_runs WHERE task_id=? AND status IN ('排队中','运行中')) AS busy
 FROM backup_tasks WHERE id=?)`, trigger, backupTime(), id, id)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	if runID, err := result.LastInsertId(); err == nil {
		log.Printf("备份已触发：任务ID=%d 执行ID=%d 触发=%s", id, runID, trigger)
	}
	select {
	case b.wake <- struct{}{}:
	default:
	}
	return nil
}

func (b *Service) deleteTask(id int64) error {
	tx, err := b.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`DELETE FROM backup_tasks WHERE id=? AND NOT EXISTS
		(SELECT 1 FROM backup_runs WHERE task_id=? AND status IN ('排队中','运行中'))`, id, id)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		var exists bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM backup_tasks WHERE id=?)", id).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return errTaskBusy
		}
		return sql.ErrNoRows
	}
	if _, err := tx.Exec("DELETE FROM backup_runs WHERE task_id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}

func (b *Service) Run(ctx context.Context) {
	workerDone := make(chan struct{})
	go func() { defer close(workerDone); b.worker(ctx) }()
	defer func() { <-workerDone }()
	minute := time.Now().Truncate(time.Minute)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			current := now.Truncate(time.Minute)
			if !current.After(minute) {
				continue
			}
			minute = current
			tasks, err := b.tasks()
			if err != nil {
				log.Printf("备份调度: %v", err)
				continue
			}
			for _, t := range tasks {
				schedule, err := t.schedule()
				if err == nil && schedule.Next(current.Add(-time.Second)).Equal(current) {
					if err := b.enqueue(t.ID, "定时"); err != nil {
						log.Printf("备份调度: %v", err)
					}
				}
			}
		}
	}
}

func backupTime() string { return time.Now().UTC().Format(time.RFC3339) }

func (b *Service) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-b.wake:
			for ctx.Err() == nil {
				var id, taskID int64
				var trigger string
				var data []byte
				err := b.db.QueryRow(`SELECT r.id,r.task_id,r.trigger,t.config FROM backup_runs r JOIN backup_tasks t ON t.id=r.task_id
      WHERE r.status='排队中' ORDER BY r.id LIMIT 1`).Scan(&id, &taskID, &trigger, &data)
				if errors.Is(err, sql.ErrNoRows) {
					break
				}
				if err != nil {
					log.Printf("备份队列: %v", err)
					break
				}
				if _, err = b.db.Exec("UPDATE backup_runs SET started=?,status='运行中' WHERE id=?", backupTime(), id); err != nil {
					log.Printf("备份队列: %v", err)
					break
				}
				var t backupTask
				started := time.Now()
				if err = json.Unmarshal(data, &t); err == nil {
					t.ID = taskID
					log.Printf("备份开始：任务=%q 任务ID=%d 执行ID=%d 触发=%s", t.Name, taskID, id, trigger)
					err = b.execute(ctx, t, id)
				}
				if err != nil {
					err = b.storageError(t, err)
					log.Printf("备份失败：任务=%q 任务ID=%d 执行ID=%d 触发=%s 耗时=%s 原因=%v", t.Name, taskID, id, trigger, time.Since(started).Round(time.Millisecond), err)
					if _, updateErr := b.db.Exec("UPDATE backup_runs SET status='失败', ended=?,message=? WHERE id=?", backupTime(), err.Error(), id); updateErr != nil {
						log.Printf("记录备份失败: %v", updateErr)
					}
				} else {
					log.Printf("备份成功：任务=%q 任务ID=%d 执行ID=%d 触发=%s 耗时=%s", t.Name, taskID, id, trigger, time.Since(started).Round(time.Millisecond))
				}
			}
		}
	}
}

func (b *Service) execute(ctx context.Context, t backupTask, id int64) error {
	client, class, target, err := b.client(t)
	if err != nil {
		return err
	}
	var writeBackup func(context.Context, io.Writer) error
	var extension string
	var message string
	switch t.kind() {
	case backupDirectory:
		source, err := b.source(t.Source)
		if err != nil {
			return err
		}
		extension = ".tar.gz"
		writeBackup = func(ctx context.Context, w io.Writer) error {
			return b.writeDirectoryBackup(ctx, w, source)
		}
	case backupMariaDB:
		password, err := b.mariaDBPassword(t.MariaDB)
		if err != nil {
			return err
		}
		extension = ".sql.gz"
		target += fmt.Sprintf("|mariadb|%s|%d|%s", t.MariaDB.Host, t.MariaDB.Port, t.MariaDB.Database)
		writeBackup = func(ctx context.Context, w io.Writer) error {
			return t.MariaDB.dump(ctx, w, password)
		}
	case backupHermes:
		auth, err := b.hermesAuth(t.Hermes)
		if err != nil {
			return err
		}
		extension = ".zip"
		h := t.Hermes
		target += fmt.Sprintf("|hermes|%s|%d|%s|%s|%s", h.Host, h.Port, h.User, h.Fingerprint, h.Home)
		writeBackup = func(ctx context.Context, w io.Writer) error {
			report, err := h.run(ctx, auth, w)
			if err == nil {
				message = report.summary()
			}
			return err
		}
	default:
		return fmt.Errorf("请选择有效的任务类型")
	}
	if t.StorageDir == "" {
		return fmt.Errorf("请填写存储目录")
	}
	filename := t.Prefix + "_" + time.Now().UTC().Format("20060102T150405.000Z") + extension
	key := filename
	if t.StorageDir != "/" {
		key = t.StorageDir + "/" + filename
	}
	if _, err = b.db.Exec("UPDATE backup_runs SET object_key=?,target=? WHERE id=?", key, target, id); err != nil {
		return err
	}
	size, err := uploadBackup(ctx, client, t.Bucket, key, class, writeBackup)
	if err != nil {
		return fmt.Errorf("生成、上传或校验备份失败：%w", b.storageError(t, err))
	}
	if err = b.prune(ctx, client, t, id, target); err != nil {
		message = strings.TrimSpace(message + " 旧备份清理失败，下次成功后重试：" + b.storageError(t, err).Error())
		log.Printf("备份轮换：任务ID=%d 执行ID=%d %s", t.ID, id, message)
	}
	_, err = b.db.Exec("UPDATE backup_runs SET status='成功',ended=?,bytes=?,message=? WHERE id=?", backupTime(), size, message, id)
	return err
}

func (b *Service) prune(ctx context.Context, client *s3.Client, t backupTask, id int64, target string) error {
	for {
		var old int64
		var key string
		err := b.db.QueryRow(`SELECT id,object_key FROM backup_runs WHERE task_id=? AND target=? AND id<=?
   AND status='成功' AND deleted=0 ORDER BY id DESC LIMIT 1 OFFSET ?`, t.ID, target, id-1, t.Keep-1).Scan(&old, &key)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err = client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(t.Bucket), Key: aws.String(key)}); err != nil {
			return err
		}
		if _, err = b.db.Exec("UPDATE backup_runs SET deleted=1 WHERE id=?", old); err != nil {
			return err
		}
	}
}

func pathStyleEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
