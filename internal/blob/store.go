// Package blob stores immutable encrypted Balaka uploads.
package blob

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
)

const maxSize = security.MaxLogo + 64

var validName = regexp.MustCompile(`^(logo|proof)-[A-Z2-7]{26}\.enc$`)
var validPart = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

type Config struct {
	Driver, Dir, Bucket, Prefix, Region, Endpoint, Access, Secret, Token, PathStyle string
}

func FromEnv(prefix string) Config {
	get := func(name string) string { return os.Getenv(prefix + "STORAGE_" + name) }
	return Config{Driver: get("DRIVER"), Dir: os.Getenv(prefix + "UPLOAD_DIR"), Bucket: get("BUCKET"), Prefix: get("PREFIX"), Region: get("REGION"), Endpoint: get("ENDPOINT"), Access: get("ACCESS_KEY"), Secret: get("SECRET_KEY"), Token: get("SESSION_TOKEN"), PathStyle: get("PATH_STYLE")}
}

type backend interface {
	get(context.Context, string) (io.ReadCloser, error)
	put(context.Context, string, []byte) error
	remove(context.Context, string) error
	size(context.Context, string) (int64, error)
	list(context.Context, string) ([]string, error)
	Close() error
}
type Store struct {
	backend
	prefix string
}

func Local(dir string) *Store {
	if dir == "" {
		return nil
	}
	return &Store{backend: local(dir)}
}

func Open(ctx context.Context, c Config) (*Store, error) {
	if c.Driver == "" || c.Driver == "local" {
		if c.Bucket != "" || c.Endpoint != "" || c.Access != "" || c.Secret != "" || c.Token != "" {
			return nil, errors.New("remote settings require a remote storage driver")
		}
		return Local(c.Dir), nil
	}
	if !validPart.MatchString(c.Bucket) {
		return nil, errors.New("invalid storage bucket")
	}
	if c.Prefix != "" {
		for _, part := range strings.Split(c.Prefix, "/") {
			if !validPart.MatchString(part) {
				return nil, errors.New("invalid storage prefix")
			}
		}
		c.Prefix += "/"
	}
	var b backend
	var err error
	switch c.Driver {
	case "s3":
		if c.Region == "" || (c.Access == "") != (c.Secret == "") || c.Token != "" && c.Access == "" || c.PathStyle != "" && c.PathStyle != "true" && c.PathStyle != "false" {
			return nil, errors.New("invalid S3 configuration")
		}
		if c.Endpoint != "" {
			u, e := url.Parse(c.Endpoint)
			if e != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(c.Endpoint, "?#") || u.Scheme != "https" && !(u.Scheme == "http" && u.Hostname() == "127.0.0.1") {
				return nil, errors.New("invalid S3 endpoint")
			}
		}
		b, err = openS3(ctx, c)
	case "gcs":
		if c.Endpoint != "" || c.Secret != "" || c.Access != "" || c.Token != "" {
			return nil, errors.New("GCS requires application default credentials")
		}
		b, err = openGCS(ctx, c)
	default:
		return nil, errors.New("unknown storage driver")
	}
	if err != nil {
		return nil, errors.New("cannot configure object storage")
	}
	return &Store{backend: b, prefix: c.Prefix}, nil
}

func (s *Store) Read(ctx context.Context, name string) ([]byte, error) {
	if s == nil || !validName.MatchString(name) {
		return nil, fs.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	r, err := s.get(ctx, s.prefix+name)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, maxSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSize {
		return nil, fs.ErrInvalid
	}
	return data, nil
}
func (s *Store) Create(ctx context.Context, name string, data []byte) error {
	if s == nil || !validName.MatchString(name) || len(data) > maxSize || len(data) == 0 {
		return fs.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return s.put(ctx, s.prefix+name, data)
}
func (s *Store) Delete(ctx context.Context, name string) error {
	if s == nil || !validName.MatchString(name) {
		return fs.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err := s.remove(ctx, s.prefix+name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
func (s *Store) Size(ctx context.Context, name string) (int64, error) {
	if s == nil || !validName.MatchString(name) {
		return 0, fs.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return s.size(ctx, s.prefix+name)
}
