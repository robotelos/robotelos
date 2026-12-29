// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package agent_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	lkagent "github.com/livekit/protocol/agent"
	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/robotelos/robotelos/voice/agent"
	"github.com/robotelos/robotelos/voice/lktest"
)

// The worker against a real livekit-server in a container (testcontainers-go): registration,
// explicit dispatch, the job offer with its metadata and the assignment with the job token.
// It needs a container engine and no native libraries. Run:
//
//	go test -tags=integration -count=1 ./agent -run LiveKitServer
//
// Joining the room is not part of it (that needs the media libraries and is covered by the
// end to end test of voice/livekit).
const (
	lkImage  = "livekit/livekit-server:v1.8.4" // the version of the V0 spike (docs/architecture/voice-e2e-plan.md)
	lkKey    = "devkey"
	lkSecret = "secret"
)

func startLiveKit(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        lkImage,
			Cmd:          []string{"--dev", "--bind", "0.0.0.0"},
			ExposedPorts: []string{"7880/tcp"},
			WaitingFor:   wait.ForHTTP("/").WithPort("7880/tcp").WithStartupTimeout(2 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		t.Skipf("no LiveKit server in a container (is a container engine running?): %v", err)
	}
	testcontainers.CleanupContainer(t, c)
	host, err := c.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := c.MappedPort(ctx, "7880/tcp")
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("http://%s:%s", host, port.Port())
}

func TestLiveKitServerDispatchesToTheWorker(t *testing.T) {
	url := startLiveKit(t)

	type got struct {
		job *agent.Job
	}
	jobs := make(chan got, 4)
	w, err := agent.New(agent.Options{
		URL: url, APIKey: lkKey, APISecret: lkSecret, AgentName: "robotelos-it", Version: "it/1",
		Request: func(_ context.Context, r *agent.JobRequest) error {
			r.Accept(agent.AcceptArgs{Name: "Robotelos agent", Identity: "robotelos-it-agent", Metadata: `{"who":"worker"}`, Attributes: map[string]string{"robotelos_role": "agent"}})
			return nil
		},
		Run: func(ctx context.Context, j *agent.Job) error {
			jobs <- got{j}
			<-ctx.Done()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- w.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-runDone:
		case <-time.After(10 * time.Second):
			t.Error("the worker did not stop")
		}
	})

	deadline := time.Now().Add(30 * time.Second)
	for !w.Healthy() {
		if time.Now().After(deadline) {
			t.Fatal("the worker did not register with the server")
		}
		time.Sleep(50 * time.Millisecond)
	}

	dispatch := lksdk.NewAgentDispatchServiceClient(url, lkKey, lkSecret)
	// A dispatch for another agent name must not reach this worker.
	if _, err := dispatch.CreateDispatch(ctx, &livekit.CreateAgentDispatchRequest{AgentName: "someone-else", Room: "other-room"}); err != nil {
		t.Fatalf("dispatch to another agent: %v", err)
	}
	if _, err := dispatch.CreateDispatch(ctx, &livekit.CreateAgentDispatchRequest{AgentName: "robotelos-it", Room: "it-room", Metadata: `{"conversation":"c1"}`}); err != nil {
		t.Fatalf("dispatch: %v", err)
	}

	var g got
	select {
	case g = <-jobs:
	case <-time.After(30 * time.Second):
		t.Fatal("the server did not assign the job to the worker")
	}
	j := g.job
	if j.Info.GetRoom().GetName() != "it-room" {
		t.Errorf("room = %q (a dispatch for another agent name reached the worker?)", j.Info.GetRoom().GetName())
	}
	if j.Info.GetMetadata() != `{"conversation":"c1"}` || j.Info.GetAgentName() != "robotelos-it" {
		t.Errorf("job metadata = %q, agent = %q", j.Info.GetMetadata(), j.Info.GetAgentName())
	}
	if j.Token == "" {
		t.Fatal("the assignment carries no token")
	}

	// What the server made of the accepted identity: the job token says who joins.
	v, err := auth.ParseAPIToken(j.Token)
	if err != nil {
		t.Fatal(err)
	}
	_, grants, err := v.Verify(lkSecret)
	if err != nil {
		t.Fatalf("job token: %v", err)
	}
	t.Logf("job token: identity=%q name=%q kind=%q attributes=%v room=%v", v.Identity(), grants.Name, grants.Kind, grants.Attributes, grants.Video.Room)
	if v.Identity() != "robotelos-it-agent" || grants.Name != "Robotelos agent" {
		t.Errorf("identity = %q, name = %q", v.Identity(), grants.Name)
	}
	if grants.Attributes["robotelos_role"] != "agent" || grants.Attributes[agent.AttributeAgentName] != "robotelos-it" {
		t.Errorf("attributes = %v", grants.Attributes)
	}
	if grants.GetParticipantKind() != livekit.ParticipantInfo_AGENT {
		t.Errorf("kind = %q, want agent", grants.Kind)
	}
}

func wsURL(httpURL string) string { return "ws" + httpURL[len("http"):] }

func joinToken(room, identity string) string {
	tok, err := auth.NewAccessToken(lkKey, lkSecret).
		SetVideoGrant(&auth.VideoGrant{RoomJoin: true, Room: room}).SetIdentity(identity).ToJWT()
	if err != nil {
		panic(err)
	}
	return tok
}

// The room is the call, not the work. When the person leaves, the server closes the room
// (after its timeouts) and ends the agent's job, and the worker's job context ends; what the
// agent was doing for the person is not part of the room (see TestDisconnectDoesNotCancelTheAgent
// in protocol/e2e: a disconnect cancels nothing).
func TestRoomClosesAndEndsTheJobWhenThePersonLeaves(t *testing.T) {
	url := lktest.Start(t)

	type event struct {
		name string
		at   time.Time
	}
	events := make(chan event, 16)
	jobEnded := make(chan struct{})
	w, err := agent.New(agent.Options{
		URL: url, APIKey: lkKey, APISecret: lkSecret, AgentName: "robotelos-it",
		Run: func(ctx context.Context, j *agent.Job) error {
			room, roomCtx, err := j.Join(ctx, &lksdk.RoomCallback{
				OnDisconnected: func() { events <- event{"agent disconnected", time.Now()} },
			}, lksdk.WithAutoSubscribe(false))
			if err != nil {
				return fmt.Errorf("the agent could not join with the job token: %w", err)
			}
			events <- event{"agent joined", time.Now()}
			<-roomCtx.Done() // the room is gone, or the worker stops, or the job is terminated
			room.Disconnect()
			close(jobEnded)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- w.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-runDone })
	for deadline := time.Now().Add(30 * time.Second); !w.Healthy(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the worker did not register")
		}
	}

	rooms := lksdk.NewRoomServiceClient(url, lkKey, lkSecret)
	if _, err := rooms.CreateRoom(ctx, &livekit.CreateRoomRequest{
		Name: "close-room", EmptyTimeout: 3, DepartureTimeout: 3,
		Agents: []*livekit.RoomAgentDispatch{{AgentName: "robotelos-it"}},
	}); err != nil {
		t.Fatal(err)
	}

	person, err := lksdk.ConnectToRoomWithToken(wsURL(url), joinToken("close-room", "person"), &lksdk.RoomCallback{}, lksdk.WithAutoSubscribe(false))
	if err != nil {
		t.Fatalf("the person could not join (ICE through the port mapping?): %v", err)
	}
	var joined time.Time
	select {
	case e := <-events:
		if e.name != "agent joined" {
			t.Fatalf("event %q", e.name)
		}
		joined = e.at
	case <-time.After(30 * time.Second):
		t.Fatal("the agent did not join with its job token")
	}
	// Both are in the room; the agent is the agent kind.
	parts, err := rooms.ListParticipants(ctx, &livekit.ListParticipantsRequest{Room: "close-room"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range parts.Participants {
		t.Logf("in the room: identity=%q kind=%v attributes=%v", p.Identity, p.Kind, p.Attributes)
	}

	left := time.Now()
	person.Disconnect()
	select {
	case <-jobEnded:
		t.Logf("the job ended %v after the person left (the agent joined %v before)", time.Since(left).Round(100*time.Millisecond), left.Sub(joined).Round(100*time.Millisecond))
	case <-time.After(40 * time.Second):
		list, _ := rooms.ListRooms(ctx, &livekit.ListRoomsRequest{})
		var names []string
		for _, r := range list.GetRooms() {
			names = append(names, fmt.Sprintf("%s(participants=%d)", r.Name, r.NumParticipants))
		}
		t.Fatalf("the room did not close and the job did not end within 40 s of the person leaving; rooms: %v", names)
	}
	// The server first tells the participants that the room is closed, which ends the job, and then removes the room from its list.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		list, err := rooms.ListRooms(ctx, &livekit.ListRoomsRequest{Names: []string{"close-room"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Rooms) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the job ended but the room still exists 10 s later")
		}
	}
}

// Control for the test above, and finding 4 of docs/architecture/voice-livekit-integration.md:
// a gateway that joins as a plain participant (as voice/livekit does today) keeps the room
// open after the person has left, because the server counts it as a participant.
func TestPlainParticipantKeepsTheRoomOpenAfterThePersonLeaves(t *testing.T) {
	url := lktest.Start(t)
	ctx := context.Background()
	rooms := lksdk.NewRoomServiceClient(url, lkKey, lkSecret)
	if _, err := rooms.CreateRoom(ctx, &livekit.CreateRoomRequest{Name: "plain-room", EmptyTimeout: 3, DepartureTimeout: 3}); err != nil {
		t.Fatal(err)
	}
	plainAgent, err := lksdk.ConnectToRoomWithToken(wsURL(url), joinToken("plain-room", "robotelos-agent"), &lksdk.RoomCallback{}, lksdk.WithAutoSubscribe(false))
	if err != nil {
		t.Fatalf("the plain participant could not join: %v", err)
	}
	t.Cleanup(plainAgent.Disconnect)
	person, err := lksdk.ConnectToRoomWithToken(wsURL(url), joinToken("plain-room", "person"), &lksdk.RoomCallback{}, lksdk.WithAutoSubscribe(false))
	if err != nil {
		t.Fatalf("the person could not join: %v", err)
	}
	person.Disconnect()
	time.Sleep(15 * time.Second) // well beyond empty and departure timeouts of 3 s
	list, err := rooms.ListRooms(ctx, &livekit.ListRoomsRequest{Names: []string{"plain-room"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Rooms) == 0 {
		t.Fatal("the room closed although a plain participant is in it: finding 4 does not apply")
	}
	t.Logf("15 s after the person left, the room still exists with %d participant(s)", list.Rooms[0].NumParticipants)
}

// A process that joins without a job (the control-API route of voice/gateway) can still be an
// agent to the server: livekit/protocol's BuildAgentToken sets the agent kind. Whether the
// server honours it, and lets the room close, is what this shows.
func TestSelfMintedAgentTokenLetsTheRoomClose(t *testing.T) {
	url := lktest.Start(t)
	ctx := context.Background()
	rooms := lksdk.NewRoomServiceClient(url, lkKey, lkSecret)
	if _, err := rooms.CreateRoom(ctx, &livekit.CreateRoomRequest{Name: "minted-room", EmptyTimeout: 3, DepartureTimeout: 3}); err != nil {
		t.Fatal(err)
	}
	perm := &livekit.ParticipantPermission{CanSubscribe: true, CanPublish: true, CanPublishData: true}
	token, err := lkagent.BuildAgentToken(lkKey, lkSecret, "minted-room", "robotelos-agent", "Robotelos agent", "", map[string]string{"robotelos_role": "agent"}, perm)
	if err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{})
	agentRoom, err := lksdk.ConnectToRoomWithToken(wsURL(url), token, &lksdk.RoomCallback{OnDisconnected: func() { close(gone) }}, lksdk.WithAutoSubscribe(false))
	if err != nil {
		t.Fatalf("the agent could not join: %v", err)
	}
	t.Cleanup(agentRoom.Disconnect)
	person, err := lksdk.ConnectToRoomWithToken(wsURL(url), joinToken("minted-room", "person"), &lksdk.RoomCallback{}, lksdk.WithAutoSubscribe(false))
	if err != nil {
		t.Fatalf("the person could not join: %v", err)
	}
	parts, err := rooms.ListParticipants(ctx, &livekit.ListParticipantsRequest{Room: "minted-room"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range parts.Participants {
		t.Logf("in the room: identity=%q kind=%v attributes=%v", p.Identity, p.Kind, p.Attributes)
	}
	person.Disconnect()
	select {
	case <-gone:
	case <-time.After(20 * time.Second):
		t.Fatal("the room did not close with a self-minted agent token")
	}
}
