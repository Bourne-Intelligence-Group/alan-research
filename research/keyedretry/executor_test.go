package keyedretry_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/JakeFAU/alan-research/internal/executor"
	resource "github.com/JakeFAU/alan-research/internal/fixture"
	_ "github.com/mattn/go-sqlite3"
)

// These tests are witnesses about code that exists today, not part of the model.

// TestGoClientRepeatsAKeyedRequest: Go's HTTP client sends a POST again by
// itself if it carries an Idempotency-Key header and a kept-alive connection
// dies before the first byte of the answer. The caller sees one call and the
// answer to the second request, here a refusal of a request that was applied.
// That is assumption A7 failing inside one adapter call.
func TestGoClientRepeatsAKeyedRequest(t *testing.T) {
	for _, c := range []struct {
		name            string
		header          string
		fresh           bool
		posts, statuses int
	}{
		{"with the header", "Idempotency-Key", false, 2, http.StatusConflict},
		{"without the header", "", false, 1, 0},
		// The rule of Phase 4D: a transport per call, no kept-alive
		// connections, no way to rewind the body.
		{"with the header on a fresh transport", "Idempotency-Key", true, 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			var mu sync.Mutex
			posts, applied := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					return
				}
				_, _ = io.Copy(io.Discard, r.Body)
				mu.Lock()
				defer mu.Unlock()
				posts++
				if posts > 1 {
					w.WriteHeader(http.StatusConflict) // "a request with this key is in progress"
					return
				}
				applied++
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.Close() // applied, and the answer is lost
			}))
			defer server.Close()
			transport := &http.Transport{DisableKeepAlives: c.fresh}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport}
			warm, err := client.Get(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.Copy(io.Discard, warm.Body)
			_ = warm.Body.Close()

			request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL, bytes.NewReader([]byte("{}")))
			if err != nil {
				t.Fatal(err)
			}
			if c.header != "" {
				request.Header.Set(c.header, "k")
			}
			if c.fresh {
				request.GetBody = nil
			}
			status := 0
			if response, err := client.Do(request); err == nil {
				status = response.StatusCode
				_ = response.Body.Close()
			}
			mu.Lock()
			defer mu.Unlock()
			if posts != c.posts || applied != 1 || status != c.statuses {
				t.Fatalf("one call made %d requests, %d applied, status %d", posts, applied, status)
			}
		})
	}
}

// TestRawProfileTrustsTheKeyForEver: the executor's raw idempotent profile
// sends an unknown request again with its original key on every later Run. It
// has no window, so an endpoint that forgets the key applies it again. It also
// keeps no record of the later sends. Both are H0a on the real executor. The
// profile speaks only to loopback fixtures, whose keys never expire.
func TestRawProfileTrustsTheKeyForEver(t *testing.T) {
	for _, forgets := range []bool{false, true} {
		var mu sync.Mutex
		contacts, applied := 0, 0
		keys := map[string]bool{}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var request resource.Request
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			contacts++
			if forgets {
				clear(keys) // the retention period has passed
			}
			if !keys[request.Key] {
				keys[request.Key] = true
				applied++
			}
			w.WriteHeader(http.StatusServiceUnavailable) // and the answer is lost
		}))
		program, id, err := executor.EncodeProgram(executor.Program{Semantics: executor.SemanticVersion, Code: []executor.Instruction{
			{Op: "emit", Dst: "pending", Effect: &executor.Effect{Kind: "external", Target: executor.Lit(executor.Text(server.URL)), Generation: executor.Lit(executor.Int(1)), Obligation: executor.Lit(executor.Text("receipt")), Payload: map[string]executor.Operand{"profile": executor.Lit(executor.Text("idempotent")), "delta": executor.Lit(executor.Int(5))}}},
			{Op: "receive", Match: &executor.Match{Kind: "receipt", Provenance: "resource-receipt", Source: executor.Lit(executor.Text(server.URL)), Generation: executor.Lit(executor.Int(1)), Obligation: executor.Lit(executor.Text("receipt")), Operation: executor.Ref("pending")}, Bind: map[string]string{"total": "total"}},
			{Op: "end", Outcome: "succeeded"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "store.db")
		s, err := executor.Create(t.Context(), path, executor.Provision{
			Programs:    []executor.Artifact{{ID: id, Semantics: executor.SemanticVersion, Bytes: program}},
			Subjects:    []executor.Subject{{ID: "client", Generation: 1, Owner: "owner", Revision: 1}},
			Runs:        []executor.InitialRun{{ID: executor.RunID{Subject: "client", Generation: 1}, ProgramID: id, Projection: executor.Projection{Status: "open", Data: map[string]executor.Value{}}}},
			Permissions: []executor.Permission{{Kind: "external", Source: "client", Target: server.URL, Operation: "apply", Revision: 1}},
		}, executor.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		const runs = 3
		for i := range runs {
			if i > 0 {
				if s, err = executor.Open(t.Context(), path, executor.DefaultLimits()); err != nil {
					t.Fatal(err)
				}
			}
			report, err := s.Run(t.Context(), executor.RunOptions{MaxSteps: 20, MaxDispatch: 20})
			if err != nil || len(report.UnknownExternal) != 1 {
				t.Fatalf("run %d: unknown %v, %v", i+1, report.UnknownExternal, err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		}
		server.Close()
		if _, err := executor.Replay(t.Context(), path, executor.DefaultLimits()); err != nil {
			t.Fatal(err)
		}
		db, err := sql.Open("sqlite3", "file:"+path+"?mode=ro")
		if err != nil {
			t.Fatal(err)
		}
		attempts := 0
		if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM external_attempts").Scan(&attempts); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		want := 1
		if forgets {
			want = runs
		}
		if contacts != runs || applied != want || attempts != 1 {
			t.Fatalf("forgets %v: %d contacts, %d applied, %d attempts retained", forgets, contacts, applied, attempts)
		}
	}
}
