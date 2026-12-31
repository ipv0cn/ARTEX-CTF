package server

import (
	"context"
	"log"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Autumn-27/norma/llm"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/intercept"
	"github.com/Autumn-27/artex/llmrec"
)

// Target bans (traffic/target_ban.go) were removed with the noise/throttle
// tier. The engine still asks whether intents wait for a banned host; with no
// ban tracker the answer is always no.
const banFrontier = 200

type banHold struct{}

func (e *Engine) banHold(t *Task) *banHold { return nil }

func (e *Engine) intentHeld(h *banHold, in *db.Node) bool { return false }

func (e *Engine) banHoldsPlanning(t *Task) bool { return false }

func hostPort(s string) (string, int) {
	h, p, err := net.SplitHostPort(s)
	if err != nil {
		return strings.Trim(strings.ToLower(s), "[]"), 0
	}
	n, _ := strconv.Atoi(p)
	return strings.ToLower(h), n
}

// taskHosts is what the goal and the scope of a task say about its hosts.
type taskHosts struct {
	targets []intercept.Target // named in the goal, and the exact hosts of the scope
	scope   []db.TaskScope     // declared rows that cover hosts
	unread  bool               // the scope could not be read
}

// bareHosts returns the host names that text writes without a scheme. Names after a
// slash or an at sign, and file names, are left out.
func bareHosts(text string) []string {
	var out []string
	for i := 0; i < len(text); {
		if !isHostByte(text[i]) {
			i++
			continue
		}
		start := i
		for i < len(text) && isHostByte(text[i]) {
			i++
		}
		if start > 0 && strings.IndexByte("/@", text[start-1]) >= 0 {
			continue
		}
		name := strings.ToLower(strings.Trim(text[start:i], ".-"))
		if tail := name[strings.LastIndexByte(name, '.')+1:]; tail != name && bareTLDRe.MatchString(tail) && !bareFileRe.MatchString(tail) {
			out = append(out, name)
		}
	}
	return out
}

var (
	bareTLDRe  = regexp.MustCompile(`^(?:[a-z]{2,}|xn--[a-z0-9-]+)$`)
	bareFileRe = regexp.MustCompile(`^(?:php\d?|html?|js|json|txt|xml|aspx?|jspx?|css|ya?ml|ini|conf|log|bak|sql|csv|pdf|git|env|jar|war|exe)$`)
)

func (e *Engine) taskHosts(t *Task) taskHosts {
	th := taskHosts{}
	for _, tg := range commandTargets(t.Goal) {
		if tg.Kind != intercept.TargetCIDR {
			th.targets = append(th.targets, tg)
		}
	}
	for _, name := range bareHosts(t.Goal) {
		th.targets = append(th.targets, intercept.Target{Host: name})
	}
	id, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil || e.m == nil || e.m.assets == nil {
		return th
	}
	rows, err := e.m.assets.ListTaskScope(id)
	if err != nil {
		log.Printf("[target-health] task %s: read scope: %v", t.ID, err)
		th.unread = true
	}
	th.addScope(rows)
	return th
}

// addScope adds the scope rows: the declared ones first, since an exact row that ARTEX
// added for an asset counts only when they cover it.
func (th *taskHosts) addScope(rows []db.TaskScope) {
	for _, r := range rows {
		if r.Source != "auto" && (r.Domain != "" || r.Net != "") {
			th.scope = append(th.scope, r)
		}
	}
	for _, r := range rows {
		host := ""
		switch r.Kind {
		case "subdomain", "exact_host":
			host = strings.ToLower(r.Domain)
		case "ip":
			if p, err := netip.ParsePrefix(r.Net); err == nil && p.IsSingleIP() {
				host = p.Addr().Unmap().String()
			}
		}
		if host != "" && th.inScope(host) {
			th.targets = append(th.targets, intercept.Target{Host: host})
		}
	}
}

func (th *taskHosts) inScope(host string) bool {
	addr, addrErr := netip.ParseAddr(host)
	for _, r := range th.scope {
		if r.Net != "" {
			if p, err := netip.ParsePrefix(r.Net); err == nil && addrErr == nil && p.Contains(addr.Unmap()) {
				return true
			}
			continue
		}
		if d := strings.ToLower(r.Domain); host == d || r.Kind == "root_domain" && strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// inPlay reports whether a host the task contacted is one of its targets, and not a
// third party such as a package mirror. Without any declared target every host is.
func (th *taskHosts) inPlay(host string) bool {
	name, _ := hostPort(host)
	return len(th.targets) == 0 && len(th.scope) == 0 || th.names(name) || th.inScope(name)
}

func (th *taskHosts) names(host string) bool {
	return slices.ContainsFunc(th.targets, func(tg intercept.Target) bool { return tg.Host == host })
}

// intentTargets returns the hosts an intent is about: its assets, else the URLs and
// addresses of its summary, else the host names in it that keep accepts.
func (e *Engine) intentTargets(in *db.Node, keep func(name string) bool) []intercept.Target {
	var out []intercept.Target
	_, surfaces := e.intentFrontierTargets(in)
	for _, s := range surfaces {
		if strings.Contains(s, "://") {
			out = append(out, commandTargets(s)...)
		} else {
			name, port := hostPort(s)
			out = append(out, intercept.Target{Host: name, Port: port})
		}
	}
	if len(out) > 0 {
		return out
	}
	summary := intentSummaryOf(in)
	if out = commandTargets(summary); len(out) > 0 {
		return out
	}
	for _, name := range bareHosts(summary) {
		if keep(name) {
			out = append(out, intercept.Target{Host: name})
		}
	}
	return out
}

// hostBudget returns the meter of spend per host of a task.
func (e *Engine) hostBudget(taskID string) *agent.HostBudget {
	v, ok := e.hostBudgets.Load(taskID)
	if !ok {
		v, _ = e.hostBudgets.LoadOrStore(taskID, &agent.HostBudget{})
	}
	return v.(*agent.HostBudget)
}

// meterHosts meters a worker run for the spend per host, with or without a budget.
// done charges the run to the hosts it sent requests to, and wires late cost
// reconciliation from meter into the same host allocation. The cost is known only
// when the task has a cost budget.
func (e *Engine) meterHosts(ctx context.Context, taskID string, intentID int64, meter *agent.IntentMeter) (_ context.Context, done func(agent.WriteCounts)) {
	hb := e.hostBudget(taskID)
	hb.Start(intentID)
	run := agent.NewSpendMeter()
	ctx = llmrec.WithUsageSink(ctx, func(u llm.Usage) { run.Record(u) })
	return ctx, func(wrote agent.WriteCounts) {
		spent := run.Spent()
		if meter == nil {
			hb.Finish(intentID, spent, wrote)
			return
		}
		var (
			mu    sync.Mutex
			alloc *agent.HostAllocation
			late  int64
		)
		spent.CostMicros = meter.OnCostReconciled(func(costMicros int64) {
			mu.Lock()
			a := alloc
			if a == nil {
				late += costMicros
				mu.Unlock()
				return
			}
			mu.Unlock()
			hb.AddCostMicros(a, costMicros)
		})
		a := hb.FinishAllocation(intentID, spent, wrote)
		if a == nil {
			return
		}
		mu.Lock()
		alloc = a
		pending := late
		late = 0
		mu.Unlock()
		if pending > 0 {
			hb.AddCostMicros(a, pending)
		}
	}
}

// withHostSignals gives a planner round the budget pressure of the hosts.
func (e *Engine) withHostSignals(ctx context.Context, t *Task) context.Context {
	var s agent.HostSignals
	th := e.taskHosts(t)
	s.Pressure = e.hostBudget(t.ID).Pressure(th.inPlay)
	return agent.WithHostSignals(ctx, s)
}

// intentHighPressure reports whether every host in is about has high budget pressure.
func (e *Engine) intentHighPressure(in *db.Node, high []string) bool {
	if len(high) == 0 {
		return false
	}
	targets := e.intentTargets(in, func(string) bool { return true })
	return len(targets) > 0 && !slices.ContainsFunc(targets, func(tg intercept.Target) bool {
		return !slices.ContainsFunc(high, func(h string) bool {
			name, port := hostPort(h)
			return name == tg.Host && (tg.Port == 0 || tg.Port == port)
		})
	})
}
