//go:build integration
// +build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// approvalWS is a workspace with an owner and a member, for exercising the
// approval replay against the real router.
type approvalWS struct {
	t           *testing.T
	ts          *TestServer
	ownerToken  string
	memberToken string
	memberID    uuid.UUID
	ws          uuid.UUID
	seq         int // per-case counter keeping unique names unique across cases
}

func newApprovalWS(t *testing.T) *approvalWS {
	t.Helper()
	ts := NewTestServer(t)
	suffix := uuid.New().String()[:8]
	w := &approvalWS{t: t, ts: ts}
	w.ownerToken = ts.AuthHelper(t, "owner_replay_"+suffix+"@example.com")
	memberEmail := "member_replay_" + suffix + "@example.com"
	w.memberToken = ts.AuthHelper(t, memberEmail)

	ts.SetToken(w.memberToken)
	w.memberID = getUserID(t, ts)

	ts.SetToken(w.ownerToken)
	resp := ts.Post("/workspaces", map[string]any{"name": "Replay WS", "slug": "replay-" + suffix, "is_personal": false})
	RequireStatus(t, resp, http.StatusOK)
	w.ws = ParseResponse[struct {
		ID uuid.UUID `json:"id"`
	}](t, resp).ID
	resp = ts.Post(w.p("/members"), map[string]any{"email": memberEmail, "role": "member"})
	RequireStatusCreated(t, resp)
	resp.Body.Close()
	return w
}

// p is a workspace-scoped path.
func (w *approvalWS) p(rel string) string { return fmt.Sprintf("/workspaces/%s%s", w.ws, rel) }

// do sends a request as the given token, with an optional Idempotency-Key.
func (w *approvalWS) do(token, method, rel string, body any, idemKey string) *http.Response {
	w.t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(w.t, err)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, w.ts.Server.URL+w.p(rel), r)
	require.NoError(w.t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(w.t, err)
	return resp
}

// create is an owner's direct create; returns the new id.
func (w *approvalWS) create(rel string, body any) uuid.UUID {
	w.t.Helper()
	resp := w.do(w.ownerToken, http.MethodPost, rel, body, "")
	RequireStatusCreated(w.t, resp)
	return ParseResponse[struct {
		ID uuid.UUID `json:"id"`
	}](w.t, resp).ID
}

// queue sends a member write and returns the pending change id.
func (w *approvalWS) queue(method, rel string, body any, idemKey string) uuid.UUID {
	w.t.Helper()
	resp := w.do(w.memberToken, method, rel, body, idemKey)
	RequireStatus(w.t, resp, http.StatusAccepted)
	return ParseResponse[struct {
		PendingChangeID uuid.UUID `json:"pending_change_id"`
	}](w.t, resp).PendingChangeID
}

type changeResp struct {
	Status   string     `json:"status"`
	EntityID *uuid.UUID `json:"entity_id"`
	Method   string     `json:"method"`
	Path     string     `json:"path"`
}

func (w *approvalWS) approve(changeID uuid.UUID) *http.Response {
	return w.do(w.ownerToken, http.MethodPost, "/pending-changes/"+changeID.String()+"/approve", nil, "")
}

func (w *approvalWS) mustApprove(changeID uuid.UUID) changeResp {
	w.t.Helper()
	resp := w.approve(changeID)
	RequireStatus(w.t, resp, http.StatusOK)
	out := ParseResponse[changeResp](w.t, resp)
	require.Equal(w.t, "approved", out.Status)
	return out
}

func (w *approvalWS) change(changeID uuid.UUID) changeResp {
	w.t.Helper()
	resp := w.do(w.ownerToken, http.MethodGet, "/pending-changes/"+changeID.String(), nil, "")
	RequireStatus(w.t, resp, http.StatusOK)
	return ParseResponse[changeResp](w.t, resp)
}

func (w *approvalWS) pendingCount() int {
	w.t.Helper()
	resp := w.do(w.ownerToken, http.MethodGet, "/pending-changes?status=pending", nil, "")
	RequireStatus(w.t, resp, http.StatusOK)
	return ParseResponse[struct {
		Total int `json:"total"`
	}](w.t, resp).Total
}

// snapshot GETs an entity as the owner and normalizes it for comparing twins:
// ids, timestamps and short codes differ by construction; "#2" twin markers in
// strings become "#1", and the writer's id becomes AUTHOR.
func (w *approvalWS) snapshot(rel string, author uuid.UUID) (int, any) {
	w.t.Helper()
	resp := w.do(w.ownerToken, http.MethodGet, rel, nil, "")
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	var v any
	// The twins have different authors by construction (created_by, user_id);
	// what must match is that each names its own author.
	text := strings.ReplaceAll(string(b), author.String(), "AUTHOR")
	require.NoError(w.t, json.Unmarshal([]byte(strings.ReplaceAll(text, "#2", "#1")), &v))
	return resp.StatusCode, normalize(v)
}

func normalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if k == "id" || k == "short_code" || k == "inventory_id" || k == "loan_id" ||
				strings.HasSuffix(k, "_at") || strings.HasSuffix(k, "_url") {
				delete(x, k)
				continue
			}
			x[k] = normalize(val)
		}
	case []any:
		for i := range x {
			x[i] = normalize(x[i])
		}
	}
	return v
}

// fixtures are shared parents both twins point at.
type fixtures struct {
	item, location, borrower uuid.UUID
}

func (w *approvalWS) fixtures() fixtures {
	return fixtures{
		item:     w.create("/items", map[string]any{"name": "Fixture item", "sku": "FIX-" + uuid.New().String()[:8], "min_stock_level": 0}),
		location: w.create("/locations", map[string]any{"name": "Fixture location"}),
		borrower: w.create("/borrowers", map[string]any{"name": "Fixture borrower"}),
	}
}

func (w *approvalWS) inventory(f fixtures) uuid.UUID {
	return w.create("/inventory", map[string]any{"item_id": f.item, "location_id": f.location, "quantity": 5, "condition": "GOOD", "status": "AVAILABLE"})
}

func (w *approvalWS) loan(f fixtures) uuid.UUID {
	return w.create("/loans", map[string]any{"inventory_id": w.inventory(f), "borrower_id": f.borrower, "quantity": 1})
}

// replayCase is one write a member can queue. prepare creates the twin's target
// (uuid.Nil for creates); twin is 1 (admin direct) or 2 (member + approve).
type replayCase struct {
	name    string
	plural  string
	method  string
	sub     string // lifecycle suffix, e.g. "/archive"
	prepare func(w *approvalWS, f fixtures, twin int) uuid.UUID
	body    func(w *approvalWS, f fixtures, twin int) any
}

func named(prefix string) func(*approvalWS, fixtures, int) any {
	return func(w *approvalWS, _ fixtures, twin int) any {
		return map[string]any{"name": fmt.Sprintf("%s %d #%d", prefix, w.seq, twin)}
	}
}

func noBody(*approvalWS, fixtures, int) any { return nil }

var dueSoon = time.Now().Add(14 * 24 * time.Hour).UTC().Truncate(time.Second)

func replayCases() []replayCase {
	item := func(w *approvalWS, _ fixtures, twin int) uuid.UUID {
		return w.create("/items", map[string]any{"name": fmt.Sprintf("Item #%d", twin), "sku": fmt.Sprintf("SKU-%d #%d", w.seq, twin), "min_stock_level": 1})
	}
	byName := func(plural string) func(*approvalWS, fixtures, int) uuid.UUID {
		return func(w *approvalWS, _ fixtures, twin int) uuid.UUID {
			return w.create("/"+plural, map[string]any{"name": fmt.Sprintf("Target %d #%d", w.seq, twin)})
		}
	}
	container := func(w *approvalWS, f fixtures, twin int) uuid.UUID {
		return w.create("/containers", map[string]any{"name": fmt.Sprintf("Box #%d", twin), "location_id": f.location})
	}
	inv := func(w *approvalWS, f fixtures, _ int) uuid.UUID { return w.inventory(f) }
	loan := func(w *approvalWS, f fixtures, _ int) uuid.UUID { return w.loan(f) }
	schedule := func(w *approvalWS, f fixtures, twin int) uuid.UUID {
		return w.create("/maintenance", map[string]any{"inventory_id": w.inventory(f), "title": fmt.Sprintf("Oil #%d", twin), "interval_days": 30, "next_due": dueSoon})
	}

	return []replayCase{
		// creates
		{name: "create item", plural: "items", method: http.MethodPost, body: func(_ *approvalWS, _ fixtures, twin int) any {
			return map[string]any{"name": fmt.Sprintf("New #%d", twin), "sku": fmt.Sprintf("NEW #%d", twin), "min_stock_level": 4}
		}},
		{name: "create category", plural: "categories", method: http.MethodPost, body: named("Cat")},
		{name: "create location", plural: "locations", method: http.MethodPost, body: named("Shelf")},
		{name: "create container", plural: "containers", method: http.MethodPost, body: func(_ *approvalWS, f fixtures, twin int) any {
			return map[string]any{"name": fmt.Sprintf("Bin #%d", twin), "location_id": f.location}
		}},
		{name: "create inventory", plural: "inventory", method: http.MethodPost, body: func(_ *approvalWS, f fixtures, _ int) any {
			return map[string]any{"item_id": f.item, "location_id": f.location, "quantity": 3, "condition": "GOOD", "status": "AVAILABLE"}
		}},
		{name: "create borrower", plural: "borrowers", method: http.MethodPost, body: named("Neighbour")},
		{name: "create loan", plural: "loans", method: http.MethodPost, body: func(w *approvalWS, f fixtures, _ int) any {
			return map[string]any{"inventory_id": w.inventory(f), "borrower_id": f.borrower, "quantity": 1, "due_date": dueSoon}
		}},
		{name: "create label", plural: "labels", method: http.MethodPost, body: named("Fragile")},
		{name: "create maintenance", plural: "maintenance", method: http.MethodPost, body: func(w *approvalWS, f fixtures, twin int) any {
			return map[string]any{"inventory_id": w.inventory(f), "title": fmt.Sprintf("Service #%d", twin), "interval_days": 90, "next_due": dueSoon}
		}},
		{name: "create wishlist", plural: "wishlist", method: http.MethodPost, body: named("Saw")},

		// updates
		{name: "update item", plural: "items", method: http.MethodPatch, prepare: item, body: func(_ *approvalWS, _ fixtures, twin int) any {
			return map[string]any{"name": fmt.Sprintf("Renamed #%d", twin), "min_stock_level": 9}
		}},
		{name: "update category", plural: "categories", method: http.MethodPatch, prepare: byName("categories"), body: named("Renamed")},
		{name: "update location", plural: "locations", method: http.MethodPatch, prepare: byName("locations"), body: named("Renamed")},
		{name: "update container", plural: "containers", method: http.MethodPatch, prepare: container, body: named("Renamed")},
		{name: "update inventory", plural: "inventory", method: http.MethodPatch, prepare: inv, body: func(_ *approvalWS, f fixtures, _ int) any {
			return map[string]any{"location_id": f.location, "quantity": 8, "condition": "FAIR"}
		}},
		{name: "update borrower", plural: "borrowers", method: http.MethodPatch, prepare: byName("borrowers"), body: named("Renamed")},
		{name: "update loan", plural: "loans", method: http.MethodPatch, prepare: loan, body: func(*approvalWS, fixtures, int) any {
			return map[string]any{"notes": "careful"}
		}},
		{name: "update label", plural: "labels", method: http.MethodPatch, prepare: byName("labels"), body: named("Renamed")},
		{name: "update maintenance", plural: "maintenance", method: http.MethodPatch, prepare: schedule, body: func(*approvalWS, fixtures, int) any {
			return map[string]any{"interval_days": 45}
		}},
		{name: "update wishlist", plural: "wishlist", method: http.MethodPatch, prepare: byName("wishlist"), body: named("Renamed")},

		// lifecycle routes (Q10)
		{name: "archive item", plural: "items", method: http.MethodPost, sub: "/archive", prepare: item, body: noBody},
		{name: "archive category", plural: "categories", method: http.MethodPost, sub: "/archive", prepare: byName("categories"), body: noBody},
		{name: "archive location", plural: "locations", method: http.MethodPost, sub: "/archive", prepare: byName("locations"), body: noBody},
		{name: "archive container", plural: "containers", method: http.MethodPost, sub: "/archive", prepare: container, body: noBody},
		{name: "archive borrower", plural: "borrowers", method: http.MethodPost, sub: "/archive", prepare: byName("borrowers"), body: noBody},
		{name: "archive label", plural: "labels", method: http.MethodPost, sub: "/archive", prepare: byName("labels"), body: noBody},
		{name: "archive inventory", plural: "inventory", method: http.MethodPost, sub: "/archive", prepare: inv, body: noBody},
		{name: "inventory status", plural: "inventory", method: http.MethodPatch, sub: "/status", prepare: inv, body: func(*approvalWS, fixtures, int) any {
			return map[string]any{"status": "IN_USE"}
		}},
		{name: "inventory quantity", plural: "inventory", method: http.MethodPatch, sub: "/quantity", prepare: inv, body: func(*approvalWS, fixtures, int) any {
			return map[string]any{"quantity": 2}
		}},
		{name: "inventory mark-used", plural: "inventory", method: http.MethodPost, sub: "/mark-used", prepare: inv, body: noBody},
		{name: "return loan", plural: "loans", method: http.MethodPost, sub: "/return", prepare: loan, body: noBody},
		{name: "extend loan", plural: "loans", method: http.MethodPatch, sub: "/extend", prepare: loan, body: func(*approvalWS, fixtures, int) any {
			return map[string]any{"new_due_date": dueSoon.Add(7 * 24 * time.Hour)}
		}},
		{name: "complete maintenance", plural: "maintenance", method: http.MethodPost, sub: "/complete", prepare: schedule, body: func(*approvalWS, fixtures, int) any {
			return map[string]any{"notes": "done"}
		}},

		// deletes
		{name: "delete item", plural: "items", method: http.MethodDelete, prepare: item, body: noBody},
		{name: "delete category", plural: "categories", method: http.MethodDelete, prepare: byName("categories"), body: noBody},
		{name: "delete location", plural: "locations", method: http.MethodDelete, prepare: byName("locations"), body: noBody},
		{name: "delete container", plural: "containers", method: http.MethodDelete, prepare: container, body: noBody},
		{name: "delete borrower", plural: "borrowers", method: http.MethodDelete, prepare: byName("borrowers"), body: noBody},
		{name: "delete label", plural: "labels", method: http.MethodDelete, prepare: byName("labels"), body: noBody},
		{name: "delete maintenance", plural: "maintenance", method: http.MethodDelete, prepare: schedule, body: noBody},
		{name: "delete wishlist", plural: "wishlist", method: http.MethodDelete, prepare: byName("wishlist"), body: noBody},
	}
}

// TestApprovalReplay_MemberWriteEqualsAdminWrite is the approval pipeline's
// contract (Q4): a member's write, once approved, leaves exactly the state the
// same write by an admin leaves — because approval replays the request through
// the same handler. Each case runs the write twice on twin targets: directly as
// the owner, and queued by the member then approved, and compares the results.
func TestApprovalReplay_MemberWriteEqualsAdminWrite(t *testing.T) {
	w := newApprovalWS(t)
	f := w.fixtures()

	for _, c := range replayCases() {
		t.Run(c.name, func(t *testing.T) {
			w.t = t
			w.seq++
			target := [3]uuid.UUID{}
			if c.prepare != nil {
				target[1], target[2] = c.prepare(w, f, 1), c.prepare(w, f, 2)
			}
			rel := func(twin int) string {
				if c.prepare == nil {
					return "/" + c.plural
				}
				return "/" + c.plural + "/" + target[twin].String() + c.sub
			}

			ownerRowsBefore := w.activityCount(w.ownerUserID(), target[1])

			// Twin 1: owner writes directly.
			resp := w.do(w.ownerToken, c.method, rel(1), c.body(w, f, 1), "")
			if resp.StatusCode >= 300 {
				t.Fatalf("admin direct write failed: %d %s", resp.StatusCode, readBody(resp))
			}
			if c.prepare == nil {
				target[1] = ParseResponse[struct {
					ID uuid.UUID `json:"id"`
				}](t, resp).ID
			} else {
				resp.Body.Close()
			}

			// Twin 2: member queues, owner approves.
			pendingBefore := w.pendingCount()
			changeID := w.queue(c.method, rel(2), c.body(w, f, 2), "")
			approved := w.mustApprove(changeID)
			assert.Equal(t, c.method, approved.Method, "response must expose the queued method")
			assert.Equal(t, rel(2), approved.Path, "response must expose the queued path")
			assert.Equal(t, pendingBefore, w.pendingCount(), "approval must not queue the replay again")
			if c.prepare == nil {
				require.NotNil(t, approved.EntityID, "approved create must record the new entity id")
				target[2] = *approved.EntityID
			}

			get := func(twin int) string { return "/" + c.plural + "/" + target[twin].String() }
			ownerID := w.ownerUserID()
			code1, snap1 := w.snapshot(get(1), ownerID)
			author2 := w.memberID
			if c.prepare != nil {
				author2 = ownerID // the owner created both targets; only the write differs
			}
			code2, snap2 := w.snapshot(get(2), author2)
			assert.Equal(t, code1, code2)
			assert.Equal(t, snap1, snap2, "member write + approve must equal admin direct write")

			ownerLogged := w.awaitActivity(ownerID, target[1], ownerRowsBefore)
			memberLogged := w.activityCount(w.memberID, target[2]) > 0
			if ownerLogged {
				memberLogged = w.awaitActivity(w.memberID, target[2], 0)
			}
			assert.Equal(t, ownerLogged, memberLogged,
				"activity must credit the requester exactly as a direct write credits its author")
		})
	}
}

// activityCount counts activity rows by userID naming entityID. Approval must
// credit the requester (Q3), never the approver.
func (w *approvalWS) activityCount(userID, entityID uuid.UUID) int {
	w.t.Helper()
	resp := w.do(w.ownerToken, http.MethodGet, "/activity?limit=100&user_id="+userID.String(), nil, "")
	RequireStatus(w.t, resp, http.StatusOK)
	logs := ParseResponse[struct {
		Items []struct {
			EntityID uuid.UUID `json:"entity_id"`
		} `json:"items"`
	}](w.t, resp)
	n := 0
	for _, l := range logs.Items {
		if l.EntityID == entityID {
			n++
		}
	}
	return n
}

func (w *approvalWS) ownerUserID() uuid.UUID {
	w.ts.SetToken(w.ownerToken)
	return getUserID(w.t, w.ts)
}

// awaitActivity reports whether userID's activity rows for entityID grow past
// before within a second (the activity tap writes asynchronously).
func (w *approvalWS) awaitActivity(userID, entityID uuid.UUID, before int) bool {
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if w.activityCount(userID, entityID) > before {
			return true
		}
	}
	return false
}

func readBody(resp *http.Response) string {
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// Two pending creates carrying the member's same Idempotency-Key (an offline
// queue re-sending) replay to one entity (Q17).
func TestApprovalReplay_SameIdempotencyKeyOneEntity(t *testing.T) {
	w := newApprovalWS(t)
	key := uuid.New().String()
	body := map[string]any{"name": "Once", "sku": "ONCE-1", "min_stock_level": 0}
	first := w.queue(http.MethodPost, "/items", body, key)
	second := w.queue(http.MethodPost, "/items", body, key)

	a := w.mustApprove(first)
	b := w.mustApprove(second)
	require.NotNil(t, a.EntityID)
	require.NotNil(t, b.EntityID)
	assert.Equal(t, *a.EntityID, *b.EntityID)

	resp := w.do(w.ownerToken, http.MethodGet, "/items", nil, "")
	RequireStatus(t, resp, http.StatusOK)
	assert.Equal(t, 1, ParseResponse[struct {
		Total int `json:"total"`
	}](t, resp).Total)
}

// A replay the handler refuses leaves the change pending and tells the admin why
// (Q12).
func TestApprovalReplay_HandlerRefusalStaysPending(t *testing.T) {
	w := newApprovalWS(t)
	inv := w.inventory(w.fixtures())
	changeID := w.queue(http.MethodPatch, "/inventory/"+inv.String()+"/quantity", map[string]any{"quantity": -1}, "")

	resp := w.approve(changeID)
	assert.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
	assert.Contains(t, readBody(resp), "can no longer be applied")
	assert.Equal(t, "pending", w.change(changeID).Status)

	resp = w.do(w.ownerToken, http.MethodPost, "/pending-changes/"+changeID.String()+"/reject", map[string]any{"reason": "bad quantity"}, "")
	RequireStatus(t, resp, http.StatusOK)
	resp.Body.Close()
}

// A requester who left the workspace (or became a viewer) since queueing cannot
// have their change applied (Q14): the replay runs with their current
// membership, through the router's own Workspace/ViewerReadOnly checks.
func TestApprovalReplay_RequesterWhoLeftRefused(t *testing.T) {
	w := newApprovalWS(t)
	changeID := w.queue(http.MethodPost, "/categories", map[string]any{"name": "Late"}, "")

	resp := w.do(w.ownerToken, http.MethodDelete, "/members/"+w.memberID.String(), nil, "")
	require.Less(t, resp.StatusCode, 300)
	resp.Body.Close()

	resp = w.approve(changeID)
	assert.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode, readBody(resp))
	assert.Equal(t, "pending", w.change(changeID).Status)
}

// Same for a requester demoted to viewer: ViewerReadOnly refuses the replay.
func TestApprovalReplay_RequesterDemotedToViewerRefused(t *testing.T) {
	w := newApprovalWS(t)
	changeID := w.queue(http.MethodPost, "/categories", map[string]any{"name": "Demoted"}, "")

	resp := w.do(w.ownerToken, http.MethodPatch, "/members/"+w.memberID.String(), map[string]any{"role": "viewer"}, "")
	require.Equal(t, http.StatusOK, resp.StatusCode, readBody(resp))

	resp = w.approve(changeID)
	assert.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode, readBody(resp))
	assert.Equal(t, "pending", w.change(changeID).Status)
}

// The approvals page bulk-approves with parallel requests. Each approval holds a
// pool connection while its replay needs another, so unserialised approvals
// beyond the pool size would wait on each other forever.
func TestApprovalReplay_ConcurrentApprovalsComplete(t *testing.T) {
	w := newApprovalWS(t)
	const n = 20
	ids := make([]uuid.UUID, n)
	for i := range ids {
		ids[i] = w.queue(http.MethodPost, "/categories", map[string]any{"name": fmt.Sprintf("Bulk %d", i)}, "")
	}

	codes := make(chan int, n)
	for _, id := range ids {
		go func(id uuid.UUID) {
			resp := w.approve(id)
			resp.Body.Close()
			codes <- resp.StatusCode
		}(id)
	}
	for range ids {
		select {
		case code := <-codes:
			assert.Equal(t, http.StatusOK, code)
		case <-time.After(30 * time.Second):
			t.Fatal("approvals did not complete: connection pool starvation?")
		}
	}
	assert.Equal(t, 0, w.pendingCount())
}

// Rows queued before migration 011 have method/path backfilled from
// action/entity_type/entity_id and replay like new ones (Q16).
func TestApprovalReplay_BackfilledRowReplays(t *testing.T) {
	w := newApprovalWS(t)
	itemID := w.create("/items", map[string]any{"name": "Old", "sku": "OLD-1", "min_stock_level": 0})
	ctx := context.Background()
	pool := w.ts.Pool

	migration, err := os.ReadFile("../../db/migrations/011_pending_change_replay.sql")
	require.NoError(t, err)
	src := string(migration)
	backfill := src[strings.Index(src, "UPDATE warehouse.pending_changes"):]
	backfill = backfill[:strings.Index(backfill, ";")+1]

	_, err = pool.Exec(ctx, `ALTER TABLE warehouse.pending_changes ALTER COLUMN method DROP NOT NULL, ALTER COLUMN path DROP NOT NULL`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM warehouse.pending_changes WHERE method IS NULL OR path IS NULL`)
		_, _ = pool.Exec(ctx, `ALTER TABLE warehouse.pending_changes ALTER COLUMN method SET NOT NULL, ALTER COLUMN path SET NOT NULL`)
	})

	changeID := uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO warehouse.pending_changes (id, workspace_id, requester_id, entity_type, entity_id, action, payload)
		VALUES ($1, $2, $3, 'item', $4, 'update', '{"name":"Backfilled"}')`, changeID, w.ws, w.memberID, itemID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, backfill)
	require.NoError(t, err)

	w.mustApprove(changeID)
	resp := w.do(w.ownerToken, http.MethodGet, "/items/"+itemID.String(), nil, "")
	RequireStatus(t, resp, http.StatusOK)
	assert.Equal(t, "Backfilled", ParseResponse[struct {
		Name string `json:"name"`
	}](t, resp).Name)
}
