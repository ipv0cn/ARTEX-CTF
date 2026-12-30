// RECOVERED IMPLEMENTATION for ARTEX 0.4.8 (D1 domain).
// Kill leftover tool/agent processes owned by a task directory.
package server

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// procInfo is the subset of /proc/<pid> needed to attribute a process to a dir.
type procInfo struct {
	pid  int
	ppid int
	dirs []string
}

func scanProcesses() []procInfo {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	out := make([]procInfo, 0, 256)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		base := filepath.Join("/proc", e.Name())
		info := procInfo{pid: pid}
		if b, err := os.ReadFile(filepath.Join(base, "stat")); err == nil {
			// pid (comm) state ppid ...
			s := string(b)
			if r := strings.LastIndex(s, ")"); r >= 0 && r+2 < len(s) {
				fields := strings.Fields(s[r+2:])
				if len(fields) > 1 {
					info.ppid, _ = strconv.Atoi(fields[1])
				}
			}
		}
		if cwd, err := os.Readlink(filepath.Join(base, "cwd")); err == nil {
			info.dirs = append(info.dirs, cwd)
		}
		if b, err := os.ReadFile(filepath.Join(base, "cmdline")); err == nil {
			for _, part := range strings.Split(string(b), "\x00") {
				if strings.HasPrefix(part, "/") {
					info.dirs = append(info.dirs, part)
				}
			}
		}
		if exe, err := os.Readlink(filepath.Join(base, "exe")); err == nil {
			info.dirs = append(info.dirs, exe)
		}
		out = append(out, info)
	}
	return out
}

// killTree kills pid and all of its descendants.
func v2a1KillTree(pid int, children map[int][]int, seen map[int]bool) {
	if seen[pid] {
		return
	}
	seen[pid] = true
	for _, child := range children[pid] {
		v2a1KillTree(child, children, seen)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
}

// killProcessesUnderDir finds every process whose cwd/cmdline/exe lives under
// dir (or whose cwd is a descendant) and kills its process tree. It returns the
// number of processes it signalled.
func killProcessesUnderDir(dir string) int {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return 0
	}
	clean := filepath.Clean(dir)
	procs := scanProcesses()
	children := make(map[int][]int, len(procs))
	self := os.Getpid()
	victims := make(map[int]bool)
	for _, p := range procs {
		children[p.ppid] = append(children[p.ppid], p.pid)
		if p.pid == self {
			continue
		}
		for _, d := range p.dirs {
			d = filepath.Clean(d)
			if d == clean || strings.HasPrefix(d, clean+string(os.PathSeparator)) {
				victims[p.pid] = true
				break
			}
		}
	}
	if len(victims) == 0 {
		return 0
	}
	seen := make(map[int]bool)
	count := 0
	for pid := range victims {
		if seen[pid] {
			continue
		}
		v2a1KillTree(pid, children, seen)
		count++
	}
	return count
}

// killTaskResidualsForEngine kills processes under one engine/task directory.
func killTaskResidualsForEngine(baseDir, taskID string) int {
	baseDir = strings.TrimSpace(baseDir)
	taskID = strings.TrimSpace(taskID)
	if baseDir == "" || taskID == "" {
		return 0
	}
	return killProcessesUnderDir(filepath.Join(baseDir, "tasks", taskID))
}

// killTaskResiduals kills tool processes left behind by the given task by
// matching task-id-bearing directories under the data root.
func (r *Server) killTaskResiduals(taskID string) int {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return 0
	}
	roots := []string{r.dataDir}
	if r.m != nil {
		roots = append(roots, r.m.dir)
	}
	total := 0
	seen := map[string]bool{}
	for _, root := range roots {
		if root == "" {
			continue
		}
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			name := d.Name()
			if strings.Contains(name, "task-"+taskID) || strings.Contains(name, "task_"+taskID) {
				clean := filepath.Clean(p)
				if !seen[clean] {
					seen[clean] = true
					total += killProcessesUnderDir(clean)
				}
			}
			return nil
		})
	}
	return total
}
