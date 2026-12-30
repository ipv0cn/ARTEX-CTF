// V2A2: package-level per-task cleanup scanner. The pclntab lists
// scanPerTaskCleanup as a package function (0x10c1400); the (*Server) method
// of the same name is a separate reconstruction used by the HTTP handlers.
package server

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// scanPerTaskCleanup scans the data/tasks and data/traffic-tasks roots and
// returns one cleanup target per task plus one for its captured traffic. The
// alive-task maps provide the label/hint (task name, status, first asset).
func scanPerTaskCleanup(tasksRoot, trafficRoot string, metas map[int64]taskMeta, assets map[int64]string) []cleanupTarget {
	ids := make(map[int64]bool, len(metas))
	for id := range metas {
		ids[id] = true
	}
	for _, root := range []string{tasksRoot, trafficRoot} {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			id, perr := strconv.ParseInt(e.Name(), 10, 64)
			if perr != nil || id <= 0 {
				continue
			}
			ids[id] = true
		}
	}
	sorted := make([]int64, 0, len(ids))
	for id := range ids {
		sorted = append(sorted, id)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })

	var out []cleanupTarget
	for _, id := range sorted {
		meta := metas[id]
		label := fmt.Sprintf("任务 #%d", id)
		if meta.Name != "" {
			rn := []rune(meta.Name)
			if len(rn) > 18 {
				meta.Name = string(rn[:18]) + "…"
			}
			label += " " + meta.Name
		}
		status := meta.Status
		if status == "" {
			status = "unknown"
		}
		baseHint := "状态 " + status
		if target := strings.TrimSpace(assets[id]); target != "" {
			baseHint += " · 目标 " + target
		}
		idText := strconv.FormatInt(id, 10)
		build := func(key, dir string) {
			info, err := os.Stat(dir)
			if err != nil || !info.IsDir() {
				return
			}
			t := cleanupTarget{entry: cleanupEntry{Key: key, Label: label, Hint: baseHint}}
			entries, err := os.ReadDir(dir)
			if err != nil {
				return
			}
			for _, e := range entries {
				p := filepath.Join(dir, e.Name())
				sz := pathSize(p)
				kind := "file"
				if e.IsDir() {
					kind = "dir"
				}
				t.paths = append(t.paths, p)
				t.sizes = append(t.sizes, sz)
				t.entry.Bytes += sz
				t.entry.Count++
				t.entry.Children = append(t.entry.Children, cleanupChild{
					Key:   "path:" + p,
					Name:  e.Name(),
					Bytes: sz,
					Kind:  kind,
				})
				if len(t.entry.Sample) < 5 {
					t.entry.Sample = append(t.entry.Sample, e.Name())
				}
			}
			if t.entry.Count == 0 {
				return
			}
			if t.entry.Bytes >= 10<<20 {
				t.entry.Hint = fmt.Sprintf("%s · 目录共 %s，其中大于 10 MB 的 %s 可清", baseHint, fmtSizeMB(t.entry.Bytes), fmtSizeMB(t.entry.Bytes))
			} else {
				t.entry.Hint = baseHint + " · 展开后每类都标注了删除影响"
			}
			out = append(out, t)
		}
		build("task_cleanup:"+idText, filepath.Join(tasksRoot, idText))
		build("task_cleanup:"+idText+":traffic", filepath.Join(trafficRoot, idText))
	}
	return out
}
