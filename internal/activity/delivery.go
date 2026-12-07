package activity

import (
	"context"

	"github.com/641-git641/Hero-Agent/internal/store"
)

// DeliveryActivities finalizes ledger entries after a workflow run.
type DeliveryActivities struct {
	Store store.DeliveryStore
}

// MarkDeliveryCompleted records that the delivery was fully processed. It is
// called for both successful and failed agent results: "completed" means the
// workflow reached a terminal state, not that the agent succeeded.
func (a *DeliveryActivities) MarkDeliveryCompleted(ctx context.Context, deliveryID string) error {
	if a.Store == nil || deliveryID == "" {
		return nil
	}
	return a.Store.MarkCompleted(ctx, deliveryID)
}
