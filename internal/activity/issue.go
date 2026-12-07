// Package activity contains the Temporal activity implementations of the
// control plane.
//
// Activities are the only place where non-deterministic work is allowed.
package activity

import (
	"context"
	"fmt"
	"time"

	"go.temporal.io/sdk/activity"

	"github.com/641-git641/Hero-Agent/internal/task"
)

// RecordIssue is the P0 placeholder activity: it validates the task input,
// logs it and returns a fixed result. It is deliberately side-effect free so
// the loop can be verified without accessing GitHub, a sandbox or storage.
func RecordIssue(ctx context.Context, in task.IssueOpened) (task.IssueResult, error) {
	logger := activity.GetLogger(ctx)
	logger.Info("recording opened issue",
		"repository", in.Repository,
		"issueNumber", in.IssueNumber,
		"deliveryId", in.DeliveryID,
	)

	if in.Repository == "" || in.IssueNumber <= 0 {
		return task.IssueResult{}, fmt.Errorf(
			"invalid issue task input: repository=%q issueNumber=%d",
			in.Repository, in.IssueNumber,
		)
	}

	return task.IssueResult{
		Status:      "recorded",
		Repository:  in.Repository,
		IssueNumber: in.IssueNumber,
		Summary:     fmt.Sprintf("Recorded issue %s#%d %q", in.Repository, in.IssueNumber, in.IssueTitle),
		RecordedAt:  time.Now().UTC().Format(time.RFC3339),
	}, nil
}
