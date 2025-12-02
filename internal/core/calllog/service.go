package calllog

import "context"

type CallLogger interface {
    SaveCallStarted(ctx context.Context, call map[string]interface{}) error
    SaveCallEnded(ctx context.Context, call map[string]interface{}) error
    SaveCallAnalyzed(ctx context.Context, call map[string]interface{}) error
}