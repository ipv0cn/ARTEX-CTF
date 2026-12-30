// Shared helpers for the V2A1 server restoration. Names are prefixed to keep
// them from colliding with helpers owned by other reconstruction domains.
package server

import (
	"fmt"
	"reflect"
	"strings"
)

// ---- attack-graph severity floor (db.FloorSeverity semantics) ----

func v2a1SeverityRank(sev string) int {
	switch strings.ToLower(strings.TrimSpace(sev)) {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	case "info":
		return 0
	}
	return 0
}

// v2a1FloorSeverity mirrors db.FloorSeverity: anything below medium is raised to
// medium so a finding never enters the attack graph as "info".
func v2a1FloorSeverity(sev string) string {
	if v2a1SeverityRank(sev) < v2a1SeverityRank("medium") {
		return "medium"
	}
	return sev
}

// ---- local upstream proxy probing (used by detect-upstream handlers) ----

// v2a1UpstreamPorts are the local proxy ports the UI auto-detects. Order is the
// preference order when latencies tie.
var v2a1UpstreamPorts = []int{
	7890, 7891, 7892, 7897, 7898, 7899,
	1080, 1081, 1087, 1088,
	10808, 10809,
	2080, 2081,
	20171, 20172,
	8080, 8888, 9090, 33210,
}

// v2a1ProbeUpstream reports reachability and RTT for an http proxy URL.
//
// 0.4.8's server.upstreamReachable delegates to probeProxyURL (a single GET of
// https://www.gstatic.com/generate_204 through the proxy), not to the egress
// probe chain. Using the egress probes here made detect-upstream miss working
// local clients whenever those public echoes were unreachable from the region.
func v2a1ProbeUpstream(raw string) (bool, int64) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false, 0
	}
	delay, ok := probeProxyURL(raw)
	return ok, delay
}

// ---- signature-tolerant calls into not-yet-restored cross-domain helpers ----

// v2a1AsError adapts a single return value that may be either an error or an
// opaque value (stub form) to an error.
func v2a1AsError(v any) error {
	if v == nil {
		return nil
	}
	err, _ := v.(error)
	return err
}

// v2a1CallError invokes fn and converts its value/recover-panic into an error.
func v2a1CallError(fn func() any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return v2a1AsError(fn())
}

// ---- reflection accessors for 0.4.8 fields that a 0.4.3 struct may not have ----

func v2a1Deref(v any) reflect.Value {
	rv := reflect.ValueOf(v)
	for rv.IsValid() && rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return reflect.Value{}
		}
		rv = rv.Elem()
	}
	if !rv.IsValid() || rv.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	return rv
}

func v2a1BoolPtrField(v any, name string) *bool {
	rv := v2a1Deref(v)
	if !rv.IsValid() {
		return nil
	}
	f := rv.FieldByName(name)
	if !f.IsValid() || f.Kind() != reflect.Ptr || f.IsNil() {
		return nil
	}
	if f.Elem().Kind() != reflect.Bool {
		return nil
	}
	b := f.Elem().Bool()
	return &b
}

func v2a1BoolMapField(v any, name string) map[string]bool {
	rv := v2a1Deref(v)
	if !rv.IsValid() {
		return nil
	}
	f := rv.FieldByName(name)
	if !f.IsValid() || f.Kind() != reflect.Map || f.IsNil() {
		return nil
	}
	if f.Type().Key().Kind() != reflect.String || f.Type().Elem().Kind() != reflect.Bool {
		return nil
	}
	return f.Interface().(map[string]bool)
}

func v2a1I64MapField(v any, name string) map[string]int64 {
	rv := v2a1Deref(v)
	if !rv.IsValid() {
		return nil
	}
	f := rv.FieldByName(name)
	if !f.IsValid() || f.Kind() != reflect.Map || f.IsNil() {
		return nil
	}
	if f.Type().Key().Kind() != reflect.String || f.Type().Elem().Kind() != reflect.Int64 {
		return nil
	}
	return f.Interface().(map[string]int64)
}

func v2a1BoolField(v any, name string) bool {
	rv := v2a1Deref(v)
	if !rv.IsValid() {
		return false
	}
	f := rv.FieldByName(name)
	if f.IsValid() && f.Kind() == reflect.Bool {
		return f.Bool()
	}
	return false
}

func v2a1SetBoolField(v any, name string, val bool) {
	rv := v2a1Deref(v)
	if !rv.IsValid() || !rv.CanAddr() {
		return
	}
	f := rv.FieldByName(name)
	if f.IsValid() && f.CanSet() && f.Kind() == reflect.Bool {
		f.SetBool(val)
	}
}

func v2a1SetStrField(v any, name, val string) {
	rv := v2a1Deref(v)
	if !rv.IsValid() || !rv.CanAddr() {
		return
	}
	f := rv.FieldByName(name)
	if f.IsValid() && f.CanSet() && f.Kind() == reflect.String {
		f.SetString(val)
	}
}

func v2a1SetIntField(v any, name string, val int) {
	rv := v2a1Deref(v)
	if !rv.IsValid() || !rv.CanAddr() {
		return
	}
	f := rv.FieldByName(name)
	if f.IsValid() && f.CanSet() && f.Kind() == reflect.Int {
		f.SetInt(int64(val))
	}
}

func v2a1SetI64Field(v any, name string, val int64) {
	rv := v2a1Deref(v)
	if !rv.IsValid() || !rv.CanAddr() {
		return
	}
	f := rv.FieldByName(name)
	if f.IsValid() && f.CanSet() && f.Kind() == reflect.Int64 {
		f.SetInt(val)
	}
}
