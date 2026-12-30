package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/egress"
)

// Use independent records for the tester (recorded responses), the defender
// (receiver logs) and the task (a PostgreSQL archive). All three clients send
// identical requests; the unrelated client's copied UA must stay a candidate.
//
// The offline Python checker this test used to shell out to is gone with the
// CTF slim-down; the correlations it certified are asserted directly here:
// every listed request id corroborates once at the receiver with the approved
// method, target and an exactly-delivered User-Agent; the independent client's
// exchange is recorded but corroborates nothing; and each task's archive
// manifest claims exactly its own native observation, with the receipt's
// origin, method, target and time window agreeing.
func TestNativeHTTPDefenderHandoff(t *testing.T) {
	skipWithoutDSN(t)
	dsn, _, err := db.DSN()
	if err != nil {
		t.Fatal(err)
	}
	pg, err := db.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.Close() })
	previous := egress.CurrentProfile()
	egress.SetProfile(egress.Profile{Name: "off"})
	t.Cleanup(func() { egress.SetProfile(previous) })

	s := newNativeReceiptTestServer(t)
	events := make(chan map[string]any, 3)
	var serial atomic.Uint32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := fmt.Sprintf("local-%d", serial.Add(1))
		events <- map[string]any{"source": "local-receiver", "origin": "http://" + r.Host,
			"time": time.Now().UTC(), "request_id": id, "method": r.Method, "target": r.URL.RequestURI(),
			"user_agent_values": r.Header.Values("User-Agent"), "action": "Block"}
		w.Header().Set("X-Request-ID", id)
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(target.Close)
	nextReceiverEvent := func() map[string]any {
		t.Helper()
		select {
		case event := <-events:
			return event
		default:
			t.Fatal("completed request is absent from the local receiver log")
			return nil
		}
	}
	const path = "/audit?item=%2F"
	spec := httpExec{URL: target.URL + path, UseRecordingProxy: true, Headers: map[string]string{"User-Agent": assessmentTestUA}}
	start := time.Now().UTC()
	tr := s.m.Traffic()
	seen := make(map[string]bool)
	wantTasks := make(map[string]string)
	claim := make(map[string]string)
	observed := make(map[string]nativeHTTPReceipt)
	var receiverRows []map[string]any
	for range 2 {
		task, err := pg.CreateTask("local handoff", "", nil, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = pg.DeleteTask(task.ID) })
		taskID := strconv.FormatInt(task.ID, 10)
		store := pg.Exploration(task.ExplorationID)
		ctx := nativeReceiptTestContext(taskID, func(a db.Activity) {
			if _, err := store.AppendActivity(a); err != nil {
				t.Error(err)
			}
		})
		runAssessmentHTTPTool(t, s, ctx, spec)
		receiverRows = append(receiverRows, nextReceiverEvent())
		rows, err := tr.Search("", 0, 10)
		if err != nil || len(rows) != len(seen)+1 {
			t.Fatalf("recorder has %d exchanges after send, error %v", len(rows), err)
		}
		for _, row := range rows {
			if seen[row.ID] {
				continue
			}
			seen[row.ID] = true
			_, response, err := tr.Get(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			id := recordedResponseID(t, response)
			wantTasks[id] = taskID
		}
		snapshot, err := pg.SnapshotTaskArchive(task.ID)
		if err != nil {
			t.Fatal(err)
		}
		for digest, receipt := range handoffNativeReceipts(t, snapshot, taskID) {
			if prev, taken := claim[digest]; taken {
				t.Fatalf("native observation %s claimed by task %s and %s", digest[:12], prev, taskID)
			}
			claim[digest] = taskID
			observed[digest] = receipt
		}
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, spec.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("User-Agent", assessmentTestUA)
	proxy, err := url.Parse(tr.PanelProxyURL())
	if err != nil {
		t.Fatal(err)
	}
	independent := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy)}, Timeout: 5 * time.Second}
	t.Cleanup(independent.CloseIdleConnections)
	resp, err := independent.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	independentEvent := nextReceiverEvent()
	receiverRows = append(receiverRows, independentEvent)
	independentID, _ := independentEvent["request_id"].(string)
	if independentID == "" {
		t.Fatalf("receiver event has no request id: %v", independentEvent)
	}
	waitUntil(t, "independent exchange in the recorder", func() bool {
		rows, err := tr.Search("", 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if !seen[row.ID] {
				seen[row.ID] = true
				_, response, err := tr.Get(row.ID)
				if err != nil {
					t.Fatal(err)
				}
				if id := recordedResponseID(t, response); id == independentID {
					return true
				}
			}
		}
		return false
	})

	// Receiver-side corroboration. Each approved request id appears exactly
	// once in the receiver log, with the approved method and target, and the
	// receiver preserved the single exact User-Agent field. The independent
	// client's exchange matches on the UA alone and stays a candidate.
	corroborated, candidates := 0, 0
	loggedIDs := make(map[string]bool)
	for _, event := range receiverRows {
		id, _ := event["request_id"].(string)
		if id == "" || loggedIDs[id] {
			t.Fatalf("receiver log row %v has a missing or duplicate request id", event)
		}
		loggedIDs[id] = true
		if event["source"] != "local-receiver" || event["origin"] != target.URL {
			t.Fatalf("receiver row %v contradicts the run record's source and origin", event)
		}
		values, _ := event["user_agent_values"].([]any)
		if len(values) != 1 || values[0] != assessmentTestUA {
			t.Fatalf("receiver row %v did not deliver exactly one required User-Agent", event)
		}
		if _, approved := wantTasks[id]; approved {
			if event["method"] != "GET" || event["target"] != path {
				t.Fatalf("receiver row %v contradicts the approved activity", event)
			}
			corroborated++
		} else {
			candidates++
		}
	}
	if len(receiverRows) != 3 || corroborated != 2 || candidates != 1 {
		t.Fatalf("handoff report: events %d, corroborated %d, candidates %d", len(receiverRows), corroborated, candidates)
	}
	if len(wantTasks) != 2 {
		t.Fatalf("recorder listed %d approved requests, want 2", len(wantTasks))
	}
	if _, approved := wantTasks[independentID]; approved {
		t.Fatalf("independent exchange %s was listed as an approved request", independentID)
	}

	// Task attribution: each approved id resolves to its own task's manifest
	// only, and the archived receipt corroborates the exchange's method,
	// target, origin and observation window. The independent exchange belongs
	// to no manifest.
	for id, taskID := range wantTasks {
		digest := receiptDigest(id)
		if claim[digest] != taskID {
			t.Fatalf("request id %s: manifest claims %q, recorder says task %q", id, claim[digest], taskID)
		}
		receipt := observed[digest]
		if receipt.Method != "GET" || receipt.TargetSHA256 != receiptDigest(path) ||
			receipt.Origin != target.URL || receipt.ObservedAt.Before(start) || receipt.ObservedAt.After(time.Now()) {
			t.Fatalf("archived receipt for %s contradicts the exchange: %+v", id, receipt)
		}
	}
	if len(claim) != 2 {
		t.Fatalf("task manifests hold %d native observations, want 2", len(claim))
	}
	if _, claimed := claim[receiptDigest(independentID)]; claimed {
		t.Fatalf("the independent exchange %s was claimed by a task manifest", independentID)
	}
}

// recordedResponseID reads the single public X-Request-ID from a recorded
// response's header block, the tester side of the handoff record.
func recordedResponseID(t *testing.T, response string) string {
	t.Helper()
	_, headerBlock, ok := strings.Cut(response, "\n")
	if !ok {
		t.Fatal("missing recorded response")
	}
	headers, err := textproto.NewReader(bufio.NewReader(strings.NewReader(headerBlock))).ReadMIMEHeader()
	if err != nil || len(headers.Values("X-Request-ID")) != 1 {
		t.Fatalf("missing public ID in recorded response: %v", err)
	}
	return headers.Get("X-Request-ID")
}

// handoffNativeReceipts extracts the task's native HTTP observations from a
// format-v3 archive manifest snapshot: successful native_http_response_id
// activities, keyed by the recorded request-ID digest.
func handoffNativeReceipts(t *testing.T, snapshot *db.TaskArchiveSnapshot, taskID string) map[string]nativeHTTPReceipt {
	t.Helper()
	if snapshot.FormatVersion != db.TaskArchiveFormatVersion || strconv.FormatInt(snapshot.TaskID, 10) != taskID {
		t.Fatalf("manifest format v%d task %d, want v%d task %s", snapshot.FormatVersion, snapshot.TaskID, db.TaskArchiveFormatVersion, taskID)
	}
	raw, ok := snapshot.Tables["activity"]
	if !ok {
		t.Fatalf("manifest has no activity table")
	}
	var rows []struct {
		Kind     string          `json:"kind"`
		Tool     string          `json:"tool"`
		IsError  bool            `json:"is_error"`
		Metadata json.RawMessage `json:"metadata"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("activity rows: %v", err)
	}
	out := make(map[string]nativeHTTPReceipt)
	for _, row := range rows {
		if row.Kind != "native_http_response_id" || row.IsError || row.Tool == "" {
			continue
		}
		var receipt nativeHTTPReceipt
		if err := json.Unmarshal(row.Metadata, &receipt); err != nil || receipt.RequestIDSHA256 == "" {
			t.Fatalf("native receipt row of task %s: %v (%s)", taskID, err, row.Metadata)
		}
		if _, dup := out[receipt.RequestIDSHA256]; dup {
			t.Fatalf("task %s recorded the same native observation twice", taskID)
		}
		out[receipt.RequestIDSHA256] = receipt
	}
	return out
}
