// Package s3 provides an S3-compatible storage adapter for AWS S3, Cloudflare R2, MinIO, and DigitalOcean Spaces.
package s3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/ishubhamsingh2e/bourbon/framework/storage"
)

// Config configures an S3-compatible object storage bucket.
type Config struct {
	Bucket          string
	Region          string
	Endpoint        string
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
	Prefix          string
	PublicBaseURL   string
	UsePathStyle    bool
	HTTPClient      *http.Client
}

// Store implements storage.Storage and storage.Driver backed by S3.
type Store struct {
	client        *awss3.Client
	presigner     *awss3.PresignClient
	bucket        string
	prefix        string
	publicBaseURL string
}

// Open initializes an S3-compatible Store from cfg.
func Open(ctx context.Context, cfg Config) (*Store, error) {
	if cfg.Bucket == "" {
		return nil, errors.New("s3: bucket is required")
	}
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}

	var loadOpts []func(*awsconfig.LoadOptions) error
	loadOpts = append(loadOpts, awsconfig.WithRegion(region))
	if cfg.AccessKeyID != "" || cfg.SecretAccessKey != "" {
		loadOpts = append(loadOpts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, cfg.SessionToken),
		))
	}
	if cfg.HTTPClient != nil {
		loadOpts = append(loadOpts, awsconfig.WithHTTPClient(cfg.HTTPClient))
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, loadOpts...)
	if err != nil {
		return nil, fmt.Errorf("s3: load aws config: %w", err)
	}

	client := awss3.NewFromConfig(awsCfg, func(o *awss3.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
		}
		o.UsePathStyle = cfg.UsePathStyle
	})

	return &Store{
		client:        client,
		presigner:     awss3.NewPresignClient(client),
		bucket:        cfg.Bucket,
		prefix:        strings.Trim(cfg.Prefix, "/"),
		publicBaseURL: strings.TrimRight(cfg.PublicBaseURL, "/"),
	}, nil
}

// Open implements storage.Driver.
func (s *Store) Open() (storage.Storage, error) {
	if s == nil || s.client == nil {
		return nil, errors.New("s3: store is not initialized")
	}
	return s, nil
}

func (s *Store) objectKey(p string) string {
	cleaned := strings.TrimLeft(path.Clean("/"+p), "/")
	if s.prefix == "" {
		return cleaned
	}
	if cleaned == "" {
		return s.prefix
	}
	return s.prefix + "/" + cleaned
}

// Put uploads content to the object key derived from p.
func (s *Store) Put(ctx context.Context, p string, content io.Reader) error {
	_, err := s.client.PutObject(ctx, &awss3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.objectKey(p)),
		Body:   content,
	})
	return err
}

// Get downloads the object at p. The caller must close the returned ReadCloser.
func (s *Store) Get(ctx context.Context, p string) (io.ReadCloser, error) {
	out, err := s.client.GetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.objectKey(p)),
	})
	if err != nil {
		return nil, err
	}
	return out.Body, nil
}

// Delete removes the object at p.
func (s *Store) Delete(ctx context.Context, p string) error {
	_, err := s.client.DeleteObject(ctx, &awss3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.objectKey(p)),
	})
	return err
}

// Exists reports whether an object exists at p.
func (s *Store) Exists(ctx context.Context, p string) (bool, error) {
	_, err := s.client.HeadObject(ctx, &awss3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.objectKey(p)),
	})
	if err != nil {
		var notFound *types.NotFound
		if errors.As(err, &notFound) {
			return false, nil
		}
		if strings.Contains(err.Error(), "StatusCode: 404") || strings.Contains(err.Error(), "NotFound") {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// Size returns the byte length of the object at p.
func (s *Store) Size(ctx context.Context, p string) (int64, error) {
	out, err := s.client.HeadObject(ctx, &awss3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.objectKey(p)),
	})
	if err != nil {
		return 0, err
	}
	if out.ContentLength == nil {
		return 0, nil
	}
	return *out.ContentLength, nil
}

// URL returns a public URL (if PublicBaseURL is configured without ttl) or a presigned GET URL.
func (s *Store) URL(ctx context.Context, p string, ttl ...time.Duration) (string, error) {
	key := s.objectKey(p)
	if len(ttl) == 0 && s.publicBaseURL != "" {
		return s.publicBaseURL + "/" + key, nil
	}
	expiry := 15 * time.Minute
	if len(ttl) > 0 && ttl[0] > 0 {
		expiry = ttl[0]
	}
	req, err := s.presigner.PresignGetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, awss3.WithPresignExpires(expiry))
	if err != nil {
		return "", err
	}
	return req.URL, nil
}
