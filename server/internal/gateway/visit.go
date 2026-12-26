package gateway

import (
	"context"
	"errors"
	"time"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/match"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

const (
	// visitEvery is the time between two notes of a visit while it lasts, so a crash loses no more than that.
	visitEvery = time.Minute
	// visitRetry is the pause after the last visit could not be read.
	visitRetry = 5 * time.Second
)

// visit tells the player what happened since the last visit, and then keeps the time of this one. Nothing is noted before
// the report was made, or what happened in between would never be told.
func (s *socket) visit() error {
	for {
		err := s.report()
		if err == nil {
			break
		}
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, match.ErrStopped) || errors.Is(err, match.ErrNoView) || s.ctx.Err() != nil {
			return nil // The socket is about to end, or has.
		}
		s.gateway.config.Logger.Error("no report of the time away", "match", string(s.ticket.Match), "error", err)
		select {
		case <-s.ctx.Done():
			return nil
		case <-time.After(visitRetry):
		}
	}
	s.noteVisit()
	defer s.noteVisit() // Also when the server stops, which waits for it.
	return s.every(visitEvery, func() error { s.noteVisit(); return nil })
}

func (s *socket) report() error {
	ctx, cancel := context.WithTimeout(s.ctx, storeTimeout)
	defer cancel()
	last, err := s.gateway.config.Store.LastVisit(ctx, s.ticket.Match, s.ticket.User)
	if err != nil {
		return err
	}
	report, err := s.match.AwayReport(ctx, s.seat, s.ticket.User, kernel.Tick(last))
	if err == nil && report != nil {
		s.out.follow(&pb.ServerMessage{Message: &pb.ServerMessage_AwayReport{AwayReport: report}})
	}
	return err
}

// noteVisit saves that the player is here now, or was until now.
func (s *socket) noteVisit() {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), storeTimeout)
	defer cancel()
	if err := s.gateway.config.Store.SaveVisit(ctx, s.ticket.Match, s.ticket.User, int64(s.match.Tick())); err != nil {
		s.gateway.config.Logger.Error("visit not saved", "match", string(s.ticket.Match), "error", err)
	}
}
