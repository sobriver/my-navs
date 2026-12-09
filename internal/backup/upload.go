package backup

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const backupPartSize = 8 * 1024 * 1024

var backupUploadSlot = make(chan struct{}, 1)

// uploadBackup streams the backup in bounded parts and stops its producer on failure.
func uploadBackup(ctx context.Context, client *s3.Client, bucket, key, storageClass string, writeBackup func(context.Context, io.Writer) error) (size int64, err error) {
	select {
	case backupUploadSlot <- struct{}{}:
		defer func() { <-backupUploadSlot }()
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	created, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String(key), StorageClass: types.StorageClass(storageClass)})
	if err != nil {
		return 0, err
	}
	completed := false
	defer func() {
		if !completed {
			abortCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if _, abortErr := client.AbortMultipartUpload(abortCtx, &s3.AbortMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String(key), UploadId: created.UploadId}); abortErr != nil {
				err = fmt.Errorf("%w；取消分片上传失败：%v", err, abortErr)
			}
		}
	}()
	reader, writer := io.Pipe()
	producerCtx, cancelProducer := context.WithCancel(ctx)
	done := make(chan struct{})
	var producerErr error
	go func() {
		defer close(done)
		producerErr = writeBackup(producerCtx, writer)
		_ = writer.CloseWithError(producerErr)
	}()
	defer func() {
		cancelProducer()
		_ = reader.CloseWithError(err)
		<-done
	}()
	buffer := make([]byte, backupPartSize)
	parts := make([]types.CompletedPart, 0)
	for number := int32(1); ; number++ {
		n, readErr := io.ReadFull(reader, buffer)
		if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
			return size, readErr
		}
		if n == 0 {
			break
		}
		if number > 10000 {
			return size, fmt.Errorf("备份超过 10000 个分片")
		}
		part, uploadErr := client.UploadPart(ctx, &s3.UploadPartInput{Bucket: aws.String(bucket), Key: aws.String(key), UploadId: created.UploadId, PartNumber: aws.Int32(number), Body: bytes.NewReader(buffer[:n]), ContentLength: aws.Int64(int64(n))})
		if uploadErr != nil {
			return size, uploadErr
		}
		parts = append(parts, types.CompletedPart{ETag: part.ETag, PartNumber: aws.Int32(number)})
		size += int64(n)
		if readErr == io.ErrUnexpectedEOF {
			break
		}
	}
	<-done
	if producerErr != nil {
		return size, producerErr
	}
	_, err = client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String(key), UploadId: created.UploadId, IfNoneMatch: aws.String("*"), MultipartUpload: &types.CompletedMultipartUpload{Parts: parts}})
	if err != nil {
		return size, err
	}
	completed = true
	head, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		return size, err
	}
	if aws.ToInt64(head.ContentLength) != size || !matchingBackupClass(storageClass, string(head.StorageClass)) {
		return size, fmt.Errorf("上传后对象大小或存储类型不匹配（实际 %s）", head.StorageClass)
	}
	return size, nil
}

func matchingBackupClass(requested, actual string) bool {
	if requested == actual {
		return true
	}
	switch requested {
	case "STANDARD":
		return actual == "" || actual == "Standard"
	case "GLACIER":
		return actual == "Archive"
	case "DEEP_ARCHIVE":
		return actual == "ColdArchive"
	default:
		return false
	}
}
