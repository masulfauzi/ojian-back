// Package storage menyediakan penyimpanan objek (MinIO/S3) untuk file media.
package storage

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/masulfauzi/ojian-back/internal/config"
)

// region dipakai klien presign agar pembuatan URL tidak perlu memanggil MinIO.
const region = "us-east-1"

// Storage adalah penyimpanan objek privat dengan URL bertanda tangan berumur pendek.
type Storage interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	PresignGet(ctx context.Context, key string, ttl time.Duration, downloadName string) (string, error)
	// PresignDownload seperti PresignGet tetapi memaksa unduh (Content-Disposition: attachment),
	// dipakai untuk berkas yang tidak boleh dirender inline (mis. PDF bukti izin).
	PresignDownload(ctx context.Context, key string, ttl time.Duration, downloadName string) (string, error)
	Remove(ctx context.Context, key string) error
}

// MinIO adalah implementasi Storage untuk MinIO atau S3 kompatibel.
type MinIO struct {
	client *minio.Client
	// presigner memakai endpoint publik (yang dapat dijangkau browser).
	presigner *minio.Client
	bucket    string
}

// NewMinIO membuat klien dan memastikan bucket ada. Gagal bila MinIO tidak dapat dijangkau.
func NewMinIO(ctx context.Context, cfg config.StorageConfig) (*MinIO, error) {
	creds := credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, "")
	client, err := minio.New(cfg.Endpoint, &minio.Options{Creds: creds, Secure: cfg.UseSSL, Region: region})
	if err != nil {
		return nil, fmt.Errorf("membuat klien MinIO: %w", err)
	}
	presigner, err := minio.New(cfg.PublicEndpoint, &minio.Options{Creds: creds, Secure: cfg.UseSSL, Region: region})
	if err != nil {
		return nil, fmt.Errorf("membuat klien presign MinIO: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	exists, err := client.BucketExists(ctx, cfg.Bucket)
	if err != nil {
		return nil, fmt.Errorf("menghubungi MinIO di %s: %w", cfg.Endpoint, err)
	}
	if !exists {
		if err := client.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{Region: region}); err != nil {
			return nil, fmt.Errorf("membuat bucket %s: %w", cfg.Bucket, err)
		}
	}
	return &MinIO{client: client, presigner: presigner, bucket: cfg.Bucket}, nil
}

func (m *MinIO) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	_, err := m.client.PutObject(ctx, m.bucket, key, r, size, minio.PutObjectOptions{ContentType: contentType})
	return err
}

// PresignGet membuat URL unduhan bertanda tangan. downloadName (opsional) dipakai sebagai nama
// file saat diunduh.
func (m *MinIO) PresignGet(ctx context.Context, key string, ttl time.Duration, downloadName string) (string, error) {
	params := url.Values{}
	if downloadName != "" {
		params.Set("response-content-disposition", fmt.Sprintf("inline; filename=%q", downloadName))
	}
	u, err := m.presigner.PresignedGetObject(ctx, m.bucket, key, ttl, params)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func (m *MinIO) PresignDownload(ctx context.Context, key string, ttl time.Duration, downloadName string) (string, error) {
	params := url.Values{}
	params.Set("response-content-disposition", fmt.Sprintf("attachment; filename=%q", downloadName))
	u, err := m.presigner.PresignedGetObject(ctx, m.bucket, key, ttl, params)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func (m *MinIO) Remove(ctx context.Context, key string) error {
	return m.client.RemoveObject(ctx, m.bucket, key, minio.RemoveObjectOptions{})
}
