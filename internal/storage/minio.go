package storage

import (
	"context"
	"fmt"
	"io"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type MinioStore struct {
	client *minio.Client
	bucket string
}

func NewMinioStore(endpoint, accessKey, secretKey, bucket string, useSSL bool) (*MinioStore, error) {
	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("create minio client: %w", err)
	}

	store := &MinioStore{
		client: client,
		bucket: bucket,
	}

	// verificar que el bucket exista
	exists, err := client.BucketExists(context.Background(), bucket)
	if err != nil {
		return nil, fmt.Errorf("check bucket existence: %w", err)
	}
	if !exists {
		return nil, fmt.Errorf("bucket %q does not exists", bucket)
	}

	return store, nil
}

// upload sobre un archivo
func (m *MinioStore) Upload(ctx context.Context, key string, reader io.Reader, size int64) error {
	// Si size es -1, MinIO intentará determinar el tamaño automáticamente
	// Esto funciona para algunos readers pero no todos
	opts := minio.PutObjectOptions{
		ContentType: "application/pdf",
	}

	_, err := m.client.PutObject(ctx, m.bucket, key, reader, size, opts)
	if err != nil {
		return fmt.Errorf("minio upload %q: %w", key, err)
	}

	return nil
}

// download sobre un archivo
func (m *MinioStore) Download(ctx context.Context, key string) (io.ReadCloser, error) {
	obj, err := m.client.GetObject(ctx, m.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("minio download %q: %w", key, err)
	}
	// Verificar que el objeto existe haciendo un Stat
	// (GetObject no falla inmediatamente si el objeto no existe)
	_, err = obj.Stat()
	if err != nil {
		return nil, fmt.Errorf("minio stat %q: %w", key, err)
	}
	return obj, nil
}

// delete un archivo de minio
func (m *MinioStore) Delete(ctx context.Context, key string) error {
	err := m.client.RemoveObject(ctx, m.bucket, key, minio.RemoveObjectOptions{})
	if err != nil {
		return fmt.Errorf("minio delete %q: %w", key, err)
	}
	return nil
}

func (m *MinioStore) Exists(ctx context.Context, key string) (bool, error) {
	_, err := m.client.StatObject(ctx, m.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		// si el error es "object not found", retornar false sin error
		errResponse := minio.ToErrorResponse(err)
		if errResponse.Code == "NoSuchKey" {
			return false, nil
		}
		return false, fmt.Errorf("minio exists %q: %w", key, err)
	}
	return true, nil
}
