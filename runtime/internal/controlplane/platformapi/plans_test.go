//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
)

func proPlanPB() *controlplanev1.Plan {
	return &controlplanev1.Plan{Key: "pro", Name: "Pro", Currency: "EUR", BaseFee: "49", IncludedCredits: 100000, CreditPrice: "0.0002"}
}

func TestAPlatformAdministratorRunsAPlanThroughItsLifecycleOverTheAPI(t *testing.T) {
	a := newAPI(t)
	ctx := as(platformAdmin)
	p, err := a.plans.CreatePlan(ctx, &controlplanev1.CreatePlanRequest{Plan: proPlanPB()})
	if err != nil || p.GetVersion() != 1 || p.GetStatus() != "draft" || p.GetCurrency() != "EUR" || p.GetBaseFee() != "49" {
		t.Fatalf("create = %v, %v", p, err)
	}
	edit := proPlanPB()
	edit.IncludedCredits = 250000
	if p, err = a.plans.UpdatePlan(ctx, &controlplanev1.UpdatePlanRequest{Key: "pro", Plan: edit, BasedOnVersion: 1}); err != nil || p.GetIncludedCredits() != 250000 {
		t.Fatalf("update = %v, %v", p, err)
	}
	if p, err = a.plans.PublishPlan(ctx, &controlplanev1.PlanVersionRequest{Key: "pro", Version: 1}); err != nil || p.GetStatus() != "active" {
		t.Fatalf("publish = %v, %v", p, err)
	}
	_, err = a.plans.UpdatePlan(ctx, &controlplanev1.UpdatePlanRequest{Key: "pro", Plan: edit, BasedOnVersion: 1})
	if code(err) != codes.FailedPrecondition {
		t.Fatalf("editing a published plan = %v, want FailedPrecondition", err)
	}
	if p, err = a.plans.CreatePlanVersion(ctx, &controlplanev1.CreatePlanVersionRequest{Key: "pro"}); err != nil || p.GetVersion() != 2 || p.GetStatus() != "draft" {
		t.Fatalf("new version = %v, %v", p, err)
	}
	if _, err = a.plans.CreatePlanVersion(ctx, &controlplanev1.CreatePlanVersionRequest{Key: "pro"}); code(err) != codes.FailedPrecondition {
		t.Fatalf("a second draft = %v, want FailedPrecondition", err)
	}
	if _, err = a.plans.UpdatePlan(ctx, &controlplanev1.UpdatePlanRequest{Key: "pro", Plan: edit, BasedOnVersion: 1}); code(err) != codes.Aborted {
		t.Fatalf("an update based on a moved version = %v, want Aborted", err)
	}
	if p, err = a.plans.ArchivePlan(ctx, &controlplanev1.PlanVersionRequest{Key: "pro", Version: 1}); err != nil || p.GetStatus() != "archived" {
		t.Fatalf("archive = %v, %v", p, err)
	}
	list, err := a.plans.ListPlans(ctx, &controlplanev1.ListPlansRequest{})
	if err != nil || len(list.GetPlans()) != 2 {
		t.Fatalf("list = %v, %v; want both versions", list, err)
	}
	got, err := a.plans.GetPlan(ctx, &controlplanev1.GetPlanRequest{Key: "pro"})
	if err != nil || got.GetVersion() != 2 {
		t.Fatalf("get latest = %v, %v", got, err)
	}
	if got, err = a.plans.GetPlan(ctx, &controlplanev1.GetPlanRequest{Key: "pro", Version: 1}); err != nil || got.GetVersion() != 1 {
		t.Fatalf("get version 1 = %v, %v", got, err)
	}
}

func TestNobodyButAPlatformAdministratorTouchesThePlanCatalog(t *testing.T) {
	a := newAPI(t)
	owner := as(a.tn.Owner.UserID)
	calls := map[string]func() error{
		"list": func() error { _, err := a.plans.ListPlans(owner, &controlplanev1.ListPlansRequest{}); return err },
		"get":  func() error { _, err := a.plans.GetPlan(owner, &controlplanev1.GetPlanRequest{Key: "pro"}); return err },
		"create": func() error {
			_, err := a.plans.CreatePlan(owner, &controlplanev1.CreatePlanRequest{Plan: proPlanPB()})
			return err
		},
		"publish": func() error {
			_, err := a.plans.PublishPlan(owner, &controlplanev1.PlanVersionRequest{Key: "pro", Version: 1})
			return err
		},
		"version": func() error {
			_, err := a.plans.CreatePlanVersion(owner, &controlplanev1.CreatePlanVersionRequest{Key: "pro"})
			return err
		},
	}
	for name, call := range calls {
		if got := code(call()); got != codes.PermissionDenied {
			t.Errorf("%s by an account owner = %v, want PermissionDenied", name, got)
		}
	}
	if _, err := a.plans.ListPlans(t.Context(), &controlplanev1.ListPlansRequest{}); code(err) != codes.Unauthenticated {
		t.Errorf("an unauthenticated list = %v, want Unauthenticated", err)
	}
	if a.catalog.Calls() != 0 {
		t.Errorf("the catalog was called %d times by callers who were refused", a.catalog.Calls())
	}
}

func TestAnInvalidPlanIsRefusedBeforeTheCatalogIsCalled(t *testing.T) {
	a := newAPI(t)
	ctx := as(platformAdmin)
	for name, mutate := range map[string]func(*controlplanev1.Plan){
		"bad key":          func(p *controlplanev1.Plan) { p.Key = "Pro Plan" },
		"no currency":      func(p *controlplanev1.Plan) { p.Currency = "" },
		"lower currency":   func(p *controlplanev1.Plan) { p.Currency = "eur" },
		"negative credits": func(p *controlplanev1.Plan) { p.IncludedCredits = -5 },
		"fee as words":     func(p *controlplanev1.Plan) { p.BaseFee = "forty nine" },
		"negative price":   func(p *controlplanev1.Plan) { p.CreditPrice = "-1" },
		"no name":          func(p *controlplanev1.Plan) { p.Name = "" },
	} {
		p := proPlanPB()
		mutate(p)
		if _, err := a.plans.CreatePlan(ctx, &controlplanev1.CreatePlanRequest{Plan: p}); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v, want InvalidArgument", name, err)
		}
	}
	if _, err := a.plans.GetPlan(ctx, &controlplanev1.GetPlanRequest{Key: "none"}); code(err) != codes.NotFound {
		t.Errorf("an unknown plan = %v, want NotFound", err)
	}
	if _, err := a.plans.CreatePlan(ctx, &controlplanev1.CreatePlanRequest{Plan: proPlanPB()}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.plans.CreatePlan(ctx, &controlplanev1.CreatePlanRequest{Plan: proPlanPB()}); code(err) != codes.Aborted {
		t.Errorf("a plan key that exists = %v, want Aborted", err)
	}
}

func TestAnUnavailableCatalogIsUnavailableToTheCaller(t *testing.T) {
	a := newAPI(t)
	a.catalog.Fail(billing.ErrUnavailable)
	_, err := a.plans.ListPlans(as(platformAdmin), &controlplanev1.ListPlansRequest{})
	if code(err) != codes.Unavailable {
		t.Fatalf("err = %v, want Unavailable", err)
	}
	if strings.Contains(err.Error(), "openmeter") {
		t.Errorf("the message names the metering product: %v", err)
	}
}

func TestThePlanCatalogIsServedOverRESTToo(t *testing.T) {
	a := newAPI(t)
	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer user:"+platformAdmin)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		a.gateway.ServeHTTP(rec, req)
		return rec
	}
	rec := do(http.MethodPost, "/api/v1/admin/plans", `{"plan":{"key":"pro","name":"Pro","currency":"EUR","includedCredits":"1000"}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"draft"`) {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	if rec = do(http.MethodGet, "/api/v1/admin/plans/pro?version=1", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"key":"pro"`) {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	if rec = do(http.MethodPost, "/api/v1/admin/plans/pro/publish", `{"version":1}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"active"`) {
		t.Fatalf("publish = %d %s", rec.Code, rec.Body)
	}
	if rec = do(http.MethodPost, "/api/v1/admin/plans/pro/versions", `{}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"version":2`) {
		t.Fatalf("versions = %d %s", rec.Code, rec.Body)
	}
	if rec = do(http.MethodPost, "/api/v1/admin/plans", `{"plan":{"key":"x","name":"X","currency":"eur"}}`); rec.Code != http.StatusBadRequest {
		t.Errorf("an invalid currency over REST = %d, want 400", rec.Code)
	}
}

func TestTransitionsOfAnUnknownOrWrongStateVersionAreRefusedWithTheRightCode(t *testing.T) {
	a := newAPI(t)
	ctx := as(platformAdmin)
	if _, err := a.plans.PublishPlan(ctx, &controlplanev1.PlanVersionRequest{Key: "none", Version: 1}); code(err) != codes.NotFound {
		t.Errorf("publish of an unknown plan = %v, want NotFound", err)
	}
	if _, err := a.plans.ArchivePlan(ctx, &controlplanev1.PlanVersionRequest{Key: "none", Version: 1}); code(err) != codes.NotFound {
		t.Errorf("archive of an unknown plan = %v, want NotFound", err)
	}
	if _, err := a.plans.CreatePlanVersion(ctx, &controlplanev1.CreatePlanVersionRequest{Key: "none"}); code(err) != codes.NotFound {
		t.Errorf("a new version of an unknown plan = %v, want NotFound", err)
	}
	if _, err := a.plans.CreatePlan(ctx, &controlplanev1.CreatePlanRequest{Plan: proPlanPB()}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.plans.ArchivePlan(ctx, &controlplanev1.PlanVersionRequest{Key: "pro", Version: 1}); code(err) != codes.FailedPrecondition {
		t.Errorf("archiving a draft = %v, want FailedPrecondition", err)
	}
	if _, err := a.plans.PublishPlan(ctx, &controlplanev1.PlanVersionRequest{Key: "pro", Version: 0}); code(err) != codes.InvalidArgument {
		t.Errorf("version 0 = %v, want InvalidArgument", err)
	}
	if _, err := a.plans.PublishPlan(ctx, &controlplanev1.PlanVersionRequest{Version: 1}); code(err) != codes.InvalidArgument {
		t.Errorf("no key = %v, want InvalidArgument", err)
	}
}

func TestACurrencyChangeOnADraftIsRefusedAndTheDraftIsUnchanged(t *testing.T) {
	a := newAPI(t)
	ctx := as(platformAdmin)
	if _, err := a.plans.CreatePlan(ctx, &controlplanev1.CreatePlanRequest{Plan: proPlanPB()}); err != nil {
		t.Fatal(err)
	}
	other := proPlanPB()
	other.Currency = "USD"
	if _, err := a.plans.UpdatePlan(ctx, &controlplanev1.UpdatePlanRequest{Key: "pro", Plan: other, BasedOnVersion: 1}); code(err) != codes.InvalidArgument {
		t.Fatalf("a currency change = %v, want InvalidArgument", err)
	}
	if got, _ := a.plans.GetPlan(ctx, &controlplanev1.GetPlanRequest{Key: "pro"}); got.GetCurrency() != "EUR" {
		t.Errorf("the currency is %q after the refusal, want EUR", got.GetCurrency())
	}
	if _, err := a.plans.UpdatePlan(ctx, &controlplanev1.UpdatePlanRequest{Key: "pro", Plan: proPlanPB()}); code(err) != codes.InvalidArgument {
		t.Errorf("an update that names no version = %v, want InvalidArgument", err)
	}
}

func TestThePathKeyWinsOverAKeyInTheBodyOfAnUpdate(t *testing.T) {
	a := newAPI(t)
	ctx := as(platformAdmin)
	_, _ = a.plans.CreatePlan(ctx, &controlplanev1.CreatePlanRequest{Plan: proPlanPB()})
	body := proPlanPB()
	body.Key, body.Name = "other", "Renamed"
	got, err := a.plans.UpdatePlan(ctx, &controlplanev1.UpdatePlanRequest{Key: "pro", Plan: body, BasedOnVersion: 1})
	if err != nil || got.GetKey() != "pro" || got.GetName() != "Renamed" {
		t.Fatalf("update = %v, %v; want the plan named in the path updated", got, err)
	}
	if list, _ := a.plans.ListPlans(ctx, &controlplanev1.ListPlansRequest{}); len(list.GetPlans()) != 1 {
		t.Errorf("%d plans after an update, want 1", len(list.GetPlans()))
	}
}

func publishPlanPB(t *testing.T, a *api, p *controlplanev1.Plan) {
	t.Helper()
	ctx := as(platformAdmin)
	if _, err := a.plans.CreatePlan(ctx, &controlplanev1.CreatePlanRequest{Plan: p}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.plans.PublishPlan(ctx, &controlplanev1.PlanVersionRequest{Key: p.GetKey(), Version: 1}); err != nil {
		t.Fatal(err)
	}
}

func TestAnOwnerSubscribesChangesAndSeesThePlanPageOverTheAPI(t *testing.T) {
	a := newAPI(t)
	publishPlanPB(t, a, &controlplanev1.Plan{Key: "free", Name: "Free", Currency: "EUR", BaseFee: "0", IncludedCredits: 1000})
	publishPlanPB(t, a, proPlanPB())
	acct, owner := a.tn.Account.ID, as(a.tn.Owner.UserID)
	page, err := a.billing.GetPlanPage(owner, &controlplanev1.GetPlanPageRequest{AccountId: acct})
	if err != nil || page.GetSubscription() != nil || len(page.GetOptions()) != 2 || !page.GetCanManage() {
		t.Fatalf("page = %v, %v; want no subscription, two options and the right to manage", page, err)
	}
	sub, err := a.billing.Subscribe(owner, &controlplanev1.SubscribeRequest{AccountId: acct, PlanKey: "free", PlanVersion: 1})
	if err != nil || sub.GetPlanKey() != "free" || sub.GetStatus() != "active" || sub.GetId() == "" {
		t.Fatalf("subscribe = %v, %v", sub, err)
	}
	if _, err = a.billing.Subscribe(owner, &controlplanev1.SubscribeRequest{AccountId: acct, PlanKey: "pro", PlanVersion: 1}); code(err) != codes.FailedPrecondition {
		t.Fatalf("a second subscribe = %v, want FailedPrecondition", err)
	}
	if _, err = a.billing.ChangePlan(owner, &controlplanev1.ChangePlanRequest{AccountId: acct, PlanKey: "pro", PlanVersion: 1,
		Timing: controlplanev1.ChangeTiming_CHANGE_TIMING_NOW, BasedOnSubscriptionId: "stale"}); code(err) != codes.Aborted {
		t.Fatalf("a stale change = %v, want Aborted", err)
	}
	if _, err = a.billing.ChangePlan(owner, &controlplanev1.ChangePlanRequest{AccountId: acct, PlanKey: "pro", PlanVersion: 1,
		BasedOnSubscriptionId: sub.GetId()}); code(err) != codes.InvalidArgument {
		t.Fatalf("a change without timing = %v, want InvalidArgument", err)
	}
	next, err := a.billing.ChangePlan(owner, &controlplanev1.ChangePlanRequest{AccountId: acct, PlanKey: "pro", PlanVersion: 1,
		Timing: controlplanev1.ChangeTiming_CHANGE_TIMING_NOW, BasedOnSubscriptionId: sub.GetId()})
	if err != nil || next.GetPlanKey() != "pro" {
		t.Fatalf("change = %v, %v", next, err)
	}
	page, _ = a.billing.GetPlanPage(owner, &controlplanev1.GetPlanPageRequest{AccountId: acct})
	if page.GetSubscription().GetPlanKey() != "pro" || page.GetCurrentPlan().GetBaseFee() != "49" {
		t.Fatalf("page after the change = %v", page)
	}
	for _, o := range page.GetOptions() {
		if o.GetPlan().GetKey() == "free" && (o.GetFeeDelta() != "-49" || o.GetCreditsDelta() != -99000 || !o.GetSelectable()) {
			t.Fatalf("free option = %v", o)
		}
	}
	if _, err := a.billing.CancelSubscription(owner, &controlplanev1.CancelSubscriptionRequest{AccountId: acct, Timing: controlplanev1.ChangeTiming_CHANGE_TIMING_NOW, BasedOnSubscriptionId: next.GetId()}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
}

func TestAMaintainerReadsThePlanButCannotChangeItAndAnOutsiderSeesNothing(t *testing.T) {
	a := newAPI(t)
	publishPlanPB(t, a, proPlanPB())
	acct := a.tn.Account.ID
	maintainer := as(a.tn.Maintainer.UserID)
	page, err := a.billing.GetPlanPage(maintainer, &controlplanev1.GetPlanPageRequest{AccountId: acct})
	if err != nil || page.GetCanManage() {
		t.Fatalf("maintainer page = %v, %v; want readable and not manageable", page, err)
	}
	readCalls := a.subs.Calls()
	if _, err := a.billing.Subscribe(maintainer, &controlplanev1.SubscribeRequest{AccountId: acct, PlanKey: "pro", PlanVersion: 1}); code(err) != codes.PermissionDenied {
		t.Fatalf("maintainer subscribes = %v, want PermissionDenied", err)
	}
	if _, err := a.billing.GetPlanPage(as(a.tn.Developer.UserID), &controlplanev1.GetPlanPageRequest{AccountId: acct}); code(err) != codes.PermissionDenied {
		t.Fatalf("developer reads = %v, want PermissionDenied", err)
	}
	if _, err := a.billing.GetPlanPage(as("someone-else"), &controlplanev1.GetPlanPageRequest{AccountId: acct}); code(err) == codes.OK {
		t.Fatal("a stranger read another account's plan")
	}
	if a.subs.Calls() != readCalls {
		t.Fatalf("a refused request reached the metering service (%d calls after the permitted read)", a.subs.Calls()-readCalls)
	}
}

func TestTheMeteringServiceBeingDownIsUnavailableOverTheAPI(t *testing.T) {
	a := newAPI(t)
	publishPlanPB(t, a, proPlanPB())
	a.subs.FailRead(billing.ErrUnavailable)
	if _, err := a.billing.GetPlanPage(as(a.tn.Owner.UserID), &controlplanev1.GetPlanPageRequest{AccountId: a.tn.Account.ID}); code(err) != codes.Unavailable {
		t.Fatalf("GetPlanPage = %v, want Unavailable", err)
	}
}

func TestThePlanPageIsServedOverRESTToo(t *testing.T) {
	a := newAPI(t)
	publishPlanPB(t, a, proPlanPB())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/accounts/"+a.tn.Account.ID+"/billing/plan", nil)
	req.Header.Set("Authorization", "Bearer user:"+a.tn.Owner.UserID)
	rec := httptest.NewRecorder()
	a.gateway.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"options"`) || !strings.Contains(rec.Body.String(), `"canManage":true`) {
		t.Fatalf("REST = %d %s", rec.Code, rec.Body.String())
	}
}

func TestAnOwnerSeesTheBillPreviewFirstAndAMaintainerToo(t *testing.T) {
	a := newAPI(t)
	acct := a.tn.Account.ID
	for _, who := range []string{a.tn.Owner.UserID, a.tn.Maintainer.UserID} {
		got, err := a.billing.ListInvoices(as(who), &controlplanev1.ListInvoicesRequest{AccountId: acct})
		if err != nil || len(got.GetInvoices()) != 2 {
			t.Fatalf("invoices = %v, %v", got, err)
		}
		first := got.GetInvoices()[0]
		if !first.GetPreview() || first.GetStatus() != "gathering" || first.GetTotal() != "49" || len(first.GetLines()) != 1 || got.GetInvoices()[1].GetPreview() {
			t.Fatalf("first = %v, want the preview with its line", first)
		}
	}
	if _, err := a.billing.ListInvoices(as(a.tn.Developer.UserID), &controlplanev1.ListInvoicesRequest{AccountId: acct}); code(err) != codes.PermissionDenied {
		t.Fatalf("developer = %v, want PermissionDenied", err)
	}
}

func TestAnOwnerExportsTheFocusFileOfAMonthOverGRPCAndREST(t *testing.T) {
	a := newAPI(t)
	acct := a.tn.Account.ID
	for _, who := range []string{a.tn.Owner.UserID, a.tn.Maintainer.UserID} {
		got, err := a.billing.ExportFocus(as(who), &controlplanev1.ExportFocusRequest{AccountId: acct, Period: "2026-11"})
		if err != nil || got.GetRows() != 1 || got.GetFilename() != "robotelos-focus-2026-11.csv" || !strings.Contains(got.GetContent(), ",i1,") {
			t.Fatalf("export = %v, %v", got, err)
		}
	}
	empty, err := a.billing.ExportFocus(as(a.tn.Owner.UserID), &controlplanev1.ExportFocusRequest{AccountId: acct, Period: "2026-10"})
	if err != nil || empty.GetRows() != 0 || !strings.HasPrefix(empty.GetContent(), "BilledCost,") {
		t.Fatalf("a month without invoices = %v, %v; want the header only", empty, err)
	}
	if _, err := a.billing.ExportFocus(as(a.tn.Developer.UserID), &controlplanev1.ExportFocusRequest{AccountId: acct, Period: "2026-11"}); code(err) != codes.PermissionDenied {
		t.Fatalf("developer = %v, want PermissionDenied", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/accounts/"+acct+"/billing/focus?period=2026-11", nil)
	req.Header.Set("Authorization", "Bearer user:"+a.tn.Owner.UserID)
	rec := httptest.NewRecorder()
	a.gateway.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"filename":"robotelos-focus-2026-11.csv"`) {
		t.Fatalf("REST = %d %s", rec.Code, rec.Body.String())
	}
	bad := httptest.NewRequest(http.MethodGet, "/api/v1/accounts/"+acct+"/billing/focus?period=2026-13", nil)
	bad.Header.Set("Authorization", "Bearer user:"+a.tn.Owner.UserID)
	rec = httptest.NewRecorder()
	a.gateway.ServeHTTP(rec, bad)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("REST with a bad period = %d, want 400", rec.Code)
	}
}
