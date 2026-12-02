//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/channels"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/testfixtures"
)

// listCase is one list of the Control API that pages and orders by the convention of core/page. Every case runs the
// same checks through the REST gateway, so a list that forgets a rule fails by name.
type listCase struct {
	name string
	// setup creates the rows and returns the path of the list and the rows' names in the default order.
	setup func(t *testing.T, a *api) (path string, defaultOrder []string)
	rows  string // the field of the response that holds the rows
	// key is what an item is sorted by in the default order: its name, or its version number.
	key func(item map[string]any) string
	// order is an order_by that is valid for the list and its result is reversed, to check descending order.
	reverse string
	// otherOrder is a second valid order_by, to check a token made for one order is refused for another.
	otherOrder string
	// flat is true for the lists of an account, which holds rows of the tenant fixture besides the ones the case makes: the
	// walk counts those in the total and compares only the rows the case made (their names begin with "a-").
	flat bool
	// filter is a query that changes the result, to check a token made without it is refused with it.
	filter string
}

func nameKey(item map[string]any) string { return item["name"].(string) }
func numberKey(field string) func(map[string]any) string {
	return func(item map[string]any) string { return fmt.Sprintf("%06d", int(item[field].(float64))) }
}

func names(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s-%02d", prefix, i)
	}
	return out
}

func listCases() []listCase {
	return []listCase{
		{
			name: "models", flat: true, rows: "models", key: nameKey, reverse: "name desc", otherOrder: "updated_at", filter: "query=zzz",
			setup: func(t *testing.T, a *api) (string, []string) {
				want := names("a-model", 7)
				for _, n := range want {
					a.createModel(t, a.tn.Owner.UserID, n)
				}
				return "/api/v1/accounts/" + a.tn.Account.ID + "/models", want
			},
		},
		{
			name: "prompts", flat: true, rows: "prompts", key: nameKey, reverse: "name desc", otherOrder: "updated_at desc", filter: "query=zzz",
			setup: func(t *testing.T, a *api) (string, []string) {
				want := names("a-prompt", 7)
				for _, n := range want {
					a.createPrompt(t, a.tn.Owner.UserID, promptSpec(n))
				}
				return "/api/v1/accounts/" + a.tn.Account.ID + "/prompts", want
			},
		},
		{
			name: "skills", flat: true, rows: "skills", key: nameKey, reverse: "name desc", otherOrder: "updated_at desc", filter: "query=zzz",
			setup: func(t *testing.T, a *api) (string, []string) {
				want := names("a-skill", 7)
				for _, n := range want {
					a.createSkill(t, a.tn.Owner.UserID, skillSpec(n))
				}
				return "/api/v1/accounts/" + a.tn.Account.ID + "/skills", want
			},
		},
		{
			name: "personas", flat: true, rows: "personas", key: nameKey, reverse: "name desc", otherOrder: "updated_at desc", filter: "query=zzz",
			setup: func(t *testing.T, a *api) (string, []string) {
				want := names("a-persona", 7)
				for _, n := range want {
					if _, err := a.s.TestFixtures.CreatePersona(a.s.Env.Ctx(), a.tn.Owner, testfixtures.PersonaSpec{Name: n, Tone: "Professional", KnowledgeLevel: "Intermediate", EmotionalState: "Neutral"}); err != nil {
						t.Fatal(err)
					}
				}
				return "/api/v1/accounts/" + a.tn.Account.ID + "/personas", want
			},
		},
		{
			name: "mock users", flat: true, rows: "mockUsers", key: nameKey, reverse: "name desc", otherOrder: "updated_at desc", filter: "query=zzz",
			setup: func(t *testing.T, a *api) (string, []string) {
				want := names("a-mock-user", 7)
				for _, n := range want {
					if _, err := a.s.TestFixtures.CreateMockUser(a.s.Env.Ctx(), a.tn.Owner, testfixtures.MockUserSpec{Name: n, UserID: n, ActorKind: "customer"}); err != nil {
						t.Fatal(err)
					}
				}
				return "/api/v1/accounts/" + a.tn.Account.ID + "/mock-users", want
			},
		},
		{
			// The channels of an account are ordered by sort_order, defaults first; the rows made here have a- names and sort after them.
			name: "channels", flat: true, rows: "channels", key: func(item map[string]any) string { return item["displayName"].(string) }, reverse: "sort_order desc", otherOrder: "updated_at desc", filter: "query=zzz",
			setup: func(t *testing.T, a *api) (string, []string) {
				want := names("a-channel", 7)
				for i, n := range want {
					if _, err := a.s.Channels.Create(a.s.Env.Ctx(), a.tn.Owner, channels.Spec{ChannelKey: strings.ReplaceAll(n, "-", "_"), DisplayName: n, SortOrder: int32(100 + i), Enabled: true}); err != nil {
						t.Fatal(err)
					}
				}
				return "/api/v1/accounts/" + a.tn.Account.ID + "/channels", want
			},
		},
		{
			name: "mcp servers", flat: true, rows: "servers", key: nameKey, reverse: "name desc", otherOrder: "updated_at desc", filter: "query=zzz",
			setup: func(t *testing.T, a *api) (string, []string) {
				want := names("a-server", 7)
				for _, n := range want {
					a.createMcpServer(t, a.tn.Owner.UserID, n)
				}
				return "/api/v1/accounts/" + a.tn.Account.ID + "/mcp-servers", want
			},
		},
		{
			name: "agents", flat: true, rows: "agents", key: nameKey, reverse: "name desc", otherOrder: "updated_at desc", filter: "query=zzz",
			setup: func(t *testing.T, a *api) (string, []string) {
				want := names("a-agent", 7)
				for _, n := range want {
					if _, _, err := a.s.Agents.CreateAgent(a.s.Env.Ctx(), a.tn.Developer, agents.CreateAgent{
						Name: n, Spec: agents.Spec{ModelVersionID: a.tn.Deps.ModelVersionID, PromptVersionID: a.tn.Deps.PromptVersionID},
					}); err != nil {
						t.Fatal(err)
					}
				}
				return "/api/v1/accounts/" + a.tn.Account.ID + "/agents", want
			},
		},
		{
			name: "prompt versions", rows: "versions", key: numberKey("version"), reverse: "version",
			setup: func(t *testing.T, a *api) (string, []string) {
				p := a.createPrompt(t, a.tn.Owner.UserID, promptSpec("versioned"))
				for i := 1; i < 7; i++ {
					spec := promptSpec("versioned")
					spec.Content = fmt.Sprintf("Hello %d {{name}}", i)
					if _, err := a.prompts.UpdatePrompt(as(a.tn.Owner.UserID), &controlplanev1.UpdatePromptRequest{AccountId: a.tn.Account.ID, PromptId: p.GetId(), Spec: spec, ExpectedVersion: proto.Int32(int32(i))}); err != nil {
						t.Fatal(err)
					}
				}
				want := make([]string, 7) // the newest first
				for i := range want {
					want[i] = fmt.Sprintf("%06d", 7-i)
				}
				return "/api/v1/accounts/" + a.tn.Account.ID + "/prompts/" + p.GetId() + "/versions", want
			},
		},
		{
			name: "skill versions", rows: "versions", key: numberKey("version"), reverse: "version",
			setup: func(t *testing.T, a *api) (string, []string) {
				s := a.createSkill(t, a.tn.Owner.UserID, skillSpec("versioned"))
				for i := 1; i < 7; i++ {
					spec := skillSpec("versioned")
					spec.Instructions = fmt.Sprintf("Explain refunds, take %d", i)
					if _, err := a.skills.UpdateSkill(as(a.tn.Owner.UserID), &controlplanev1.UpdateSkillRequest{AccountId: a.tn.Account.ID, SkillId: s.GetId(), Spec: spec, ExpectedVersion: proto.Int32(int32(i))}); err != nil {
						t.Fatal(err)
					}
				}
				want := make([]string, 7)
				for i := range want {
					want[i] = fmt.Sprintf("%06d", 7-i)
				}
				return "/api/v1/accounts/" + a.tn.Account.ID + "/skills/" + s.GetId() + "/versions", want
			},
		},
		{
			name: "agent releases", rows: "releases", key: numberKey("number"), reverse: "number desc",
			setup: func(t *testing.T, a *api) (string, []string) {
				agent, _ := a.s.Publish(t, a.tn, "released")
				for i := 1; i < 5; i++ {
					a.s.Republish(t, a.tn, agent.ID, 0.1*float64(i))
				}
				want := make([]string, 5) // the oldest first, as the list has always been
				for i := range want {
					want[i] = fmt.Sprintf("%06d", i+1)
				}
				return "/api/v1/accounts/" + a.tn.Account.ID + "/agents/" + agent.ID + "/releases", want
			},
		},
		{
			name: "mcp tools", rows: "tools", key: nameKey, reverse: "name desc", otherOrder: "updated_at", filter: "query=zzz",
			setup: func(t *testing.T, a *api) (string, []string) {
				s := a.createMcpServer(t, a.tn.Owner.UserID, "tools")
				if _, err := a.mcpServers.SyncMcpServerTools(as(a.tn.Owner.UserID), &controlplanev1.SyncMcpServerToolsRequest{AccountId: a.tn.Account.ID, ServerId: s.GetId()}); err != nil {
					t.Fatal(err)
				}
				list, err := a.mcpServers.ListMcpTools(as(a.tn.Owner.UserID), &controlplanev1.ListMcpToolsRequest{AccountId: a.tn.Account.ID, ServerId: s.GetId(), PageSize: 100})
				if err != nil || len(list.GetTools()) < 3 {
					t.Fatalf("the mock server offers %d tools, the test needs at least 3: %v", len(list.GetTools()), err)
				}
				var want []string
				for _, tool := range list.GetTools() {
					want = append(want, tool.GetName())
				}
				sort.Strings(want)
				return "/api/v1/accounts/" + a.tn.Account.ID + "/mcp-servers/" + s.GetId() + "/tools", want
			},
		},
	}
}

func (a *api) page(t *testing.T, user, path string, params url.Values) (int, map[string]any) {
	t.Helper()
	if len(params) > 0 {
		path += "?" + params.Encode()
	}
	return a.rest(t, http.MethodGet, path, user, nil)
}

// first0 is the first page of the default order.
func first0(t *testing.T, a *api, user, path string) map[string]any {
	t.Helper()
	status, body := a.page(t, user, path, nil)
	if status != http.StatusOK {
		t.Fatalf("GET %s = %d %v", path, status, body)
	}
	return body
}

func rowsOf(t *testing.T, body map[string]any, field string) []map[string]any {
	t.Helper()
	raw, _ := body[field].([]any)
	out := make([]map[string]any, len(raw))
	for i, r := range raw {
		out[i] = r.(map[string]any)
	}
	return out
}

func identity(item map[string]any) string {
	if id, ok := item["id"].(string); ok && id != "" {
		return id
	}
	return fmt.Sprint(item["version"], "/", item["number"])
}

// Every paged list answers the same way: the default order, descending order, every size, walking all the pages
// reaches each row once, and a token that does not belong to the request is refused.
func TestEveryPagedListFollowsTheConvention(t *testing.T) {
	for _, tc := range listCases() {
		t.Run(tc.name, func(t *testing.T) {
			a := newAPI(t)
			owner := a.tn.Owner.UserID
			path, want := tc.setup(t, a)
			n := len(want)
			total := n
			if tc.flat {
				// The rows of the tenant fixture count in the total; they sort after the "a-" rows made here.
				status, body := a.page(t, owner, path, url.Values{"pageSize": {"100"}})
				if status != http.StatusOK {
					t.Fatalf("GET %s = %d %v", path, status, body)
				}
				total = int(body["totalSize"].(float64))
			}
			made := func(items []map[string]any) (out []string) {
				for _, item := range items {
					if k := tc.key(item); !tc.flat || strings.HasPrefix(k, "a-") {
						out = append(out, k)
					}
				}
				return out
			}

			// The default order, one page: every row, no token, the total.
			status, body := a.page(t, owner, path, nil)
			if status != http.StatusOK {
				t.Fatalf("GET %s = %d %v", path, status, body)
			}
			got := made(rowsOf(t, body, tc.rows))
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatalf("default order = %v, want %v", got, want)
			}
			if body["nextPageToken"] != nil && body["nextPageToken"] != "" || int(body["totalSize"].(float64)) != total {
				t.Fatalf("one page of %d rows: nextPageToken = %v, totalSize = %v, want %d", total, body["nextPageToken"], body["totalSize"], total)
			}

			// Walk the pages of two: each full page has a token, the last has none, the total never changes, and every row is seen once.
			seen, token, pages := map[string]bool{}, "", 0
			var walked []string
			for {
				params := url.Values{"pageSize": {"2"}}
				if token != "" {
					params.Set("pageToken", token)
				}
				status, body := a.page(t, owner, path, params)
				if status != http.StatusOK {
					t.Fatalf("page %d = %d %v", pages+1, status, body)
				}
				pages++
				items := rowsOf(t, body, tc.rows)
				if int(body["totalSize"].(float64)) != total {
					t.Fatalf("page %d: totalSize = %v, want %d", pages, body["totalSize"], total)
				}
				token, _ = body["nextPageToken"].(string)
				if token != "" && len(items) != 2 {
					t.Fatalf("page %d holds %d rows and a token: a page that is not the last holds 2", pages, len(items))
				}
				for _, item := range items {
					id := identity(item)
					if seen[id] {
						t.Fatalf("%s appears on two pages", id)
					}
					seen[id] = true
					walked = append(walked, made([]map[string]any{item})...)
				}
				if token == "" {
					break
				}
				if pages > total {
					t.Fatalf("more than %d pages for %d rows", total, total)
				}
			}
			if strings.Join(walked, ",") != strings.Join(want, ",") || pages != (total+1)/2 {
				t.Fatalf("walking the pages gave %v in %d pages, want %v in %d", walked, pages, want, (total+1)/2)
			}

			// The same walk in the opposite order ends with the first row of the default order.
			status, body = a.page(t, owner, path, url.Values{"orderBy": {tc.reverse}})
			if status != http.StatusOK {
				t.Fatalf("order_by %q = %d %v", tc.reverse, status, body)
			}
			rev := rowsOf(t, body, tc.rows)
			if len(rev) != total || tc.key(rev[0]) == tc.key(rowsOf(t, first0(t, a, owner, path), tc.rows)[0]) && total > 1 {
				t.Fatalf("order_by %q: %d rows, first %q, the default order starts with the same row", tc.reverse, len(rev), tc.key(rev[0]))
			}

			// Walking the pages in the opposite order gives the rows in the opposite order, every one once: the position of
			// a token follows the direction of each field.
			var back []string
			seenBack, token := map[string]bool{}, ""
			for pages := 0; pages <= total; pages++ {
				params := url.Values{"pageSize": {"3"}, "orderBy": {tc.reverse}}
				if token != "" {
					params.Set("pageToken", token)
				}
				status, body := a.page(t, owner, path, params)
				if status != http.StatusOK {
					t.Fatalf("reverse page %d = %d %v", pages+1, status, body)
				}
				for _, item := range rowsOf(t, body, tc.rows) {
					if seenBack[identity(item)] {
						t.Fatalf("%s appears twice in the reverse walk", identity(item))
					}
					seenBack[identity(item)] = true
					back = append(back, made([]map[string]any{item})...)
				}
				if token, _ = body["nextPageToken"].(string); token == "" {
					break
				}
			}
			slices.Reverse(back)
			if strings.Join(back, ",") != strings.Join(want, ",") || len(seenBack) != total {
				t.Fatalf("the reverse walk gave %v (%d rows), want the reverse of %v (%d rows)", back, len(seenBack), want, total)
			}

			// Sizes: a negative size is refused, an oversize page is served, a size of zero is the default.
			if status, body := a.page(t, owner, path, url.Values{"pageSize": {"-1"}}); status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["message"]), "page_size") {
				t.Errorf("page_size -1 = %d %v, want 400 naming page_size", status, body)
			}
			for _, size := range []string{"0", "100", "101", "100000"} {
				if status, body := a.page(t, owner, path, url.Values{"pageSize": {size}}); status != http.StatusOK || len(rowsOf(t, body, tc.rows)) != total {
					t.Errorf("page_size %s = %d with %d rows, want %d", size, status, len(rowsOf(t, body, tc.rows)), total)
				}
			}

			// The order_by of a client is checked against the fields of the list, whatever it writes.
			for _, bad := range []string{"password", "name; drop table prompts", "name sideways", ",", "version,version"} {
				status, body := a.page(t, owner, path, url.Values{"orderBy": {bad}})
				if status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["message"]), "order_by") {
					t.Errorf("order_by %q = %d %v, want 400 naming order_by", bad, status, body)
				}
			}

			// A token that does not fit is an invalid argument and never a server error.
			_, first := a.page(t, owner, path, url.Values{"pageSize": {"2"}})
			token, _ = first["nextPageToken"].(string)
			if token == "" {
				t.Fatal("no token on the first page of two")
			}
			refused := map[string]url.Values{
				"damaged":       {"pageSize": {"2"}, "pageToken": {token[:len(token)-3] + "AAA"}},
				"short":         {"pageSize": {"2"}, "pageToken": {"x"}},
				"order changed": {"pageSize": {"2"}, "pageToken": {token}, "orderBy": {tc.reverse}},
			}
			if tc.filter != "" {
				q := strings.SplitN(tc.filter, "=", 2)
				refused["filter changed"] = url.Values{"pageSize": {"2"}, "pageToken": {token}, q[0]: {q[1]}}
			}
			for what, params := range refused {
				if status, body := a.page(t, owner, path, params); status != http.StatusBadRequest || !strings.Contains(fmt.Sprint(body["message"]), "page_token") {
					t.Errorf("a token with %s = %d %v, want 400 naming page_token", what, status, body)
				}
			}
			// Another member of the account cannot continue the token of the owner.
			if status, body := a.page(t, a.tn.Developer.UserID, path, url.Values{"pageSize": {"2"}, "pageToken": {token}}); status != http.StatusBadRequest {
				t.Errorf("the token of the owner used by a developer = %d %v, want 400", status, body)
			}
			// The same token with the same order and another page size is good: the position is what it holds.
			if status, body := a.page(t, owner, path, url.Values{"pageSize": {"3"}, "pageToken": {token}}); status != http.StatusOK || len(rowsOf(t, body, tc.rows)) == 0 {
				t.Errorf("the token with another page size = %d %v", status, body)
			}
		})
	}
}

// A list whose filter matches nothing gets an empty page, a total of 0 and no token.
func TestAListThatMatchesNothingHasNoRowsNoTokenAndATotalOfZero(t *testing.T) {
	a := newAPI(t)
	owner := a.tn.Owner.UserID
	base := "/api/v1/accounts/" + a.tn.Account.ID
	for path, rows := range map[string]string{"/models": "models", "/prompts": "prompts", "/skills": "skills", "/mcp-servers": "servers", "/agents": "agents"} {
		status, body := a.page(t, owner, base+path, url.Values{"pageSize": {"5"}, "query": {"nothing-is-called-this"}})
		if status != http.StatusOK || len(rowsOf(t, body, rows)) != 0 || body["nextPageToken"] != nil && body["nextPageToken"] != "" {
			t.Errorf("%s = %d %v, want an empty page without a token", path, status, body)
		}
		if total, ok := body["totalSize"]; ok && total != float64(0) {
			t.Errorf("%s: totalSize = %v, want 0", path, total)
		}
	}
}

// The sizes at the edges of the convention, on a list longer than a page.
func TestThePageSizeEdgesOfAList(t *testing.T) {
	a := newAPI(t)
	owner := a.tn.Owner.UserID
	_, base := a.page(t, owner, "/api/v1/accounts/"+a.tn.Account.ID+"/models", nil)
	existing := int(base["totalSize"].(float64)) // the model of the tenant fixture
	const made = 105
	for i := range made {
		if _, err := a.models.CreateModel(as(owner), &controlplanev1.CreateModelRequest{AccountId: a.tn.Account.ID, Spec: &controlplanev1.ModelSpec{
			Name: fmt.Sprintf("model-%03d", i), Provider: "openai", ProviderModelId: "gpt-4.1", AuthStrategy: "api_key",
		}}); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/v1/accounts/" + a.tn.Account.ID + "/models"
	for _, tc := range []struct {
		size    string
		rows    int
		more    bool
		invalid bool
	}{{"", 50, true, false}, {"0", 50, true, false}, {"1", 1, true, false}, {"50", 50, true, false}, {"100", 100, true, false}, {"101", 100, true, false}, {"5000", 100, true, false}, {"-1", 0, false, true}} {
		params := url.Values{}
		if tc.size != "" {
			params.Set("pageSize", tc.size)
		}
		status, body := a.page(t, owner, path, params)
		if tc.invalid {
			if status != http.StatusBadRequest {
				t.Errorf("page_size %s = %d, want 400", tc.size, status)
			}
			continue
		}
		items := rowsOf(t, body, "models")
		token, _ := body["nextPageToken"].(string)
		if status != http.StatusOK || len(items) != tc.rows || (token != "") != tc.more || int(body["totalSize"].(float64)) != made+existing {
			t.Errorf("page_size %q = %d with %d rows (want %d), token %v (more %v), totalSize %v (want %d)", tc.size, status, len(items), tc.rows, token != "", tc.more, body["totalSize"], made+existing)
		}
	}
}

// A row that is created or deleted while a client pages never makes a row appear twice, and a row that was already
// passed does not come back: the token names a position, not a count.
func TestRowsCreatedAndDeletedWhilePagingNeverRepeatARow(t *testing.T) {
	a := newAPI(t)
	owner := a.tn.Owner.UserID
	created := map[string]*controlplanev1.Model{}
	for _, n := range names("item", 10) {
		created[n] = a.createModel(t, owner, n)
	}
	path := "/api/v1/accounts/" + a.tn.Account.ID + "/models"
	_, first := a.page(t, owner, path, url.Values{"pageSize": {"3"}})
	token := first["nextPageToken"].(string)
	seen := map[string]bool{}
	for _, item := range rowsOf(t, first, "models") {
		seen[nameKey(item)] = true
	}
	if len(seen) != 3 || !seen["item-00"] || !seen["item-02"] {
		t.Fatalf("first page = %v", seen)
	}

	// Before the position: a new row sorting first, and the row just passed deleted. Ahead of it: a new row sorting
	// in the middle and the row two ahead deleted.
	a.createModel(t, owner, "aaa-before")
	a.createModel(t, owner, "item-05-new")
	if _, err := a.models.DeleteModel(as(owner), &controlplanev1.DeleteModelRequest{AccountId: a.tn.Account.ID, ModelId: created["item-01"].GetId(), Force: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.models.DeleteModel(as(owner), &controlplanev1.DeleteModelRequest{AccountId: a.tn.Account.ID, ModelId: created["item-07"].GetId(), Force: true}); err != nil {
		t.Fatal(err)
	}

	var rest []string
	for token != "" {
		status, body := a.page(t, owner, path, url.Values{"pageSize": {"3"}, "pageToken": {token}})
		if status != http.StatusOK {
			t.Fatalf("a page after the changes = %d %v", status, body)
		}
		for _, item := range rowsOf(t, body, "models") {
			n := nameKey(item)
			if seen[n] {
				t.Fatalf("%s appears twice", n)
			}
			seen[n] = true
			if strings.HasPrefix(n, "item-") || n == "aaa-before" {
				rest = append(rest, n) // the model of the tenant fixture comes last and is not the point
			}
		}
		token, _ = body["nextPageToken"].(string)
	}
	want := "item-03,item-04,item-05,item-05-new,item-06,item-08,item-09"
	if strings.Join(rest, ",") != want {
		t.Fatalf("the rest of the walk = %v, want %s: nothing before the position, the new row in its place, the deleted row gone", rest, want)
	}
}
