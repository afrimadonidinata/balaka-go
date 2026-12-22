package web

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// A network error during commit may mean the reference was saved.
// Leave the object for offline reconciliation in that case.
func definiteRollback(err error) bool {
	var pg *pgconn.PgError
	return err == nil || errors.As(err, &pg) || errors.Is(err, pgx.ErrTxCommitRollback)
}
func (s *Server) removeUpload(ctx context.Context, name string) {
	if s.cfg.Store.Delete(context.WithoutCancel(ctx), name) != nil {
		log.Print("object cleanup failed; reconcile uploads offline")
	}
}
func (s *Server) storageError(w http.ResponseWriter, err error) {
	if errors.Is(err, fs.ErrNotExist) {
		s.fail(w, 404)
		return
	}
	s.fail(w, 503)
}
