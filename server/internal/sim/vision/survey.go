package vision

import (
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/economy"
)

// The survey of a province and its deposits are part of the economy of its owner, and go to nobody else.

//nolint:gosec // Ticks of work are small and never negative.
func viewSurvey(r economy.SurveyReport) *pb.Survey {
	if !r.Finished && !r.Ordered {
		return nil
	}
	return &pb.Survey{
		Finished: r.Finished, Done: uint32(r.Done), Needed: uint32(r.Time),
		Wait: viewWaits[r.Wait], Missing: viewAmounts(r.Missing),
	}
}

//nolint:gosec // Columns and rows are never negative.
func viewDeposits(list []economy.DepositReport) []*pb.ProvinceDeposit {
	var out []*pb.ProvinceDeposit
	for _, d := range list {
		out = append(out, &pb.ProvinceDeposit{
			Good: string(d.Good), Column: uint32(d.Hex.Col()), Row: uint32(d.Hex.Row()),
			Underground: d.Hidden, Used: d.Used,
		})
	}
	return out
}

func equalSurvey(a, b *pb.Survey) bool {
	return (a == nil) == (b == nil) && a.GetFinished() == b.GetFinished() && a.GetDone() == b.GetDone() &&
		a.GetNeeded() == b.GetNeeded() && a.GetWait() == b.GetWait() &&
		slices.EqualFunc(a.GetMissing(), b.GetMissing(), equalStock)
}

func equalDeposits(a, b *pb.ProvinceDeposit) bool {
	return a.GetGood() == b.GetGood() && a.GetColumn() == b.GetColumn() && a.GetRow() == b.GetRow() &&
		a.GetUnderground() == b.GetUnderground() && a.GetUsed() == b.GetUsed()
}
