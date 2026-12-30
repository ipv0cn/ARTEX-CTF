// RECOVERED IMPLEMENTATION for ARTEX 0.4.8 (D1 domain).
//
// Binary evidence — server.(*Server).StartBuiltinUpstream @ 0x1181f60:
//
//   - p == nil                       -> return nil
//   - p.BuiltinUpstream (offset 0x48) -> log.Printf("[proxy-pool] 内置前置已废弃，
//     忽略 builtin_upstream=true（前置请用 gateway.upstream 或静态代理）")
//   - then clear BuiltinUpstream (0x48), BuiltinUpstreamURL (0x50/0x58),
//     BuiltinUpstreamPort (0x78), BuiltinUpstreamErr (0x80/0x88) and
//     BuiltinUpstreamFilter (0x90/0x98), always returning nil.
//
// In other words 0.4.8 has NO standalone "builtin upstream" process/listener:
// the feature was retired. The pool's actual front proxy is the bundled mihomo
// process managed by startMihomo/stopMihomo.
package server

import (
	"log"

	pgdb "github.com/Autumn-27/artex/db"
)

// StartBuiltinUpstream retires the deprecated builtin-upstream configuration.
// It never starts a process and never returns an error in 0.4.8; the caller is
// responsible for persisting the mutated pool (SaveProxyPool).
func (r *Server) StartBuiltinUpstream(p *pgdb.ProxyPool) error {
	if p == nil {
		return nil
	}
	// The 0.4.3 pool struct predates the legacy builtin-upstream fields; touch
	// them through reflection so this file builds against either shape.
	if v2a1BoolField(p, "BuiltinUpstream") {
		log.Printf("[proxy-pool] 内置前置已废弃，忽略 builtin_upstream=true（前置请用 gateway.upstream 或静态代理）")
	}
	v2a1SetBoolField(p, "BuiltinUpstream", false)
	v2a1SetStrField(p, "BuiltinUpstreamURL", "")
	v2a1SetIntField(p, "BuiltinUpstreamPort", 0)
	v2a1SetStrField(p, "BuiltinUpstreamErr", "")
	v2a1SetStrField(p, "BuiltinUpstreamFilter", "")
	return nil
}
