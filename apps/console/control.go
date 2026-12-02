// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command console is the desktop client for the conversation and management APIs.
package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/platform"
)

// callTimeout bounds one call to the Platform API.
const callTimeout = 20 * time.Second

// ControlConnection says which control plane and account the management view shows. The token is
// used for the calls and kept in memory only; it is never returned to the UI or written to disk.
type ControlConnection struct {
	Address   string `json:"address"`
	Token     string `json:"token"`
	AccountID string `json:"accountId"`
	CAFile    string `json:"caFile"`
}

// ControlInfo is what the UI may show about a connection.
type ControlInfo struct {
	Address      string   `json:"address"`
	AccountID    string   `json:"accountId"`
	Environments []string `json:"environments"`
}

// Control is the management side of the console: the Platform API seen as a dashboard of what is
// desired, what the fleets run, and what is not yet up to date. It is bound to the Wails
// frontend next to Hub; every exported method is callable from JavaScript.
type Control struct {
	mu     sync.Mutex
	client *platform.Client
	info   ControlInfo
}

// NewControl returns a Control that is not connected.
func NewControl() *Control { return &Control{} }

type (
	FleetStateDTO struct {
		FleetID    string `json:"fleetId"`
		Generation int64  `json:"generation"`
		Phase      string `json:"phase"`
		Digest     string `json:"digest"`
		Message    string `json:"message"`
		InSync     bool   `json:"inSync"`
	}
	CellDTO struct {
		Environment string          `json:"environment"`
		Enabled     bool            `json:"enabled"`
		Deployed    bool            `json:"deployed"`
		Revoked     bool            `json:"revoked"`
		Version     int             `json:"version"`
		Generation  int64           `json:"generation"`
		Digest      string          `json:"digest"`
		Phase       string          `json:"phase"`
		Message     string          `json:"message"`
		Sync        string          `json:"sync"`
		Health      string          `json:"health"`
		Reason      string          `json:"reason"`
		Fleets      []FleetStateDTO `json:"fleets"`
	}
	RowDTO struct {
		AgentID       string    `json:"agentId"`
		Name          string    `json:"name"`
		Description   string    `json:"description"`
		LatestVersion int       `json:"latestVersion"`
		OutOfDate     bool      `json:"outOfDate"`
		Cells         []CellDTO `json:"cells"`
	}
	EnvironmentDTO struct {
		Name    string `json:"name"`
		Type    string `json:"type"`
		Label   string `json:"label"`
		Enabled bool   `json:"enabled"`
	}
	CountsDTO struct {
		Deployed        int `json:"deployed"`
		NotDeployed     int `json:"notDeployed"`
		Synced          int `json:"synced"`
		OutOfSync       int `json:"outOfSync"`
		Unknown         int `json:"unknown"`
		Healthy         int `json:"healthy"`
		Progressing     int `json:"progressing"`
		Degraded        int `json:"degraded"`
		AgentsOutOfDate int `json:"agentsOutOfDate"`
		Agents          int `json:"agents"`
	}
	OverviewDTO struct {
		AccountID    string           `json:"accountId"`
		Environments []EnvironmentDTO `json:"environments"`
		Agents       []RowDTO         `json:"agents"`
		Counts       CountsDTO        `json:"counts"`
		At           string           `json:"at"`
	}
	PoolDTO struct {
		Name               string `json:"name"`
		State              string `json:"state"`
		Generation         int64  `json:"generation"`
		ObservedGeneration int64  `json:"observedGeneration"`
		ReplicasMin        int    `json:"replicasMin"`
		ReplicasMax        int    `json:"replicasMax"`
		ReadyReplicas      int    `json:"readyReplicas"`
		InSync             bool   `json:"inSync"`
	}
	FleetRowDTO struct {
		ID        string    `json:"id"`
		Name      string    `json:"name"`
		Class     string    `json:"class"`
		Status    string    `json:"status"`
		OutOfSync bool      `json:"outOfSync"`
		Pools     []PoolDTO `json:"pools"`
	}
	FleetCountsDTO struct {
		Fleets         int `json:"fleets"`
		Pools          int `json:"pools"`
		PoolsOutOfSync int `json:"poolsOutOfSync"`
	}
	// FleetOverviewDTO says Allowed=false, with a reason, when the caller is not a platform
	// administrator, so the UI can explain it instead of showing an error.
	FleetOverviewDTO struct {
		Allowed bool           `json:"allowed"`
		Reason  string         `json:"reason"`
		Fleets  []FleetRowDTO  `json:"fleets"`
		Counts  FleetCountsDTO `json:"counts"`
	}
	VersionDTO struct {
		Number      int    `json:"number"`
		Status      string `json:"status"`
		Digest      string `json:"digest"`
		PublishTime string `json:"publishTime"`
	}
	DeploymentDTO struct {
		ID          string `json:"id"`
		Environment string `json:"environment"`
		Kind        string `json:"kind"`
		Status      string `json:"status"`
		Version     int    `json:"version"`
		Generation  int64  `json:"generation"`
		Digest      string `json:"digest"`
		StartTime   string `json:"startTime"`
	}
	AgentDetailDTO struct {
		AgentID      string          `json:"agentId"`
		Name         string          `json:"name"`
		Versions     []VersionDTO    `json:"versions"`
		Deployments  []DeploymentDTO `json:"deployments"`
		DraftChanged bool            `json:"draftChanged"`
	}
	PromotionDTO struct {
		ID               string `json:"id"`
		AgentID          string `json:"agentId"`
		Version          int    `json:"version"`
		From             string `json:"from"`
		To               string `json:"to"`
		State            string `json:"state"`
		RequiresApproval bool   `json:"requiresApproval"`
		RequestedBy      string `json:"requestedBy"`
		FailureReason    string `json:"failureReason"`
		CreateTime       string `json:"createTime"`
	}
)

var (
	errNotConnected = errors.New("not connected to a control plane")
	errNoAccount    = errors.New("no account is selected: connect with an account id to see agents and promotions")
)

// use returns the client of the connection and its account; the account may be empty (a platform
// administrator's connection).
func (c *Control) use() (*platform.Client, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return nil, "", errNotConnected
	}
	return c.client, c.info.AccountID, nil
}

// useAccount is use for everything that belongs to an account.
func (c *Control) useAccount() (*platform.Client, string, error) {
	client, account, err := c.use()
	if err == nil && account == "" {
		return nil, "", errNoAccount
	}
	return client, account, err
}

func call() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), callTimeout)
}

// friendly turns a gRPC failure into a sentence for the user. It never includes credentials.
func friendly(err error) error {
	st, ok := status.FromError(err)
	if !ok {
		return err
	}
	switch st.Code() {
	case codes.Aborted, codes.FailedPrecondition:
		return fmt.Errorf("this changed meanwhile, refresh and try again (%s)", st.Message())
	case codes.Unauthenticated:
		return errors.New("the control plane did not accept the token")
	case codes.PermissionDenied:
		return fmt.Errorf("not allowed: %s", st.Message())
	case codes.Unavailable:
		return errors.New("the control plane is not reachable")
	}
	return fmt.Errorf("%s: %s", st.Code(), st.Message())
}

// ControlConnect connects to a control plane and checks the credential by reading the account's environments.
func (c *Control) ControlConnect(req ControlConnection) (ControlInfo, error) {
	client, err := platform.Dial(platform.Options{Address: req.Address, Token: req.Token, CAFile: req.CAFile})
	if err != nil {
		return ControlInfo{}, err
	}
	ctx, cancel := call()
	defer cancel()
	info := ControlInfo{Address: req.Address, AccountID: req.AccountID}
	if req.AccountID == "" {
		// Platform administration needs no account. Anyone else needs one to see anything.
		if _, err := client.Fleets.ListFleets(ctx, &controlplanev1.ListFleetsRequest{}); err != nil {
			_ = client.Close()
			if status.Code(err) == codes.PermissionDenied {
				return ControlInfo{}, errors.New("an account id is required, unless the token belongs to a platform administrator")
			}
			return ControlInfo{}, friendly(err)
		}
	} else {
		envs, err := client.Deployments.ListEnvironments(ctx, &controlplanev1.ListEnvironmentsRequest{AccountId: req.AccountID})
		if err != nil {
			_ = client.Close()
			return ControlInfo{}, friendly(err)
		}
		for _, e := range envs.GetEnvironments() {
			info.Environments = append(info.Environments, e.GetName())
		}
	}
	c.mu.Lock()
	old := c.client
	c.client, c.info = client, info
	c.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return info, nil
}

// ControlDisconnect forgets the connection and its token.
func (c *Control) ControlDisconnect() error {
	c.mu.Lock()
	client := c.client
	c.client, c.info = nil, ControlInfo{}
	c.mu.Unlock()
	if client == nil {
		return nil
	}
	return client.Close()
}

// ControlOverview is the dashboard: every agent in every environment, with sync and health.
func (c *Control) ControlOverview() (OverviewDTO, error) {
	client, account, err := c.useAccount()
	if err != nil {
		return OverviewDTO{}, err
	}
	ctx, cancel := call()
	defer cancel()
	o, err := client.Overview(ctx, account)
	if err != nil {
		return OverviewDTO{}, friendly(err)
	}
	return overviewDTO(o), nil
}

func overviewDTO(o platform.Overview) OverviewDTO {
	out := OverviewDTO{
		AccountID: o.AccountID, At: o.At.UTC().Format(time.RFC3339), Agents: []RowDTO{}, Environments: []EnvironmentDTO{},
		Counts: CountsDTO{
			Deployed: o.Counts.Deployed, NotDeployed: o.Counts.NotDeployed, Synced: o.Counts.Synced, OutOfSync: o.Counts.OutOfSync,
			Unknown: o.Counts.Unknown, Healthy: o.Counts.Healthy, Progressing: o.Counts.Progressing, Degraded: o.Counts.Degraded,
			AgentsOutOfDate: o.Counts.AgentsOutOfDate, Agents: o.Counts.AgentsAll,
		},
	}
	for _, e := range o.Environments {
		out.Environments = append(out.Environments, EnvironmentDTO{Name: e.Name, Type: e.Type, Label: e.Label, Enabled: e.Enabled})
	}
	for _, r := range o.Agents {
		row := RowDTO{AgentID: r.AgentID, Name: r.Name, Description: r.Description, LatestVersion: int(r.LatestVersion), OutOfDate: r.OutOfDate, Cells: []CellDTO{}}
		for _, cell := range r.Cells {
			d := CellDTO{
				Environment: cell.Environment, Enabled: cell.Enabled, Deployed: cell.Deployed, Revoked: cell.Revoked, Version: int(cell.Version),
				Generation: cell.Generation, Digest: cell.Digest, Phase: cell.Phase, Message: cell.Message, Sync: string(cell.Sync), Health: string(cell.Health),
				Reason: cell.Reason, Fleets: []FleetStateDTO{},
			}
			for _, f := range cell.Fleets {
				d.Fleets = append(d.Fleets, FleetStateDTO{FleetID: f.FleetID, Generation: f.Generation, Phase: f.Phase, Digest: f.Digest, Message: f.Message, InSync: f.InSync})
			}
			row.Cells = append(row.Cells, d)
		}
		out.Agents = append(out.Agents, row)
	}
	return out
}

// ControlFleets lists fleets and pools. A caller who is not a platform administrator gets
// Allowed=false with a reason.
func (c *Control) ControlFleets() (FleetOverviewDTO, error) {
	client, _, err := c.use()
	if err != nil {
		return FleetOverviewDTO{}, err
	}
	ctx, cancel := call()
	defer cancel()
	f, err := client.FleetOverview(ctx)
	if err != nil {
		cause := unwrapStatus(err)
		if status.Code(cause) == codes.PermissionDenied {
			return FleetOverviewDTO{Reason: "Fleets and runtime pools are shown to platform administrators only.", Fleets: []FleetRowDTO{}}, nil
		}
		return FleetOverviewDTO{}, friendly(cause)
	}
	out := FleetOverviewDTO{Allowed: true, Fleets: []FleetRowDTO{}, Counts: FleetCountsDTO{Fleets: f.Counts.Fleets, Pools: f.Counts.Pools, PoolsOutOfSync: f.Counts.PoolsOutOfSync}}
	for _, fl := range f.Fleets {
		row := FleetRowDTO{ID: fl.ID, Name: fl.Name, Class: fl.Class, Status: fl.Status, OutOfSync: fl.OutOfSync, Pools: []PoolDTO{}}
		for _, p := range fl.Pools {
			row.Pools = append(row.Pools, PoolDTO{
				Name: p.Name, State: p.State, Generation: p.Generation, ObservedGeneration: p.ObservedGeneration,
				ReplicasMin: int(p.ReplicasMin), ReplicasMax: int(p.ReplicasMax), ReadyReplicas: int(p.ReadyReplicas), InSync: p.InSync,
			})
		}
		out.Fleets = append(out.Fleets, row)
	}
	return out, nil
}

// unwrapStatus finds a gRPC status in a wrapped error chain.
func unwrapStatus(err error) error {
	for e := err; e != nil; e = errors.Unwrap(e) {
		if _, ok := status.FromError(e); ok && status.Code(e) != codes.Unknown {
			return e //nolint:wrapcheck // a status found in the chain, handed on to friendly
		}
	}
	return err
}

// ControlAgent returns an agent's versions, deployment history and whether its draft holds unpublished changes.
func (c *Control) ControlAgent(agentID string) (AgentDetailDTO, error) {
	client, account, err := c.useAccount()
	if err != nil {
		return AgentDetailDTO{}, err
	}
	ctx, cancel := call()
	defer cancel()
	out := AgentDetailDTO{AgentID: agentID, Versions: []VersionDTO{}, Deployments: []DeploymentDTO{}}
	releases, err := client.Agents.ListAgentReleases(ctx, &controlplanev1.ListAgentReleasesRequest{AccountId: account, AgentId: agentID})
	if err != nil {
		return AgentDetailDTO{}, friendly(err)
	}
	for _, v := range releases.GetReleases() {
		out.Versions = append(out.Versions, VersionDTO{Number: int(v.GetNumber()), Status: v.GetStatus(), Digest: v.GetDigest(), PublishTime: ts(v.GetPublishTime())})
	}
	sort.Slice(out.Versions, func(i, j int) bool { return out.Versions[i].Number > out.Versions[j].Number })
	if draft, err := client.Agents.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: account, AgentId: agentID}); err == nil {
		out.DraftChanged = draft.GetChangedSinceVersion()
	}
	// The API lists the history of one environment at a time.
	c.mu.Lock()
	environments := append([]string(nil), c.info.Environments...)
	c.mu.Unlock()
	for _, env := range environments {
		deps, err := client.Deployments.ListDeployments(ctx, &controlplanev1.ListDeploymentsRequest{AccountId: account, AgentId: agentID, Environment: env, PageSize: 20})
		if err != nil {
			return AgentDetailDTO{}, friendly(err)
		}
		for _, d := range deps.GetDeployments() {
			out.Deployments = append(out.Deployments, DeploymentDTO{
				ID: d.GetId(), Environment: d.GetEnvironment(), Kind: d.GetKind(), Status: d.GetStatus(),
				Version: int(d.GetVersion()), Generation: d.GetGeneration(), Digest: d.GetDigest(), StartTime: ts(d.GetStartTime()),
			})
		}
	}
	sort.SliceStable(out.Deployments, func(i, j int) bool { return out.Deployments[i].StartTime > out.Deployments[j].StartTime })
	return out, nil
}

// ControlDeploy sets an environment's desired version. expectedGeneration is the generation the
// user saw (0 when nothing was deployed), so a change made meanwhile is refused.
func (c *Control) ControlDeploy(agentID, environment string, version int, expectedGeneration int64) error {
	client, account, err := c.useAccount()
	if err != nil {
		return err
	}
	ctx, cancel := call()
	defer cancel()
	_, err = client.Deployments.DeployAgentRelease(ctx, &controlplanev1.DeployAgentReleaseRequest{
		AccountId: account, AgentId: agentID, Environment: environment,
		Version: int32(version), ExpectedGeneration: expectedGeneration,
	})
	return friendlyOrNil(err)
}

// ControlRollback returns an environment to its previous deployment.
func (c *Control) ControlRollback(agentID, environment string, expectedGeneration int64) error {
	client, account, err := c.useAccount()
	if err != nil {
		return err
	}
	ctx, cancel := call()
	defer cancel()
	_, err = client.Deployments.RollbackDeployment(ctx, &controlplanev1.RollbackDeploymentRequest{AccountId: account, AgentId: agentID, Environment: environment, ExpectedGeneration: expectedGeneration})
	return friendlyOrNil(err)
}

// ControlPublish creates a version from the agent's current draft and returns its number.
func (c *Control) ControlPublish(agentID string) (int, error) {
	client, account, err := c.useAccount()
	if err != nil {
		return 0, err
	}
	ctx, cancel := call()
	defer cancel()
	draft, err := client.Agents.GetAgentDraft(ctx, &controlplanev1.GetAgentDraftRequest{AccountId: account, AgentId: agentID})
	if err != nil {
		return 0, friendly(err)
	}
	v, err := client.Agents.CreateAgentRelease(ctx, &controlplanev1.CreateAgentReleaseRequest{AccountId: account, AgentId: agentID, ExpectedRevision: draft.GetRevision()})
	if err != nil {
		return 0, friendly(err)
	}
	return int(v.GetNumber()), nil
}

// ControlPromotions lists promotions, of one agent or of all when agentID is empty.
func (c *Control) ControlPromotions(agentID string) ([]PromotionDTO, error) {
	client, account, err := c.useAccount()
	if err != nil {
		return nil, err
	}
	ctx, cancel := call()
	defer cancel()
	list, err := client.Promotions.ListPromotions(ctx, &controlplanev1.ListPromotionsRequest{AccountId: account, AgentId: agentID, PageSize: 50})
	if err != nil {
		return nil, friendly(err)
	}
	out := []PromotionDTO{}
	for _, p := range list.GetPromotions() {
		out = append(out, PromotionDTO{
			ID: p.GetId(), AgentID: p.GetAgentId(), Version: int(p.GetVersion()), From: p.GetFromEnvironment(), To: p.GetToEnvironment(),
			State: p.GetState(), RequiresApproval: p.GetRequiresApproval(), RequestedBy: p.GetRequestedBy(), FailureReason: p.GetFailureReason(), CreateTime: ts(p.GetCreateTime()),
		})
	}
	return out, nil
}

// ControlRequestPromotion asks to move a version from one environment to the next.
func (c *Control) ControlRequestPromotion(agentID string, version int, from, to string) error {
	client, account, err := c.useAccount()
	if err != nil {
		return err
	}
	ctx, cancel := call()
	defer cancel()
	_, err = client.Promotions.RequestPromotion(ctx, &controlplanev1.RequestPromotionRequest{AccountId: account, AgentId: agentID, Version: int32(version), FromEnvironment: from, ToEnvironment: to})
	return friendlyOrNil(err)
}

// ControlDecidePromotion approves or rejects a promotion that waits for a decision.
func (c *Control) ControlDecidePromotion(promotionID string, approve bool, comment string) error {
	client, account, err := c.useAccount()
	if err != nil {
		return err
	}
	ctx, cancel := call()
	defer cancel()
	req := &controlplanev1.DecidePromotionRequest{AccountId: account, PromotionId: promotionID, Comment: comment}
	if approve {
		_, err = client.Promotions.ApprovePromotion(ctx, req)
	} else {
		_, err = client.Promotions.RejectPromotion(ctx, req)
	}
	return friendlyOrNil(err)
}

func friendlyOrNil(err error) error {
	if err == nil {
		return nil
	}
	return friendly(err)
}

func ts(t interface {
	AsTime() time.Time
	IsValid() bool
},
) string {
	if t == nil || !t.IsValid() {
		return ""
	}
	return t.AsTime().UTC().Format(time.RFC3339)
}
