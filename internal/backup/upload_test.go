package backup

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"my-navs/internal/navigation"
)

func TestBackupMultipart(t *testing.T) {
	for _, scenario := range []string{"success", "part failure", "truncated source"} {
		t.Run(scenario, func(t *testing.T) {
			contents := bytes.Repeat([]byte("a"), backupPartSize+23)
			var uploaded bytes.Buffer
			var lengths []int
			var abort, complete bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				switch {
				case r.Method == "POST" && q.Has("uploads"):
					if r.Header.Get("x-amz-storage-class") != "GLACIER" {
						t.Error("missing archive storage class")
					}
					fmt.Fprint(w, "<InitiateMultipartUploadResult><UploadId>upload</UploadId></InitiateMultipartUploadResult>")
				case r.Method == "PUT" && q.Has("partNumber"):
					if scenario == "part failure" {
						w.WriteHeader(http.StatusForbidden)
						fmt.Fprint(w, "<Error><Code>AccessDenied</Code></Error>")
						return
					}
					n, err := io.Copy(&uploaded, r.Body)
					if err != nil {
						t.Error(err)
					}
					lengths = append(lengths, int(n))
					w.Header().Set("ETag", `"part"`)
				case r.Method == "POST" && q.Has("uploadId"):
					if r.Header.Get("If-None-Match") != "*" {
						t.Error("missing overwrite protection")
					}
					complete = true
					fmt.Fprint(w, "<CompleteMultipartUploadResult><ETag>done</ETag></CompleteMultipartUploadResult>")
				case r.Method == "DELETE" && q.Has("uploadId"):
					abort = true
					w.WriteHeader(http.StatusNoContent)
				case r.Method == "HEAD":
					w.Header().Set("Content-Length", fmt.Sprint(uploaded.Len()))
					w.Header().Set("x-amz-storage-class", "GLACIER")
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					w.WriteHeader(400)
				}
			}))
			defer server.Close()
			c := s3.New(s3.Options{BaseEndpoint: &server.URL, UsePathStyle: true, Region: "us-east-1",
				Credentials:                credentials.NewStaticCredentialsProvider("access", "secret", ""),
				RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired})
			size, err := uploadBackup(context.Background(), c, "example", "test", "GLACIER", func(_ context.Context, w io.Writer) error {
				_, err := w.Write(contents)
				if err == nil && scenario == "truncated source" {
					return io.ErrUnexpectedEOF
				}
				return err
			})
			if scenario != "success" {
				if err == nil || !abort || complete {
					t.Fatalf("failed upload: abort=%v complete=%v err=%v", abort, complete, err)
				}
				return
			}
			if err != nil || size != int64(len(contents)) || !complete || abort || fmt.Sprint(lengths) != fmt.Sprintf("[%d 23]", backupPartSize) || !bytes.Equal(uploaded.Bytes(), contents) {
				t.Fatalf("upload: size=%d parts=%v complete=%v abort=%v err=%v", size, lengths, complete, abort, err)
			}
		})
	}
}

func TestStandardStorageClass(t *testing.T) {
	for _, provider := range []string{"aws", "oss", "cos"} {
		task := backupTask{Provider: provider, Class: "standard", Bucket: "sample-bucket", Region: "ap-guangzhou"}
		_, class, err := task.target()
		if err != nil || class != "STANDARD" {
			t.Fatalf("%s: class %q, error %v", provider, class, err)
		}
	}
	for _, actual := range []string{"", "STANDARD", "Standard"} {
		if !matchingBackupClass("STANDARD", actual) {
			t.Errorf("标准存储响应 %q 应当匹配", actual)
		}
	}
	if matchingBackupClass("STANDARD", "GLACIER") || matchingBackupClass("GLACIER", "") {
		t.Fatal("不同存储类型不能匹配")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Query().Has("uploads"):
			if r.Header.Get("x-amz-storage-class") != "STANDARD" {
				t.Error("必须显式上传为标准存储")
			}
			fmt.Fprint(w, "<InitiateMultipartUploadResult><UploadId>upload</UploadId></InitiateMultipartUploadResult>")
		case r.Method == "PUT":
			w.Header().Set("ETag", `"part"`)
		case r.Method == "POST":
			fmt.Fprint(w, "<CompleteMultipartUploadResult><ETag>done</ETag></CompleteMultipartUploadResult>")
		case r.Method == "HEAD":
			w.Header().Set("Content-Length", "3")
		default:
			t.Errorf("unexpected %s", r.Method)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	client := s3.New(s3.Options{BaseEndpoint: &server.URL, UsePathStyle: true, Region: "us-east-1",
		Credentials:                credentials.NewStaticCredentialsProvider("access", "secret", ""),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired})
	_, err := uploadBackup(context.Background(), client, "example", "test", "STANDARD", func(_ context.Context, w io.Writer) error {
		_, err := w.Write([]byte("abc"))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBackupRotationKeepsNewestAndOtherTargets(t *testing.T) {
	dir := t.TempDir()
	s, err := navigation.OpenSQLiteStore(filepath.Join(dir, "navs.db"), filepath.Join(dir, "navs.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Database().Close()
	b, err := New(s.Database(), dir, dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.db.Exec(`INSERT INTO backup_runs(id,task_id,trigger,status,object_key,target) VALUES
 (1,1,'手动','成功','old','current'),
 (2,1,'手动','成功','foreign','previous'),
 (3,1,'手动','成功','new','current'),
 (4,1,'手动','失败','failed','current'),
 (5,2,'手动','成功','other-task','current')`)
	if err != nil {
		t.Fatal(err)
	}
	var deleted []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "DELETE" {
			t.Errorf("unexpected %s", r.Method)
		}
		deleted = append(deleted, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	c := s3.New(s3.Options{BaseEndpoint: &server.URL, UsePathStyle: true, Region: "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider("access", "secret", "")})
	for range 2 {
		if err := b.prune(context.Background(), c, backupTask{ID: 1, Bucket: "example", Keep: 1}, 3, "current"); err != nil {
			t.Fatal(err)
		}
	}
	if fmt.Sprint(deleted) != "[/example/old]" {
		t.Fatal(deleted)
	}
}
