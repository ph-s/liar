package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// OnErrorField is the name of the hidden router field that shapes liar's own
// answer to a client's mistake. Its value is a function from the error to
// { body, headers }.
const OnErrorField = "onError"

type onErrorResult struct {
	Type   string          `json:"type"`
	Result json.RawMessage `json:"result"`
}

// OnError calls the router's hidden `onError::` field with input and returns
// the manifested result. The input is liar's error as the router sees it.
// defined is false, and nothing else is set, if the router declares no such
// field or declares it null. A field that is not a function is an error. So is
// anything that the function raises.
//
// Like a route, it reads the VM's clock and is bounded by ctx. A stopped
// evaluation returns the context's own error. OnError does not give the
// function the store, because its input is the error and not a request. If
// trace is set, it receives the std.trace output.
func (v *VM) OnError(ctx context.Context, input any, trace io.Writer) (raw json.RawMessage, defined bool, err error) {
	if trace != nil {
		v.vm.SetTraceOut(trace)
		defer v.vm.SetTraceOut(os.Stderr)
	}
	// The input is JSON, which is also valid Jsonnet. It is small, so it is
	// spliced into the snippet. It is not handed over through a native, as a
	// route's request is.
	in, err := json.Marshal(input)
	if err != nil {
		return nil, false, &InternalError{Err: fmt.Errorf("encoding the onError:: input: %w", err)}
	}
	snippet := fmt.Sprintf(`
local onError = (%s);
{
  type: std.type(onError),
  result: if std.isFunction(onError) then onError(%s) else null,
}
`, v.hiddenField(OnErrorField, "null"), in)

	var result onErrorResult
	if err := v.evalSnippet(ctx, "<liar:onError>", snippet, "onError:: result", &result); err != nil {
		return nil, true, err
	}
	switch result.Type {
	case "null":
		return nil, false, nil
	case "function":
		return result.Result, true, nil
	default:
		return nil, true, fmt.Errorf("the hidden `onError::` field must be a function of liar's error, got %s", result.Type)
	}
}
