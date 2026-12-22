package blob

import (
	"context"
	"crypto/rand"
	"io"
	"io/fs"
	"os"
)

type local string

func (local) Close() error { return nil }
func (l local) root(ctx context.Context) (*os.Root, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return os.OpenRoot(string(l))
}
func (l local) get(ctx context.Context, k string) (io.ReadCloser, error) {
	root, e := l.root(ctx)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	info, e := root.Lstat(k)
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	return root.Open(k)
}
func (l local) size(ctx context.Context, k string) (int64, error) {
	root, e := l.root(ctx)
	if e != nil {
		return 0, e
	}
	defer root.Close()
	info, e := root.Lstat(k)
	if e != nil {
		return 0, e
	}
	if !info.Mode().IsRegular() {
		return 0, fs.ErrInvalid
	}
	return info.Size(), nil
}
func (l local) put(ctx context.Context, k string, b []byte) error {
	root, e := l.root(ctx)
	if e != nil {
		return e
	}
	defer root.Close()
	tmp := ".upload-" + rand.Text()
	f, e := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer root.Remove(tmp)
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	return root.Link(tmp, k)
}
func (l local) remove(ctx context.Context, k string) error {
	root, e := l.root(ctx)
	if e != nil {
		return e
	}
	defer root.Close()
	return root.Remove(k)
}
func (l local) list(ctx context.Context, _ string) ([]string, error) {
	root, e := l.root(ctx)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	entries, e := fs.ReadDir(root.FS(), ".")
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names, e
}
