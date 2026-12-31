package traffic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"golang.org/x/net/html"
)

const (
	maxChangedFields = 32
	maxDiffDepth     = 8
)

// ValueDelta records scalar/type/length changes between two 200 responses
// with the same skeleton. ChangedFields holds paths and change kinds only;
// no response value is included.
type ValueDelta struct {
	ChangedFields      []string
	Truncated          bool
	PreviousExchangeID string
}

// CompactOKValues compares two 200 response bodies and reports field paths
// whose scalar value, type or length changed. It handles JSON documents and
// HTML trees; paths and change kinds only are returned, never a raw value.
func CompactOKValues(prev, curr []byte, contentType string) ValueDelta {
	if bytes.Equal(prev, curr) {
		return ValueDelta{}
	}
	ct := strings.ToLower(strings.TrimSpace(contentType))
	trimmed := bytes.TrimSpace(curr)
	if strings.Contains(ct, "json") || (hasJSONPrefix(bytes.TrimSpace(prev)) && hasJSONPrefix(trimmed)) {
		if fields, truncated, ok := jsonValueDiff(prev, curr); ok {
			if len(fields) == 0 && truncated && !jsonValuesEqual(prev, curr) {
				fields = []string{"body:truncated_value"}
			}
			return ValueDelta{ChangedFields: fields, Truncated: truncated}
		}
	}
	if strings.Contains(ct, "html") || bytes.HasPrefix(bytes.ToLower(trimmed), []byte("<")) {
		if fields, truncated, ok := htmlValueDiff(prev, curr); ok {
			return ValueDelta{ChangedFields: fields, Truncated: truncated}
		}
	}
	if len(prev) != len(curr) {
		return ValueDelta{ChangedFields: []string{"body:length"}}
	}
	return ValueDelta{ChangedFields: []string{"body:value"}}
}

func hasJSONPrefix(b []byte) bool {
	return len(b) > 0 && (b[0] == '{' || b[0] == '[')
}

func decodeJSONValue(body []byte) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	return v, true
}

func jsonValuesEqual(prev, curr []byte) bool {
	a, okA := decodeJSONValue(prev)
	b, okB := decodeJSONValue(curr)
	return okA && okB && reflect.DeepEqual(a, b)
}

func jsonValueDiff(prev, curr []byte) ([]string, bool, bool) {
	a, okA := decodeJSONValue(prev)
	b, okB := decodeJSONValue(curr)
	if !okA || !okB {
		return nil, false, false
	}
	var out []string
	truncated := false
	var walk func(path string, left, right any, depth int)
	walk = func(path string, left, right any, depth int) {
		if len(out) >= maxChangedFields {
			truncated = true
			return
		}
		if depth > maxDiffDepth {
			truncated = true
			return
		}
		if left == nil || right == nil {
			if left != right {
				addChanged(&out, path+":type")
			}
			return
		}
		if lm, ok := left.(map[string]any); ok {
			rm, ok := right.(map[string]any)
			if !ok {
				addChanged(&out, path+":type")
				return
			}
			keys := make([]string, 0, len(lm)+len(rm))
			seen := map[string]bool{}
			for k := range lm {
				seen[k] = true
				keys = append(keys, k)
			}
			for k := range rm {
				if !seen[k] {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			for _, k := range keys {
				lv, lok := lm[k]
				rv, rok := rm[k]
				child := path + "." + displayKey(k)
				if !lok || !rok {
					addChanged(&out, child+":type")
					continue
				}
				walk(child, lv, rv, depth+1)
			}
			return
		}
		if la, ok := left.([]any); ok {
			ra, ok := right.([]any)
			if !ok {
				addChanged(&out, path+":type")
				return
			}
			if len(la) != len(ra) {
				addChanged(&out, path+":length")
			}
			limit := len(la)
			if len(ra) < limit {
				limit = len(ra)
			}
			if limit > 64 {
				limit = 64
				truncated = true
			}
			for i := 0; i < limit; i++ {
				walk(fmt.Sprintf("%s[%d]", path, i), la[i], ra[i], depth+1)
			}
			return
		}
		if ls, ok := left.(string); ok {
			rs, ok := right.(string)
			if !ok {
				addChanged(&out, path+":type")
				return
			}
			if len(ls) != len(rs) {
				addChanged(&out, path+":length")
			} else if ls != rs {
				addChanged(&out, path+":value")
			}
			return
		}
		if ln, ok := left.(json.Number); ok {
			rn, ok := right.(json.Number)
			if !ok {
				addChanged(&out, path+":type")
				return
			}
			if ln.String() != rn.String() {
				addChanged(&out, path+":value")
			}
			return
		}
		// bool and any other scalar types
		if fmt.Sprintf("%T:%v", left, left) != fmt.Sprintf("%T:%v", right, right) {
			addChanged(&out, path+":value")
		}
	}
	walk("$", a, b, 0)
	sort.Strings(out)
	return out, truncated, true
}

func displayKey(k string) string {
	k = strings.ToValidUTF8(k, "?")
	if len(k) > 64 {
		k = k[:64]
	}
	return k
}

func addChanged(out *[]string, field string) {
	if len(*out) >= maxChangedFields {
		return
	}
	field = strings.ToValidUTF8(field, "?")
	if len(field) > 160 {
		field = field[:160]
	}
	for _, existing := range *out {
		if existing == field {
			return
		}
	}
	*out = append(*out, field)
}

type htmlScalar struct {
	kind string
	text string
}

func htmlValueDiff(prev, curr []byte) ([]string, bool, bool) {
	a, errA := html.Parse(bytes.NewReader(prev))
	b, errB := html.Parse(bytes.NewReader(curr))
	if errA != nil || errB != nil {
		return nil, false, false
	}
	left := map[string]htmlScalar{}
	right := map[string]htmlScalar{}
	collectHTMLScalars(a, "", left)
	collectHTMLScalars(b, "", right)
	var out []string
	truncated := false
	seen := map[string]bool{}
	keys := make([]string, 0, len(left)+len(right))
	for k := range left {
		seen[k] = true
		keys = append(keys, k)
	}
	for k := range right {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		lv, lok := left[k]
		rv, rok := right[k]
		if !lok || !rok {
			addChanged(&out, k+":type")
			continue
		}
		if lv.kind != rv.kind {
			addChanged(&out, k+":type")
			continue
		}
		if len(lv.text) != len(rv.text) {
			addChanged(&out, k+":length")
		} else if lv.text != rv.text {
			addChanged(&out, k+":value")
		}
	}
	if len(out) >= maxChangedFields {
		truncated = true
	}
	return out, truncated, true
}

func collectHTMLScalars(n *html.Node, path string, out map[string]htmlScalar) {
	if n == nil {
		return
	}
	if n.Type == html.ElementNode {
		tag := strings.ToLower(n.Data)
		nodePath := tag
		if path != "" {
			nodePath = path + ">" + tag
		}
		collectHTMLNode(n, nodePath, out)
		return
	}
	walkHTMLChildren(n, path, out)
}

func collectHTMLNode(n *html.Node, nodePath string, out map[string]htmlScalar) {
	attrs := make([]string, 0, len(n.Attr))
	vals := map[string]string{}
	for _, a := range n.Attr {
		name := strings.ToLower(a.Key)
		attrs = append(attrs, name)
		vals[name] = a.Val
	}
	sort.Strings(attrs)
	for _, name := range attrs {
		out[nodePath+"/@"+name] = htmlScalar{kind: "attr", text: vals[name]}
	}
	walkHTMLChildren(n, nodePath, out)
}

func walkHTMLChildren(n *html.Node, nodePath string, out map[string]htmlScalar) {
	counts := map[string]int{}
	textIdx := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.ElementNode:
			tag := strings.ToLower(c.Data)
			idx := counts[tag]
			counts[tag]++
			child := fmt.Sprintf("%s[%d]", tag, idx)
			if nodePath != "" {
				child = nodePath + ">" + child
			}
			collectHTMLNode(c, child, out)
		case html.TextNode:
			text := strings.Join(strings.Fields(c.Data), " ")
			if text == "" {
				continue
			}
			key := fmt.Sprintf("text()[%d]", textIdx)
			if nodePath != "" {
				key = nodePath + "/" + key
			}
			textIdx++
			out[key] = htmlScalar{kind: "text", text: text}
		default:
			walkHTMLChildren(c, nodePath, out)
		}
	}
}
