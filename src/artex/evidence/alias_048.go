// 0.4.8 pclntab flattened names for the evidence Store method wrappers.
package evidence

import (
	"context"

	"github.com/Autumn-27/artex/db"
)

// Bind1 is the flattened pclntab name of Store.Bind.
func (s *Store) Bind1(ctx context.Context, findingID int64, refs []db.TrafficRef) (*db.FindingTraffic, error) {
	return s.Bind(ctx, findingID, refs)
}

// WithBinding1 is the flattened pclntab name of Store.WithBinding.
func (s *Store) WithBinding1(ctx context.Context, findingID, bindingID int64, fn func(db.FindingTrafficBinding) error) error {
	return s.WithBinding(ctx, findingID, bindingID, fn)
}
