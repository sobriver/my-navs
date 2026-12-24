package backup

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type backupListRow struct {
	backupTask
	Next   time.Time
	Recent []backupRun
}

type backupView struct {
	Title, Error, Notice string
	Tasks                []backupListRow
	Edit                 *backupTask
	CopyFrom             int64
	History              *backupTask
	Runs                 []backupRun
	Detail               *backupRun
	Older                int64
}

func (b *Service) runs(task, before, run int64, limit int) ([]backupRun, error) {
	rows, err := b.db.Query(`SELECT id,task_id,trigger,started,ended,status,message,object_key,target,bytes,deleted
 FROM backup_runs WHERE task_id=? AND (?=0 OR id<?) AND (?=0 OR id=?) ORDER BY id DESC LIMIT ?`,
		task, before, before, run, run, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []backupRun
	for rows.Next() {
		var r backupRun
		if err := rows.Scan(&r.ID, &r.TaskID, &r.Trigger, &r.Started, &r.Ended, &r.Status, &r.Message, &r.Key, &r.Target, &r.Bytes, &r.Deleted); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

func (a pageHandler) backupPage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	v := backupView{Title: a.title}
	if query.Get("saved") == "1" {
		v.Notice = "已保存"
	}
	if query.Get("queued") == "1" {
		v.Notice = "已记录触发，可以在执行历史中查看状态"
	}
	if query.Get("deleted") == "1" {
		v.Notice = "任务已删除"
	}
	if query.Get("delete_busy") == "1" {
		v.Error = errTaskBusy.Error()
	}
	if query.Get("new") == "1" {
		v.Edit = &backupTask{Type: backupDirectory, Class: "standard", Keep: 1, Prefix: "backup", Cron: "0 3 * * *", Region: "us-east-1"}
		if raw := query.Get("copy"); raw != "" {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id < 1 {
				http.NotFound(w, r)
				return
			}
			source, err := a.service.task(id)
			if errors.Is(err, sql.ErrNoRows) {
				http.NotFound(w, r)
				return
			}
			if err != nil {
				a.backupError(w, err)
				return
			}
			v.Edit = &source
			v.CopyFrom = id
		}
	}
	edit, _ := strconv.ParseInt(query.Get("edit"), 10, 64)
	history, _ := strconv.ParseInt(query.Get("history"), 10, 64)
	run, _ := strconv.ParseInt(query.Get("run"), 10, 64)
	before, _ := strconv.ParseInt(query.Get("before"), 10, 64)
	a.renderBackup(w, v, edit, history, run, before, http.StatusOK, query.Get("format") == "json")
}

func (a pageHandler) renderBackup(w http.ResponseWriter, v backupView, edit, history, run, before int64, status int, asJSON bool) {
	tasks, err := a.service.tasks()
	if err != nil {
		a.backupError(w, err)
		return
	}
	for _, t := range tasks {
		row := backupListRow{backupTask: t}
		if s, err := t.schedule(); err == nil {
			row.Next = s.Next(time.Now())
		}
		row.Recent, err = a.service.runs(t.ID, 0, 0, 3)
		if err != nil {
			a.backupError(w, err)
			return
		}
		v.Tasks = append(v.Tasks, row)
		if t.ID == edit && v.Edit == nil {
			v.Edit = &t
		}
		if t.ID == history {
			v.History = &t
		}
	}
	if v.History != nil {
		v.Runs, err = a.service.runs(history, before, 0, 21)
		if err != nil {
			a.backupError(w, err)
			return
		}
		if len(v.Runs) > 20 {
			v.Older = v.Runs[19].ID
			v.Runs = v.Runs[:20]
		}
		if run > 0 {
			rows, err := a.service.runs(history, 0, run, 1)
			if err != nil {
				a.backupError(w, err)
				return
			}
			if len(rows) > 0 {
				v.Detail = &rows[0]
			}
		}
	}
	data, err := json.Marshal(v.clientView())
	if err != nil {
		a.backupError(w, err)
		return
	}
	if asJSON {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		w.Write(data)
		return
	}
	a.render(w, status, "backups.html", struct{ Title, Data string }{v.Title, string(data)})
}

func (a pageHandler) backupError(w http.ResponseWriter, err error) {
	log.Printf("备份管理：%v", err)
	http.Error(w, "备份管理内部错误", http.StatusInternalServerError)
}

func (a pageHandler) backupAction(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "表单无效", http.StatusBadRequest)
		return
	}
	id, _ := strconv.ParseInt(r.PostForm.Get("id"), 10, 64)
	action := r.PostForm.Get("action")
	if action == "delete" {
		err := a.service.deleteTask(id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			http.NotFound(w, r)
		case errors.Is(err, errTaskBusy):
			http.Redirect(w, r, "/admin/backups?delete_busy=1", http.StatusSeeOther)
		case err != nil:
			a.backupError(w, err)
		default:
			log.Printf("备份任务已删除：任务ID=%d", id)
			http.Redirect(w, r, "/admin/backups?deleted=1", http.StatusSeeOther)
		}
		return
	}
	if action == "run" {
		if err := a.service.enqueue(id, "手动"); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				http.NotFound(w, r)
				return
			}
			a.backupError(w, err)
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/admin/backups?history=%d&queued=1#history", id), http.StatusSeeOther)
		return
	}
	if action != "save" && action != "test_hermes" {
		http.Error(w, "操作无效", http.StatusBadRequest)
		return
	}
	field := func(name string) string { return strings.TrimSpace(r.PostForm.Get(name)) }
	keep, _ := strconv.Atoi(field("keep"))
	dir := field("storage_dir")
	if dir != "" && strings.Trim(dir, "/") == "" {
		dir = "/"
	} else {
		dir = strings.Trim(dir, "/")
	}
	t := backupTask{ID: id, Type: field("type"), Name: field("name"), Provider: field("provider"),
		Bucket: field("bucket"), Region: field("region"), Class: field("class"),
		Prefix: field("prefix"), Cron: field("cron"), Keep: keep, StorageDir: dir}
	switch t.kind() {
	case backupDirectory:
		t.Source = field("source")
	case backupHermes:
		port, _ := strconv.Atoi(field("ssh_port"))
		t.Hermes = &hermesSource{HermesSettings: HermesSettings{
			Host: field("ssh_host"), Port: port, User: field("ssh_user"), Auth: field("ssh_auth"),
			Home: field("hermes_home"), Command: field("hermes_command"),
		}}
	case backupMariaDB:
		port, _ := strconv.Atoi(field("mariadb_port"))
		t.MariaDB = &mariaDBSource{Host: field("mariadb_host"), Port: port,
			User: field("mariadb_user"), Database: field("mariadb_database")}
	}
	copyFrom, _ := strconv.ParseInt(field("copy_from"), 10, 64)
	credentialSource := id
	if id == 0 {
		credentialSource = copyFrom
	}
	if credentialSource != 0 {
		saved, err := a.service.task(credentialSource)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			a.backupError(w, err)
			return
		}
		t.Credential = saved.Credential
		t.SealedCredentials = saved.SealedCredentials
		if h, old := t.Hermes, saved.Hermes; h != nil && old != nil && r.PostForm.Get("ssh_secret") == "" &&
			h.Host == old.Host && h.Port == old.Port && h.User == old.User && h.Auth == old.Auth {
			h.Fingerprint = old.Fingerprint
			h.SealedSecret = old.SealedSecret
		}
		if t.MariaDB != nil && saved.MariaDB != nil &&
			t.MariaDB.Host == saved.MariaDB.Host && t.MariaDB.Port == saved.MariaDB.Port && t.MariaDB.User == saved.MariaDB.User {
			t.MariaDB.SealedPassword = saved.MariaDB.SealedPassword
		}
	}
	if action == "test_hermes" {
		a.service.testHermes(w, r, t.Hermes)
		return
	}
	edit := t
	if edit.Hermes != nil && r.PostForm.Get("ssh_secret") != "" {
		// New secrets are never echoed to the browser or saved on a validation failure.
		edit.Hermes = &hermesSource{HermesSettings: t.Hermes.HermesSettings}
	}
	v := backupView{Title: a.title, Edit: &edit, CopyFrom: copyFrom}
	creds := storageCredentials{ID: field("access_key_id"), Secret: field("secret_access_key"), Token: field("session_token")}
	newCredentials := creds != (storageCredentials{})
	var err error
	if newCredentials {
		t.SealedCredentials, err = a.service.sealCredentials(creds)
	}
	if password := r.PostForm.Get("mariadb_password"); t.MariaDB != nil && password != "" {
		t.MariaDB.SealedPassword = a.service.cipher.Seal(nil, nil, []byte(password), []byte(mariaDBPasswordContext))
	}
	if err == nil && t.Hermes != nil {
		err = a.service.prepareHermes(r.Context(), t.Hermes, r.PostForm.Get("ssh_secret"))
	}
	if err == nil {
		err = a.service.validate(t)
	}
	if err != nil {
		v.Error = err.Error()
		a.renderBackup(w, v, 0, 0, 0, 0, http.StatusBadRequest, false)
		return
	}
	config, err := json.Marshal(t)
	if err != nil {
		a.backupError(w, err)
		return
	}
	if id == 0 {
		var result sql.Result
		result, err = a.service.db.Exec("INSERT INTO backup_tasks(config) VALUES(?)", config)
		if err == nil {
			id, _ = result.LastInsertId()
		}
	} else {
		var result sql.Result
		result, err = a.service.db.Exec("UPDATE backup_tasks SET config=? WHERE id=?", config, id)
		if err == nil {
			if n, _ := result.RowsAffected(); n == 0 {
				http.NotFound(w, r)
				return
			}
		}
	}
	if err != nil {
		a.backupError(w, err)
		return
	}
	log.Printf("备份任务已保存：任务=%q 任务ID=%d 类型=%s", t.Name, id, t.kind())
	http.Redirect(w, r, "/admin/backups?saved=1", http.StatusSeeOther)
}

// Handlers returns the backup administration handlers. The server applies authentication.
func (b *Service) Handlers(title string, render func(http.ResponseWriter, int, string, any)) (http.HandlerFunc, http.HandlerFunc) {
	page := pageHandler{service: b, title: title, render: render}
	return page.backupPage, page.backupAction
}

type pageHandler struct {
	service *Service
	title   string
	render  func(http.ResponseWriter, int, string, any)
}
