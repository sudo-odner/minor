package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type objectStorage struct {
	client *minio.Client
	bucket string
}

func openObjectStorage(ctx context.Context) (*objectStorage, error) {
	address := os.Getenv("S3_ENDPOINT")
	if address == "" {
		return nil, nil
	}
	endpoint, err := url.Parse(address)
	if err != nil || endpoint.Host == "" || endpoint.User != nil ||
		(endpoint.Scheme != "http" && endpoint.Scheme != "https") ||
		(endpoint.Path != "" && endpoint.Path != "/") || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return nil, errors.New("S3_ENDPOINT must be an HTTP or HTTPS origin")
	}
	key := os.Getenv("S3_ACCESS_KEY")
	secret := os.Getenv("S3_SECRET_KEY")
	bucket := os.Getenv("S3_BUCKET")
	if key == "" || secret == "" || bucket == "" {
		return nil, errors.New("S3_ACCESS_KEY, S3_SECRET_KEY and S3_BUCKET are required")
	}
	client, err := minio.New(endpoint.Host, &minio.Options{
		Creds:        credentials.NewStaticV4(key, secret, ""),
		Secure:       endpoint.Scheme == "https",
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		return nil, err
	}
	exists, err := client.BucketExists(ctx, bucket)
	if err != nil {
		return nil, fmt.Errorf("check bucket: %w", err)
	}
	if !exists {
		err := client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{})
		if err != nil && minio.ToErrorResponse(err).Code != "BucketAlreadyOwnedByYou" {
			return nil, fmt.Errorf("create bucket: %w", err)
		}
	}
	return &objectStorage{client: client, bucket: bucket}, nil
}

func (s *objectStorage) put(ctx context.Context, key string, file io.Reader, info metadata) error {
	_, err := s.client.PutObject(ctx, s.bucket, key, file, info.Size, minio.PutObjectOptions{
		ContentType:      "application/octet-stream",
		DisableMultipart: true,
		UserMetadata: map[string]string{
			"filename": base64.RawStdEncoding.EncodeToString([]byte(info.Name)),
			"owner":    info.Owner,
		},
	})
	return err
}

func (s *objectStorage) stat(ctx context.Context, key string) (metadata, error) {
	object, err := s.client.StatObject(ctx, s.bucket, key, minio.StatObjectOptions{})
	if err != nil {
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return metadata{}, os.ErrNotExist
		}
		return metadata{}, err
	}
	name, err := base64.RawStdEncoding.DecodeString(object.Metadata.Get("X-Amz-Meta-Filename"))
	if err != nil || len(name) == 0 {
		return metadata{}, errors.New("invalid object filename")
	}
	info := fileMetadata(key, string(name), object.Size)
	info.Owner = object.Metadata.Get("X-Amz-Meta-Owner")
	return info, nil
}

func fileMetadata(key, name string, size int64) metadata {
	parts := strings.Split(key, "/")
	id := parts[len(parts)-1]
	location := "/api/v1/uploads/" + id
	if len(parts) == 3 && parts[0] == "channels" {
		location = "/api/v1/uploads/" + key
	}
	return metadata{ID: id, Name: name, Size: size, URL: location}
}
