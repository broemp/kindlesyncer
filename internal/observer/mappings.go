package observer

import (
	"context"
	"kindlesyncer/internal/config"
)

func (o *Observer) Mappings() []config.BookMapping {
	o.opMu.RLock()
	defer o.opMu.RUnlock()
	return append([]config.BookMapping{}, o.cfg.Books...)
}

// ReplaceMappings keeps the existing poller alive and blocks only this tenant.
// persist reports the rename commit point separately from directory fsync errors:
// after commit, memory must follow disk even when durability is uncertain.
func (o *Observer) ReplaceMappings(ctx context.Context, books []config.BookMapping, persist func([]config.BookMapping) (bool, error)) error {
	if e := config.ValidateMappings(books); e != nil {
		return e
	}
	o.opMu.Lock()
	defer o.opMu.Unlock()
	committed, e := persist(books)
	if !committed {
		if e == nil {
			return storageErr
		}
		return e
	}
	o.cfg.Books = append([]config.BookMapping{}, books...)
	// Persistence's rename is the commit point. Neither fsync uncertainty nor
	// pruning failure may put memory back on an obsolete mapping list. Books
	// also filters stored rows by the complete mapping, not just its display ID.
	if pruneErr := o.prune(ctx); pruneErr != nil && e == nil {
		return storageErr
	}
	return e
}
