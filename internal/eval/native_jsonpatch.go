package eval

import (
	"github.com/google/go-jsonnet"
	"github.com/google/go-jsonnet/ast"

	"github.com/ph-s/liar/internal/jsonpatch"
)

// jsonpatchNative returns std.native('jsonpatch.attempt')(doc, patch). It
// applies an RFC 6902 patch to doc and returns { doc, error }. On success,
// error is null and doc is the result. On failure, doc is null and error says
// which operation failed and why.
//
// A patch that fails is what the client sent wrong. A route answers it with a
// 4xx of its own choosing. So the failure is a value to answer, not a Jsonnet
// error, which would be a 500.
func jsonpatchNative() *jsonnet.NativeFunction {
	return newNative("jsonpatch.attempt", ast.Identifiers{"doc", "patch"}, func(args []any) (any, error) {
		doc, err := jsonpatch.Apply(args[0], args[1])
		if err != nil {
			return map[string]any{"doc": nil, "error": err.Error()}, nil
		}
		return map[string]any{"doc": doc, "error": nil}, nil
	})
}
