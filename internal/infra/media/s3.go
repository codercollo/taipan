package media

import (
	"context"
	"github.com/codercollo/taipan/internal/domain"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"io"
	"strings"
	"time"
)

type S3BlobStore struct {
	client *minio.Client
	signer *minio.Client
	bucket string
}

func NewS3BlobStore(endpoint, bucket, accessKey, secretKey string, secure bool) (*S3BlobStore, error) {
	endpoint = strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
	if bucket == "" {
		bucket = "taipan"
	}
	c, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(accessKey, secretKey, ""), Secure: secure})
	if err != nil {
		return nil, err
	}
	return &S3BlobStore{client: c, signer: c, bucket: bucket}, nil
}

func (s *S3BlobStore) SetPublicEndpoint(endpoint string, secure bool, accessKey, secretKey string) error {
	endpoint = strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
	c, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(accessKey, secretKey, ""), Secure: secure})
	if err != nil {
		return err
	}
	s.signer = c
	return nil
}
func (s *S3BlobStore) Put(ctx context.Context, key, contentType string, r io.Reader) (domain.BlobObject, error) {
	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return domain.BlobObject{}, err
	}
	if !exists {
		if err = s.client.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{}); err != nil {
			return domain.BlobObject{}, err
		}
	}
	info, err := s.client.PutObject(ctx, s.bucket, key, r, -1, minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return domain.BlobObject{}, err
	}
	return domain.BlobObject{Key: key, ContentType: contentType, Size: info.Size, ETag: info.ETag}, nil
}
func (s *S3BlobStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	return s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
}
func (s *S3BlobStore) Delete(ctx context.Context, key string) error {
	return s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
}
func (s *S3BlobStore) PublicURL(key string) string { return key }

func (s *S3BlobStore) SignedURL(ctx context.Context, key string, expiry time.Duration) (string, error) {
	if expiry <= 0 || expiry > 15*time.Minute {
		expiry = 5 * time.Minute
	}
	u, err := s.signer.PresignedGetObject(ctx, s.bucket, key, expiry, nil)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}
