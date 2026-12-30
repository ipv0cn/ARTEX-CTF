// 0.4.8 config additions: the flattened DSN helper and allow_lan persistence.
package config

import (
	"encoding/json"
	"fmt"
	"os"
)

// DatabasebuildDSN is the flattened pclntab name of Database.buildDSN.
func DatabasebuildDSN(d Database) string { return d.buildDSN() }

// SaveAllowLAN rewrites config.json's allow_lan flag while preserving the other
// keys. A malformed existing file is left untouched and an error is returned.
func SaveAllowLAN(enabled bool) error {
	path := Path()
	m := map[string]json.RawMessage{}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &m); err != nil {
			return fmt.Errorf("config.json 解析失败，已放弃写入（避免覆盖原文件）: %w", err)
		}
	}
	raw, err := json.Marshal(enabled)
	if err != nil {
		return err
	}
	m["allow_lan"] = raw
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	return os.WriteFile(path, out, 0o600)
}
