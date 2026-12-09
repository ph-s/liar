package loader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ph-s/liar/internal/eval"
	"github.com/ph-s/liar/internal/jsonkind"
)

// OnErrorSamples holds the errors that a load passes to the router's onError::.
// There is one sample for each marker that onError:: shapes. A sample has the
// fields that the server gives onError:: for a real error of that marker. A
// test in internal/server checks that the samples and the real errors have the
// same fields.
var OnErrorSamples = []map[string]any{
	{
		"marker": "bad-request", "status": 400, "method": "POST", "path": "/sample",
		"message": "request body is not valid JSON: invalid character 'x' looking for beginning of value",
	},
	{
		"marker": "not-found", "status": 404, "method": "GET", "path": "/sample",
		"message": "no route matches GET /sample", "nearest": []string{"/samples"},
	},
	{
		"marker": "method-not-allowed", "status": 405, "method": "DELETE", "path": "/sample",
		"message": "route /sample does not allow DELETE (allowed: GET, HEAD)", "allow": []string{"GET", "HEAD"},
	},
	{
		"marker": "too-large", "status": 413, "method": "POST", "path": "/sample",
		"message": "request body exceeds the 1048576-byte limit", "limit": 1048576,
	},
}

// OnErrorAnswer reads what the router's onError:: returned, which must be
// { body, headers? }. It ignores a status, because the status is liar's. It
// refuses any other envelope field instead of ignoring it, as an envelope
// refuses an unknown field. A delay or a write that silently did nothing is
// worse than an error. headers is nil if it is absent. The caller checks
// headers, as it checks the headers of a route.
func OnErrorAnswer(raw json.RawMessage) (body, headers json.RawMessage, err error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, nil, fmt.Errorf("onError:: must return an object { body, headers }, got %s", jsonkind.OfRaw(raw))
	}
	var others []string
	for k := range fields {
		if k != "body" && k != "headers" && k != "status" {
			others = append(others, k)
		}
	}
	if len(others) > 0 {
		slices.Sort(others)
		return nil, nil, fmt.Errorf("onError:: must return { body, headers }; liar's own answer has no %s", strings.Join(others, ", "))
	}
	body, ok := fields["body"]
	if !ok {
		return nil, nil, errors.New("onError:: must return { body, headers }, and returned no body")
	}
	return body, fields["headers"], nil
}

// onError calls vm's onError:: with each of OnErrorSamples. It returns whether
// the router declares onError::, and a warning for each failure. A function
// that fails a sample still answers the real errors that it does not fail, so
// it counts as defined.
func onError(vm *eval.VM, timeout time.Duration) (defined bool, warnings []string) {
	for _, sample := range OnErrorSamples {
		ctx, cancel := eval.WithTimeout(context.Background(), timeout)
		raw, defined, err := vm.OnError(ctx, sample, nil)
		cancel()
		if !defined {
			return false, nil
		}
		marker := sample["marker"]
		var jsonnetErr *eval.Error
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			// Stop here, because each remaining sample would wait as long again.
			return true, append(warnings, fmt.Sprintf("the router's onError:: did not finish within %s for a sample %s error and was stopped, so liar answers with its own body when it does not", timeout, marker))
		case errors.As(err, &jsonnetErr):
			// Put the trace on lines of its own so that it reaches the reader
			// verbatim.
			warnings = append(warnings, fmt.Sprintf("the router's onError:: raised an error for a sample %s error, so liar answers one with its own body:\n%s", marker, err))
		case err != nil:
			// Either onError:: is not a function, or liar itself failed. The
			// result is the same for every marker, so the warning is given once.
			return true, append(warnings, err.Error()+", so liar answers with its own body")
		default:
			if _, _, err := OnErrorAnswer(raw); err != nil {
				warnings = append(warnings, fmt.Sprintf("for a sample %s error, %s, so liar answers one with its own body", marker, err))
			}
		}
	}
	return true, warnings
}
