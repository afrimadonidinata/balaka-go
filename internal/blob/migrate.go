package blob

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Inventory includes soft-deleted documents so that restore remains possible.
func Inventory(ctx context.Context, db *pgxpool.Pool) (map[string]string, error) {
	rows, err := db.Query(ctx, `SELECT company_logo_path,'' FROM company_config WHERE nullif(company_logo_path,'') IS NOT NULL
 UNION ALL SELECT storage_path,coalesce(checksum_sha256,'') FROM documents`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs := map[string]string{}
	for rows.Next() {
		var name, sum string
		if err := rows.Scan(&name, &sum); err != nil {
			return nil, err
		}
		if prior, ok := refs[name]; ok && prior != sum {
			return nil, errors.New("inconsistent storage references")
		}
		refs[name] = sum
	}
	return refs, rows.Err()
}

type Report struct {
	References, Pending, Copied, Verified, Missing, Corrupt, Conflicts, SourceOrphans, TargetOrphans int
}

func (s *Store) orphans(ctx context.Context, refs map[string]string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	names, e := s.list(ctx, s.prefix)
	if e != nil {
		return 0, e
	}
	n := 0
	for _, k := range names {
		name := strings.TrimPrefix(k, s.prefix)
		if _, ok := refs[name]; !ok && validName.MatchString(name) {
			n++
		}
	}
	return n, nil
}

// Migrate is offline and never removes or replaces an object. Each retry
// independently verifies existing ciphertext, including completed copies.
func Migrate(ctx context.Context, mode, key string, src, dst *Store, refs map[string]string) (Report, error) {
	r := Report{References: len(refs)}
	if src == nil || dst == nil || mode != "plan" && mode != "copy" && mode != "verify" || security.ValidateEncryptionKey(key) != nil {
		return r, errors.New("invalid migration settings")
	}
	var err error
	if r.SourceOrphans, err = src.orphans(ctx, refs); err != nil {
		return r, err
	}
	if r.TargetOrphans, err = dst.orphans(ctx, refs); err != nil {
		return r, err
	}
	for name, sum := range refs {
		if !validName.MatchString(name) {
			r.Corrupt++
			continue
		}
		data, e := src.Read(ctx, name)
		if errors.Is(e, fs.ErrNotExist) {
			r.Missing++
			continue
		}
		if e != nil {
			return r, e
		}
		plain, e := security.DecryptFile(key, data)
		if e != nil || sum != "" && fmt.Sprintf("%x", sha256.Sum256(plain)) != sum {
			r.Corrupt++
			continue
		}
		found, e := dst.Read(ctx, name)
		if errors.Is(e, fs.ErrNotExist) {
			if mode != "copy" {
				r.Pending++
				continue
			}
			if e = dst.Create(ctx, name, data); e != nil {
				return r, e
			}
			r.Copied++
			found, e = dst.Read(ctx, name)
		}
		if e != nil {
			return r, e
		}
		if len(found) != len(data) || sha256.Sum256(data) != sha256.Sum256(found) {
			r.Conflicts++
			continue
		}
		r.Verified++
	}
	if r.Missing+r.Corrupt+r.Conflicts > 0 || mode != "plan" && r.Verified != r.References {
		return r, errors.New("storage verification failed")
	}
	return r, nil
}
