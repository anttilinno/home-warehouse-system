//go:build integration
// +build integration

package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every create route dedupes on Idempotency-Key. An approved pending change is
// replayed with a stable key, so if the server dies between the replay and the
// approval commit, approving again must return the first entity, not create a
// second one. Items, locations, containers and inventory had this already
// (migrations 008/009); this covers the rest.
func TestIdempotentCreates_SameKeyOneEntity(t *testing.T) {
	ts := NewTestServer(t)
	ts.SetToken(ts.AuthHelper(t, "idem_"+uuid.New().String()[:8]+"@example.com"))

	resp := ts.Post("/workspaces", map[string]any{
		"name": "Idem", "slug": "idem-" + uuid.New().String()[:8], "is_personal": false,
	})
	RequireStatusCreated(t, resp)
	ws := "/workspaces/" + ParseResponse[struct {
		ID uuid.UUID `json:"id"`
	}](t, resp).ID.String()

	create := func(path string, body map[string]any) uuid.UUID {
		t.Helper()
		resp := ts.Post(ws+path, body)
		RequireStatusCreated(t, resp)
		return ParseResponse[struct {
			ID uuid.UUID `json:"id"`
		}](t, resp).ID
	}
	itemID := create("/items", map[string]any{"name": "Drill", "sku": "IDEM-1"})
	locID := create("/locations", map[string]any{"name": "Shed"})
	invID := create("/inventory", map[string]any{
		"item_id": itemID, "location_id": locID, "quantity": 5, "condition": "GOOD", "status": "AVAILABLE",
	})
	borrowerID := create("/borrowers", map[string]any{"name": "Neighbour"})

	cases := []struct {
		name, path, table string
		body              map[string]any
	}{
		{"category", "/categories", "categories", map[string]any{"name": "Tools"}},
		{"borrower", "/borrowers", "borrowers", map[string]any{"name": "Friend"}},
		{"label", "/labels", "labels", map[string]any{"name": "Fragile"}},
		{"maintenance", "/maintenance", "maintenance_schedules", map[string]any{
			"inventory_id": invID, "title": "Oil", "interval_days": 30, "next_due": time.Now().Add(24 * time.Hour).Format(time.RFC3339),
		}},
		{"wishlist", "/wishlist", "wishlist_items", map[string]any{"name": "Saw"}},
		{"loan", "/loans", "loans", map[string]any{"inventory_id": invID, "borrower_id": borrowerID, "quantity": 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			key := uuid.NewString()
			first := postWithKey(t, ts, ws+c.path, c.body, key)
			second := postWithKey(t, ts, ws+c.path, c.body, key)
			assert.Equal(t, first, second, "same key must return the first entity")

			var n int
			require.NoError(t, ts.Pool.QueryRow(t.Context(),
				fmt.Sprintf("SELECT count(*) FROM warehouse.%s WHERE id = $1", c.table), first).Scan(&n))
			assert.Equal(t, 1, n)

			// A different key is a different create (where the route allows one).
			if c.name != "label" && c.name != "loan" {
				assert.NotEqual(t, first, postWithKey(t, ts, ws+c.path, c.body, uuid.NewString()))
			}
		})
	}
}

func postWithKey(t *testing.T, ts *TestServer, path string, body map[string]any, key string) uuid.UUID {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req, err := http.NewRequest(http.MethodPost, ts.Server.URL+path, bytes.NewReader(raw))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+ts.Token)
	req.Header.Set("Idempotency-Key", key)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	RequireStatusCreated(t, resp)
	return ParseResponse[struct {
		ID uuid.UUID `json:"id"`
	}](t, resp).ID
}
