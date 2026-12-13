// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// This loopback-only experiment owns two SIP dialogs for one SIPp fixture.
package main

import (
	"context"
	"errors"
	"log"
	"net/netip"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ua, err := sipgo.NewUA()
	if err != nil {
		log.Fatal(err)
	}
	defer ua.Close()
	server, err := sipgo.NewServer(ua)
	if err != nil {
		log.Fatal(err)
	}
	client, err := sipgo.NewClient(ua)
	if err != nil {
		log.Fatal(err)
	}

	local := sip.Uri{User: "smoke", Host: "127.0.0.1", Port: 5070}
	upstream := os.Getenv("ROBOTELOS_SPIKE_SIP_UPSTREAM")
	if upstream == "" {
		upstream = "127.0.0.1:5071"
	}
	peer, err := netip.ParseAddrPort(upstream)
	if err != nil || !peer.Addr().IsLoopback() || peer.Port() == 0 {
		log.Fatal("ROBOTELOS_SPIKE_SIP_UPSTREAM requires a loopback address and port")
	}
	contact := sip.ContactHeader{Address: local}
	incoming := sipgo.NewDialogServerCache(client, contact)
	outgoing := sipgo.NewDialogClientCache(client, contact)
	var forkResponses sync.Map
	ua.TransportLayer().OnMessage(func(message sip.Message) {
		response, ok := message.(*sip.Response)
		if !ok || !response.IsSuccess() || response.CallID() == nil || response.CSeq() == nil || response.CSeq().MethodName != sip.INVITE {
			return
		}
		if value, ok := forkResponses.Load(response.CallID().Value()); ok {
			select {
			case value.(chan *sip.Response) <- response.Clone():
			default:
				log.Print("fork response buffer exhausted")
			}
		}
	})

	server.OnAck(func(req *sip.Request, tx sip.ServerTransaction) {
		if err := incoming.ReadAck(req, tx); err != nil {
			log.Printf("read ACK: %v", err)
		}
	})
	server.OnBye(func(req *sip.Request, tx sip.ServerTransaction) {
		if err := incoming.ReadBye(req, tx); err != nil {
			log.Printf("read BYE: %v", err)
			_ = tx.Respond(sip.NewResponseFromRequest(req, 481, "Dialog Does Not Exist", nil))
		}
	})
	server.OnInvite(func(req *sip.Request, tx sip.ServerTransaction) {
		in, err := incoming.ReadInvite(req, tx)
		if err != nil {
			_ = tx.Respond(sip.NewResponseFromRequest(req, 400, "Invalid INVITE", nil))
			return
		}
		defer in.Close()
		if err := in.Respond(100, "Trying", nil); err != nil {
			log.Printf("send provisional response: %v", err)
			return
		}

		setup, cancel := context.WithTimeout(in.Context(), 8*time.Second)
		defer cancel()
		var headers []sip.Header
		if len(req.Body()) > 0 {
			headers = append(headers, sip.NewHeader("Content-Type", "application/sdp"))
		}
		target := sip.Uri{User: req.Recipient.User, Host: peer.Addr().String(), Port: int(peer.Port())}
		out, err := outgoing.Invite(setup, target, req.Body(), headers...)
		if err != nil {
			log.Printf("create outbound dialog: %v", err)
			_ = in.Respond(502, "Outbound INVITE Failed", nil)
			return
		}
		defer out.Close()
		options := sipgo.AnswerOptions{OnResponse: func(response *sip.Response) error {
			if response.StatusCode == sip.StatusRinging {
				return in.Respond(response.StatusCode, response.Reason, nil)
			}
			return nil
		}}
		waitErr := out.WaitAnswer(setup, options)
		if in.Context().Err() != nil {
			if answer := out.InviteResponse; answer != nil && answer.IsSuccess() {
				if err := releaseLateAnswer(ctx, out); err != nil {
					log.Printf("release outbound dialog after caller cancellation: %v", err)
				}
			}
			return
		}
		if waitErr != nil {
			log.Printf("read outbound answer: %v", waitErr)
			var rejected *sipgo.ErrDialogResponse
			if errors.As(waitErr, &rejected) {
				_ = in.Respond(rejected.Res.StatusCode, rejected.Res.Reason, nil)
			} else {
				_ = in.Respond(502, "Outbound INVITE Failed", nil)
			}
			return
		}
		responses := make(chan *sip.Response, 8)
		callID := out.InviteRequest.CallID().Value()
		forkResponses.Store(callID, responses)
		defer forkResponses.Delete(callID)
		forks, stopForks := context.WithCancel(ctx)
		defer stopForks()
		go releaseLosingBranches(forks, client, out.InviteRequest, out.InviteResponse, responses)
		if err := out.Ack(setup); err != nil {
			log.Printf("send outbound ACK: %v", err)
			_ = in.Respond(502, "Outbound ACK Failed", nil)
			return
		}
		defer func() {
			teardown, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if err := out.Bye(teardown); err != nil {
				log.Printf("send outbound BYE: %v", err)
			}
		}()
		if req.CallID().Value() == out.InviteRequest.CallID().Value() {
			log.Print("outbound INVITE reused the inbound Call-ID")
			_ = in.Respond(500, "Independent Call-ID Required", nil)
			return
		}

		answer := out.InviteResponse.Body()
		if len(answer) == 0 {
			err = in.Respond(200, "OK", nil)
		} else {
			err = in.RespondSDP(answer)
		}
		if err != nil {
			log.Printf("send inbound answer: %v", err)
			return
		}
		select {
		case <-in.Context().Done():
		case <-ctx.Done():
		}
	})

	if err := server.ListenAndServe(ctx, "udp", local.HostPort()); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}

func releaseLateAnswer(ctx context.Context, out *sipgo.DialogClientSession) error {
	cleanup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := out.Ack(cleanup); err != nil {
		return err
	}
	return out.Bye(cleanup)
}

// The experiment handles a second accepted dialog after the first answer.
// It covers direct loopback UDP Contacts. Routed and early forks need separate evidence.
func releaseLosingBranches(ctx context.Context, client *sipgo.Client, invite *sip.Request, winner *sip.Response, responses <-chan *sip.Response) {
	winnerTag, _ := winner.To().Params.Get("tag")
	inviteBranch, _ := invite.Via().Params.Get("branch")
	released := make(map[string]bool)
	for {
		select {
		case <-ctx.Done():
			return
		case answer := <-responses:
			if answer.To() == nil || answer.Via() == nil || answer.Contact() == nil || answer.CSeq().SeqNo != invite.CSeq().SeqNo {
				continue
			}
			tag, _ := answer.To().Params.Get("tag")
			branch, _ := answer.Via().Params.Get("branch")
			remote := answer.Contact().Address
			ip, err := netip.ParseAddr(remote.Host)
			if tag == "" || tag == winnerTag || inviteBranch == "" || branch != inviteBranch ||
				err != nil || !ip.IsLoopback() || remote.Port == 0 || len(answer.GetHeaders("Record-Route")) != 0 {
				continue
			}
			ack := branchRequest(sip.ACK, invite, answer, invite.CSeq().SeqNo)
			if err := client.WriteRequest(ack, sipgo.ClientRequestAddVia); err != nil {
				log.Printf("ACK losing branch: %v", err)
				continue
			}
			if !released[tag] {
				bye := branchRequest(sip.BYE, invite, answer, invite.CSeq().SeqNo+1)
				request, cancel := context.WithTimeout(ctx, 3*time.Second)
				response, err := client.Do(request, bye, sipgo.ClientRequestAddVia)
				cancel()
				if err != nil {
					log.Printf("BYE losing branch: %v", err)
				} else if !response.IsSuccess() {
					log.Printf("BYE losing branch: SIP %d", response.StatusCode)
				} else {
					released[tag] = true
				}
			}
		}
	}
}

func branchRequest(method sip.RequestMethod, invite *sip.Request, answer *sip.Response, cseq uint32) *sip.Request {
	req := sip.NewRequest(method, answer.Contact().Address)
	req.SetTransport("UDP")
	req.AppendHeader(sip.HeaderClone(invite.From()))
	req.AppendHeader(sip.HeaderClone(answer.To()))
	req.AppendHeader(sip.HeaderClone(invite.CallID()))
	req.AppendHeader(&sip.CSeqHeader{SeqNo: cseq, MethodName: method})
	req.AppendHeader(sip.NewHeader("Max-Forwards", "70"))
	req.SetBody(nil)
	return req
}
