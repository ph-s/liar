package loader

import (
	"strings"
	"testing"
	"time"

	"github.com/ph-s/liar/internal/eval"
)

// TestOnErrorLoadWarnings checks that a load calls onError:: once for each
// marker that it shapes. A failure, or an answer that is not { body, headers },
// is a warning and never a load error. liar answers with its own body when the
// function fails.
func TestOnErrorLoadWarnings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		router      string
		wantDefined bool
		// limit bounds the load and each onError:: sample alike. It is 0 except
		// where a sample must be stopped, because a short limit elsewhere would
		// also fail a load that -race slows.
		limit time.Duration
		// want holds a substring of each warning, in order.
		want []string
	}{
		{"on-error.jsonnet", true, 0, nil},
		{"on-error-absent.jsonnet", false, 0, nil},
		{"valid.jsonnet", false, 0, nil},
		{"on-error-raises.jsonnet", true, 0, []string{
			"raised an error for a sample bad-request error, so liar answers one with its own body:\nRUNTIME ERROR: no shape for bad-request",
			"sample not-found error", "sample method-not-allowed error", "sample too-large error",
		}},
		{"on-error-wrong-shape.jsonnet", true, 0, []string{
			"for a sample bad-request error, onError:: must return { body, headers }; liar's own answer has no code, message",
			"sample not-found error", "sample method-not-allowed error", "sample too-large error",
		}},
		{"on-error-not-function.jsonnet", true, 0, []string{
			"the hidden `onError::` field must be a function of liar's error, got object, so liar answers with its own body",
		}},
		{"on-error-forever.jsonnet", true, time.Second, []string{
			"the router's onError:: did not finish within 1s for a sample bad-request error and was stopped",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.router, func(t *testing.T) {
			t.Parallel()
			vm, err := eval.New(eval.Options{RouterPath: testdataDir + tt.router})
			if err != nil {
				t.Fatal(err)
			}
			table, defined, err := routeTable(vm, tt.limit)
			if err != nil {
				t.Fatalf("routeTable: %v", err)
			}
			if defined != tt.wantDefined {
				t.Errorf("defined = %v, want %v", defined, tt.wantDefined)
			}
			warnings := table.Warnings()
			if len(warnings) != len(tt.want) {
				t.Fatalf("warnings = %q, want %d", warnings, len(tt.want))
			}
			for i, want := range tt.want {
				if !strings.Contains(warnings[i], want) {
					t.Errorf("warning %d = %q, want it to contain %q", i, warnings[i], want)
				}
			}
		})
	}
}

func TestOnErrorWrittenWithOneColon(t *testing.T) {
	t.Parallel()
	vm, err := eval.New(eval.Options{RouterPath: testdataDir + "on-error-visible.jsonnet"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RouteTable(vm, 0); err == nil || !strings.Contains(err.Error(), "is a hidden field, written `onError::`") {
		t.Fatalf("RouteTable = %v, want the hint that onError is a hidden field", err)
	}
}

// TestOnErrorAnswer checks the one rule that decides what a load accepts from
// onError:: and what the server serves.
func TestOnErrorAnswer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		raw     string
		wantErr string
	}{
		{`{"body": {"code": "x"}}`, ""},
		{`{"body": null, "headers": {"X-A": "b"}}`, ""},
		{`{"status": 200, "body": "x"}`, ""},
		{`"x"`, "must return an object { body, headers }, got string"},
		{`null`, "must return an object { body, headers }, got null"},
		{`{"headers": {}}`, "returned no body"},
		{`{"body": 1, "delay": 5, "store": {}}`, "liar's own answer has no delay, store"},
	}
	for _, tt := range tests {
		_, _, err := OnErrorAnswer([]byte(tt.raw))
		if (err == nil) != (tt.wantErr == "") || err != nil && !strings.Contains(err.Error(), tt.wantErr) {
			t.Errorf("OnErrorAnswer(%s) = %v, want %q", tt.raw, err, tt.wantErr)
		}
	}
}
