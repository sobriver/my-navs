package backup

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"my-navs/internal/navigation"
)

func testSSHKey(t *testing.T) (ssh.Signer, string) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "test")
	if err != nil {
		t.Fatal(err)
	}
	return signer, string(pem.EncodeToMemory(block))
}

func TestHermesTask(t *testing.T) {
	dir := t.TempDir()
	store, err := navigation.OpenSQLiteStore(filepath.Join(dir, "navs.db"), filepath.Join(dir, "navs.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Database().Close()
	service, err := New(store.Database(), dir, "", make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	signer, key := testSSHKey(t)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(5 * time.Second))
			ssh.NewServerConn(conn, cfg)
		}
	}()
	page, action := service.Handlers("test", func(w http.ResponseWriter, status int, _ string, _ any) { w.WriteHeader(status) })
	form := url.Values{"action": {"save"}, "type": {"hermes"}, "name": {"Hermes"}, "provider": {"oss"}, "bucket": {"private-bucket"}, "region": {"cn-shanghai"}, "class": {"standard"},
		"storage_dir": {"hermes"}, "prefix": {"backup"}, "cron": {"0 3 * * *"}, "keep": {"2"}, "access_key_id": {"oss-id"}, "secret_access_key": {"oss-key"},
		"ssh_host": {"127.0.0.1"}, "ssh_user": {"alice"}, "ssh_port": {strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)}, "ssh_auth": {"key"}, "ssh_secret": {key}}
	post := func(status int) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/admin/backups", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		action(w, r)
		if w.Code != status {
			t.Fatalf("status=%d want %d", w.Code, status)
		}
	}
	post(303)
	listener.Close() // Edits and copies that reuse credentials must work offline.
	saved, err := service.task(1)
	if err != nil || saved.Hermes == nil {
		t.Fatal("missing hermes config", err)
	}
	if _, err := service.hermesAuth(saved.Hermes); err != nil {
		t.Fatal(err)
	}
	if saved.Hermes.Fingerprint != ssh.FingerprintSHA256(signer.PublicKey()) {
		t.Fatal("host key was not learned automatically")
	}
	var raw []byte
	if err := service.db.QueryRow("SELECT config FROM backup_tasks WHERE id=1").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("PRIVATE KEY")) {
		t.Fatal("unencrypted private key")
	}
	w := httptest.NewRecorder()
	page(w, httptest.NewRequest("GET", "/admin/backups?format=json&edit=1", nil))
	data := w.Body.String()
	if !strings.Contains(data, "\"HasSecret\":true") || strings.Contains(data, "Sealed") || strings.Contains(data, "PRIVATE KEY") || strings.Contains(data, "Fingerprint") {
		t.Fatal("unsafe or incomplete client view")
	}
	for _, k := range []string{"ssh_secret", "access_key_id", "secret_access_key"} {
		form.Del(k)
	}
	form.Set("id", "1")
	form.Set("ssh_fingerprint", "ignored legacy value")
	post(303)
	form.Set("id", "0")
	form.Set("copy_from", "1")
	post(303)
	for field, value := range map[string]string{"ssh_host": "other", "ssh_port": "2022", "ssh_user": "other", "ssh_auth": "password", "hermes_command": "/bin/sh", "hermes_home": "../home"} {
		old := form.Get(field)
		form.Set(field, value)
		post(400)
		form.Set(field, old)
	}
}

func TestHermesSSH(t *testing.T) {
	signer, _ := testSSHKey(t)
	var attempts atomic.Int32
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		attempts.Add(1)
		if c.User() != "alice" || string(p) != "only-for-auth" {
			return nil, fmt.Errorf("bad credentials")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	payload := "PK\x03\x04test"
	report := hermesReport{Home: "/srv/hermes", Command: "/usr/bin/hermes", Size: int64(len(payload)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 3; i++ {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.SetDeadline(time.Now().Add(5 * time.Second))
			server, chans, reqs, err := ssh.NewServerConn(conn, cfg)
			if err != nil {
				conn.Close()
				continue
			}
			defer server.Close()
			go ssh.DiscardRequests(reqs)
			channel := <-chans
			if channel == nil {
				return
			}
			ch, requests, err := channel.Accept()
			if err != nil {
				return
			}
			req := <-requests
			if req == nil || req.Type != "exec" || !bytes.Equal(req.Payload, ssh.Marshal(struct{ Command string }{"python3 -I -"})) {
				t.Error("unexpected SSH command")
				return
			}
			req.Reply(true, nil)
			input, _ := io.ReadAll(ch)
			if bytes.Contains(input, []byte("only-for-auth")) || !bytes.Contains(input, []byte("srv/hermes")) {
				t.Error("bad SSH stdin")
			}
			json.NewEncoder(ch).Encode(report)
			io.WriteString(ch, payload)
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{0}))
			ch.Close()
		}
	}()
	h := &hermesSource{HermesSettings: HermesSettings{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "alice", Home: "/srv/hermes", Auth: "password"}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = h.connect(ctx, nil)
	if err != nil || h.Fingerprint != ssh.FingerprintSHA256(signer.PublicKey()) {
		t.Fatal("probe", err)
	}
	h.Fingerprint = "SHA256:wrong"
	auth := ssh.Password("only-for-auth")
	if _, err = h.run(ctx, auth, nil); err == nil || attempts.Load() != 0 {
		t.Fatal("untrusted server received credentials")
	}
	h.Fingerprint = ssh.FingerprintSHA256(signer.PublicKey())
	var out bytes.Buffer
	result, err := h.run(ctx, auth, &out)
	if err != nil || result != report || out.String() != payload || attempts.Load() != 1 {
		t.Fatal("transfer", err, result)
	}
	<-done
	_, err = readHermes(strings.NewReader("{\"Error\":\"backup\",\"ExitCode\":127,\"Command\":\"/opt/bin/hermes\",\"stderr\":\"private\"}\n"), nil)
	if err == nil || !strings.Contains(err.Error(), "127") || !strings.Contains(err.Error(), "/opt/bin/hermes") || strings.Contains(err.Error(), "private") {
		t.Fatalf("bad CLI error message: %v", err)
	}
	header, _ := json.Marshal(report)
	for _, bad := range []string{payload + "extra", payload[:4], payload[:4] + "bad!", "corrupt!"} {
		if _, err := readHermes(strings.NewReader(string(header)+"\n"+bad), io.Discard); err == nil {
			t.Error("accepted corrupt backup")
		}
	}
}
