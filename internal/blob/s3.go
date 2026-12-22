package blob

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

type s3Store struct {
	client *s3.Client
	bucket *string
}

func openS3(ctx context.Context, c Config) (backend, error) {
	opts := []func(*config.LoadOptions) error{config.WithRegion(c.Region), config.WithRetryMaxAttempts(3)}
	if c.Access != "" {
		opts = append(opts, config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(c.Access, c.Secret, c.Token)))
	}
	cfg, err := config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, err
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.UsePathStyle = c.PathStyle == "true"
		if c.Endpoint != "" {
			o.BaseEndpoint = aws.String(c.Endpoint)
		}
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	})
	return &s3Store{client, &c.Bucket}, nil
}
func (*s3Store) Close() error { return nil }
func s3Error(err error) error {
	var e smithy.APIError
	if errors.As(err, &e) {
		switch e.ErrorCode() {
		case "NoSuchKey", "NotFound":
			return fs.ErrNotExist
		case "PreconditionFailed":
			return fs.ErrExist
		case "AccessDenied":
			return fs.ErrPermission
		}
	}
	return err
}
func (s *s3Store) get(ctx context.Context, k string) (io.ReadCloser, error) {
	r, e := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: s.bucket, Key: &k})
	if e != nil {
		return nil, s3Error(e)
	}
	return r.Body, nil
}
func (s *s3Store) put(ctx context.Context, k string, data []byte) error {
	_, e := s.client.PutObject(ctx, &s3.PutObjectInput{Bucket: s.bucket, Key: &k, Body: bytes.NewReader(data), IfNoneMatch: aws.String("*"), ContentType: aws.String("application/octet-stream")})
	return s3Error(e)
}
func (s *s3Store) size(ctx context.Context, k string) (int64, error) {
	r, e := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: s.bucket, Key: &k})
	if e != nil {
		return 0, s3Error(e)
	}
	return aws.ToInt64(r.ContentLength), nil
}
func (s *s3Store) remove(ctx context.Context, k string) error {
	_, e := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: s.bucket, Key: &k})
	return s3Error(e)
}
func (s *s3Store) list(ctx context.Context, prefix string) ([]string, error) {
	p := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{Bucket: s.bucket, Prefix: &prefix})
	var names []string
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, o := range page.Contents {
			names = append(names, aws.ToString(o.Key))
		}
	}
	return names, nil
}
