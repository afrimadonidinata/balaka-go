package blob

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"time"

	"cloud.google.com/go/storage"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/iterator"
)

type gcsStore struct {
	client *storage.Client
	bucket *storage.BucketHandle
}

func openGCS(ctx context.Context, c Config) (backend, error) {
	client, e := storage.NewClient(ctx)
	if e != nil {
		return nil, e
	}
	client.SetRetry(storage.WithMaxAttempts(3))
	return &gcsStore{client, client.Bucket(c.Bucket)}, nil
}
func (g *gcsStore) Close() error { return g.client.Close() }
func gcsError(e error) error {
	if errors.Is(e, storage.ErrObjectNotExist) {
		return fs.ErrNotExist
	}
	var api *googleapi.Error
	if errors.As(e, &api) {
		switch api.Code {
		case 412:
			return fs.ErrExist
		case 403:
			return fs.ErrPermission
		}
	}
	return e
}
func (g *gcsStore) get(ctx context.Context, k string) (io.ReadCloser, error) {
	r, e := g.bucket.Object(k).NewReader(ctx)
	if e != nil {
		return nil, gcsError(e)
	}
	return r, nil
}
func (g *gcsStore) put(ctx context.Context, k string, data []byte) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	w := g.bucket.Object(k).If(storage.Conditions{DoesNotExist: true}).NewWriter(ctx)
	w.ContentType = "application/octet-stream"
	w.ChunkSize = 512 * 1024
	w.ChunkRetryDeadline = 10 * time.Second
	if _, e := w.Write(data); e != nil {
		cancel()
		_ = w.Close()
		return gcsError(e)
	}
	return gcsError(w.Close())
}
func (g *gcsStore) size(ctx context.Context, k string) (int64, error) {
	a, e := g.bucket.Object(k).Attrs(ctx)
	if e != nil {
		return 0, gcsError(e)
	}
	return a.Size, nil
}
func (g *gcsStore) remove(ctx context.Context, k string) error {
	return gcsError(g.bucket.Object(k).Delete(ctx))
}
func (g *gcsStore) list(ctx context.Context, prefix string) ([]string, error) {
	it := g.bucket.Objects(ctx, &storage.Query{Prefix: prefix})
	var names []string
	for {
		a, e := it.Next()
		if errors.Is(e, iterator.Done) {
			return names, nil
		}
		if e != nil {
			return nil, e
		}
		names = append(names, a.Name)
	}
}
