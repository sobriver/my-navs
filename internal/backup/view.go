package backup

import "time"

func displayTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format(time.DateTime)
}

type clientTask struct {
	ID                                                          int64
	Name, Source, Provider, Bucket, Region, Class, Prefix, Cron string
	Keep                                                        int
	HasCredentials                                              bool
	StorageDir                                                  string
	Type                                                        string
	MariaDB                                                     *clientMariaDB
	Hermes                                                      *clientHermes
}

type clientMariaDB struct {
	Host, User, Database string
	Port                 int
	HasPassword          bool
}

func clientTaskFrom(t backupTask) clientTask {
	out := clientTask{
		ID: t.ID, Name: t.Name, Source: t.Source, Provider: t.Provider,
		Bucket: t.Bucket, Region: t.Region, Class: t.Class, Prefix: t.Prefix,
		Cron: t.Cron, Keep: t.Keep, HasCredentials: t.HasCredentials(), StorageDir: t.StorageDir, Type: t.kind(),
	}
	if t.MariaDB != nil {
		out.MariaDB = &clientMariaDB{Host: t.MariaDB.Host, Port: t.MariaDB.Port, User: t.MariaDB.User,
			Database: t.MariaDB.Database, HasPassword: len(t.MariaDB.SealedPassword) != 0}
	}
	if t.Hermes != nil {
		out.Hermes = &clientHermes{HermesSettings: t.Hermes.HermesSettings, HasSecret: len(t.Hermes.SealedSecret) > 0}
	}
	return out
}

type clientRun struct {
	ID, TaskID                                              int64
	Trigger, Started, Ended, Status, Message, Key, Duration string
	Bytes                                                   int64
	Deleted                                                 bool
}

func clientRunFrom(r backupRun) clientRun {
	started, _ := time.Parse(time.RFC3339, r.Started)
	ended, _ := time.Parse(time.RFC3339, r.Ended)
	duration := "—"
	if !started.IsZero() && !ended.Before(started) {
		duration = ended.Sub(started).String()
	}
	return clientRun{
		ID: r.ID, TaskID: r.TaskID, Trigger: r.Trigger, Started: displayTime(started),
		Ended: displayTime(ended), Status: r.Status, Message: r.Message, Key: r.Key,
		Duration: duration, Bytes: r.Bytes, Deleted: r.Deleted,
	}
}

func clientRuns(runs []backupRun) []clientRun {
	result := make([]clientRun, 0, len(runs))
	for _, run := range runs {
		result = append(result, clientRunFrom(run))
	}
	return result
}

type clientRow struct {
	clientTask
	Next   string
	Recent []clientRun
}

type clientView struct {
	Error, Notice   string
	Tasks           []clientRow
	Edit, History   *clientTask
	CopyFrom, Older int64
	Runs            []clientRun
	Detail          *clientRun
}

func (v backupView) clientView() clientView {
	out := clientView{Error: v.Error, Notice: v.Notice, CopyFrom: v.CopyFrom,
		Older: v.Older, Runs: clientRuns(v.Runs), Tasks: make([]clientRow, 0, len(v.Tasks))}
	for _, row := range v.Tasks {
		out.Tasks = append(out.Tasks, clientRow{clientTaskFrom(row.backupTask), displayTime(row.Next), clientRuns(row.Recent)})
	}
	if v.Edit != nil {
		edit := clientTaskFrom(*v.Edit)
		if v.CopyFrom != 0 {
			edit.ID = 0
		}
		out.Edit = &edit
	}
	if v.History != nil {
		history := clientTaskFrom(*v.History)
		out.History = &history
	}
	if v.Detail != nil {
		detail := clientRunFrom(*v.Detail)
		out.Detail = &detail
	}
	return out
}
