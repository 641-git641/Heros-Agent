package task

import (
	"strings"
	"testing"
)

func TestIssueWorkflowID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		deliveryID string
		want       string
		wantErr    bool
	}{
		{
			name:       "uuid delivery",
			deliveryID: "72d3162e-cc78-11e3-81ab-4c9367dc0958",
			want:       "gh-issues-opened-72d3162e-cc78-11e3-81ab-4c9367dc0958",
		},
		{
			name:       "numeric delivery",
			deliveryID: "123456",
			want:       "gh-issues-opened-123456",
		},
		{
			name:       "empty delivery",
			deliveryID: "",
			wantErr:    true,
		},
		{
			name:       "path separators are rejected",
			deliveryID: "../../etc/passwd",
			wantErr:    true,
		},
		{
			name:       "whitespace is rejected",
			deliveryID: "72d3162e cc78",
			wantErr:    true,
		},
		{
			name:       "too long is rejected",
			deliveryID: strings.Repeat("a", 129),
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := IssueWorkflowID(tt.deliveryID)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("IssueWorkflowID(%q) = %q, want error", tt.deliveryID, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("IssueWorkflowID(%q) error = %v", tt.deliveryID, err)
			}
			if got != tt.want {
				t.Fatalf("IssueWorkflowID(%q) = %q, want %q", tt.deliveryID, got, tt.want)
			}
		})
	}
}

func TestIssueWorkflowIDIsStable(t *testing.T) {
	t.Parallel()

	const deliveryID = "72d3162e-cc78-11e3-81ab-4c9367dc0958"
	first, err := IssueWorkflowID(deliveryID)
	if err != nil {
		t.Fatalf("IssueWorkflowID() error = %v", err)
	}
	second, err := IssueWorkflowID(deliveryID)
	if err != nil {
		t.Fatalf("IssueWorkflowID() error = %v", err)
	}
	if first != second {
		t.Fatalf("delivery ID is not stable: %q != %q", first, second)
	}
}
