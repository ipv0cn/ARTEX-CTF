package agent

import (
	actool "github.com/Autumn-27/norma/tool"
)

// OperatorTool marks a custom tool of the operator. The deferred built-in tool
// withholding never hides an operator's own tool, including one that shares a
// built-in verifier's name; this wrapper is how it is recognised.
func OperatorTool(t actool.CoreTool) actool.CoreTool { return &operatorTool{CoreTool: t} }

type operatorTool struct{ actool.CoreTool }

// AcceptsRawInput forwards the wrapped tool's opt-out of the harness schema
// check; the embedded interface alone would hide it.
func (o *operatorTool) AcceptsRawInput() bool {
	r, ok := o.CoreTool.(interface{ AcceptsRawInput() bool })
	return ok && r.AcceptsRawInput()
}
